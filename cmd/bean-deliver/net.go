package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// The network rules (3.11). One function makes the one client, for the
// relay and the blob store of the host, and for card relays. Only this
// file and cardnet.go dial: cardnet.go dials a card relay, never the
// host. A test passes the client other roots and shorter timeouts, and
// nothing else.
const (
	maxWords      = 1 << 10 // a refusal's words, read
	maxAnswer     = 4 << 10 // the answer to an upload or a delete, read
	maxWraps      = 1000    // one answer of the relay
	maxInbox      = 5 * maxWraps
	maxInboxBytes = 64 << 20
	leastPage     = 20       // a shorter answer is not taken for a relay's limit by its length
	maxPublic     = 1 << 20  // one message of a relay that anyone writes to
	maxHeader     = 16 << 10 // the headers of an answer
)

// timeouts are the limits of each step (N5). None is measured.
type timeouts struct {
	dial  time.Duration // to connect, and for TLS
	relay time.Duration // the whole conversation with the relay
	ask   time.Duration // before a silent public inbox gets a request
	idle  time.Duration // an upload or a fetch with no progress, and a header
	blob  time.Duration // an upload or a fetch in all
}

var standard = timeouts{dial: 10 * time.Second, relay: 2 * time.Minute, ask: 3 * time.Second, idle: 30 * time.Second, blob: 30 * time.Minute}

// newClient is the one transport: https only (N1), no proxy (N2), no
// redirect (N3), and a timeout on each step (N5).
func newClient(roots *x509.CertPool, w timeouts) *http.Client {
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            (&net.Dialer{Timeout: w.dial}).DialContext,
		TLSHandshakeTimeout:    w.dial,
		TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ResponseHeaderTimeout:  w.idle,
		MaxResponseHeaderBytes: maxHeader,
		DisableCompression:     true,
	}
	return &http.Client{
		Transport:     onlyTLS{tr},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// onlyTLS refuses any request that is not https. The socket's library
// turns wss into https before it asks.
type onlyTLS struct{ rt http.RoundTripper }

func (o onlyTLS) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return nil, errors.New("not https")
	}
	return o.rt.RoundTrip(r)
}

// netErr gives the client's own words and the class of a fault. An error
// of Go's HTTP client holds the whole address, so its text is never shown.
func netErr(err error) string {
	var ne net.Error
	var ce *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || (errors.As(err, &ne) && ne.Timeout()):
		return "the host did not answer in time"
	case errors.As(err, &ce):
		return "the host's certificate does not hold"
	case dialed(err):
		return "nothing answered at the host's name"
	}
	return "the connection failed: check this machine's network, then run the command again"
}

// dialed is a fault before any byte of a request went out: nothing
// answered at the name.
func dialed(err error) bool {
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}

// words gives a host's words: printable ASCII, at most 120 characters
// (S16). It reads at most 1 KiB.
func words(resp *http.Response) string {
	why := resp.Header.Get("X-Reason")
	if why == "" {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxWords))
		why = string(b)
	}
	return asciiCut(why, 120)
}

func asciiCut(s string, max int) string {
	out := make([]byte, 0, max)
	for i := 0; i < len(s) && len(out) < max; i++ {
		if s[i] >= 0x20 && s[i] <= 0x7e {
			out = append(out, s[i])
		}
	}
	return string(out)
}

// said puts a host's words in a line: "it said: ...", or that it gave
// none.
func said(why string) string {
	if why == "" {
		return "it gave no words"
	}
	return "it said: " + why
}

// link is the host on record or an explicitly chosen store.
type link struct {
	c *http.Client
	a address
	t timeouts
}

func (e *env) link(a address) *link {
	t := standard
	if e.wait != nil {
		t = *e.wait
	}
	return &link{c: newClient(e.roots, t), a: a, t: t}
}

// relay is one conversation with the relay. card marks a card relay,
// whose words name no host.
type relay struct {
	ws   *websocket.Conn
	ctx  context.Context
	card bool
}

func (l *link) dialRelay(ctx context.Context) (*relay, error) {
	if l.a.secret == "" {
		// A public dial never gives instructions to replace a private
		// host or prints a response body from the server.
		return (cardLink{l: l}).dial(ctx, l.a.relay())
	}
	ws, resp, err := websocket.Dial(ctx, l.a.relay(), &websocket.DialOptions{HTTPClient: l.c, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if resp == nil {
			return nil, errors.New(netErr(err))
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden {
			// R3: the gate's answer.
			return nil, fmt.Errorf("the relay answered 403 at the upgrade (%s). The address on record is not current, or was pasted wrong. The person asks the operator for the current one, moves the file host away under another name, and runs bean-deliver host at their own terminal", said(words(resp)))
		}
		return nil, fmt.Errorf("the relay answered %d at the upgrade (%s). Try again later", resp.StatusCode, said(words(resp)))
	}
	ws.SetReadLimit(maxEvent) // N4
	return &relay{ws: ws, ctx: ctx}, nil
}

func (r *relay) close() { r.ws.Close(websocket.StatusNormalClosure, "") }

func (r *relay) send(v ...any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return r.write(b)
}

func (r *relay) write(b []byte) error {
	if err := r.ws.Write(r.ctx, websocket.MessageText, b); err != nil {
		return r.ended(err)
	}
	return nil
}

// ended gives the words for a conversation that stopped (R6, R7, N5).
func (r *relay) ended(err error) error {
	switch {
	case r.ctx.Err() != nil:
		return errors.New("the relay did not answer in time")
	case websocket.CloseStatus(err) == websocket.StatusServiceRestart && !r.card:
		return errors.New("the host restarts, and it ended the conversation before its answer was whole. Run the command again in a minute")
	case errors.Is(err, websocket.ErrMessageTooBig):
		if r.card {
			return errors.New("the relay sent a message past 1 MiB")
		}
		return errors.New("the relay sent a message past 64 KiB")
	}
	return errors.New("the relay ended the conversation before its answer was whole")
}

// next reads one message: its label and the rest.
func (r *relay) next() (string, []json.RawMessage, error) {
	return r.readFrame(false)
}

// Existing readers accept both frame types. The sender AUTH exchange
// requires text throughout.
func (r *relay) readFrame(textOnly bool) (string, []json.RawMessage, error) {
	kind, b, err := r.ws.Read(r.ctx)
	if err != nil {
		return "", nil, r.ended(err)
	}
	if textOnly && kind != websocket.MessageText {
		return "", nil, errNotOfForm
	}
	var m []json.RawMessage
	var label string
	if json.Unmarshal(b, &m) != nil || len(m) == 0 || json.Unmarshal(m[0], &label) != nil {
		return "", nil, errNotOfForm
	}
	return label, m[1:], nil
}

// probe names the one request that may go out before AUTH.
const probe = "probe"

var errOpenInbox = errors.New("the public inbox answered without asking the reader to sign in. Choose another inbox")

var errNotOfForm = errors.New("the relay sent a message that is not of its form")

// waitOK reads until the OK for id, and gives its flag and words. A
// challenge while waiting for the answer never triggers another signature.
// A reader at a public inbox takes no notice before the sign-in counts.
func (r *relay) waitOK(id string, reader bool) (bool, string, error) {
	for {
		label, m, err := r.next()
		if err != nil {
			return false, "", err
		}
		var got string
		var why *string
		var ok *bool
		if label != "OK" || len(m) != 3 || json.Unmarshal(m[0], &got) != nil || got != id {
			if reader && label == "EVENT" {
				return false, "", errOpenInbox
			}
			continue
		}
		// JSON null must not count as a refusal or an empty reason.
		if json.Unmarshal(m[1], &ok) != nil || ok == nil || json.Unmarshal(m[2], &why) != nil || why == nil {
			return false, "", errNotOfForm
		}
		return *ok, asciiCut(*why, 120), nil
	}
}

// errUnknown is a notice that went out with no answer: the relay may hold
// it, or not.
type errUnknown struct{ why string }

func (e errUnknown) Error() string { return e.why }

// senderAuth signs one inbound challenge using a key made only here.
// It never receives the delivery, wrap or upload key.
// This fresh socket has no other request awaiting a reply.
func (r *relay) senderAuth(origin string, now func() time.Time) error {
	label, m, err := r.readFrame(true)
	if err != nil {
		return err
	}
	// Reject replacement characters too. JSON decoding can otherwise
	// repair a malformed challenge before the client signs it.
	var challenge string
	if label != "AUTH" || len(m) != 1 || json.Unmarshal(m[0], &challenge) != nil ||
		challenge == "" || strings.ContainsRune(challenge, utf8.RuneError) {
		return errors.New("the inbox did not give a sender challenge on connection")
	}
	auth := nostr.Event{Kind: nostr.KindClientAuthentication, CreatedAt: nostr.Timestamp(now().Unix()),
		Tags: nostr.Tags{{"relay", origin}, {"challenge", challenge}}}
	one := nostr.GeneratePrivateKey()
	if len(one) != 64 {
		return errors.New("the random source failed")
	}
	if err := auth.Sign(one); err != nil {
		return errors.New("could not sign the inbox challenge")
	}
	// The signed reply can be larger than the challenge that fit on input.
	b, err := json.Marshal([]any{"AUTH", auth})
	if err != nil || len(b) > maxEvent {
		return errors.New("the sender AUTH message does not fit within 64 KiB")
	}
	if err := r.write(b); err != nil {
		return err
	}
	// A second challenge, a malformed OK or an unrelated answer stops
	// here. Never print a public relay's words or retry the publication.
	label, m, err = r.readFrame(true)
	if err != nil {
		return err
	}
	var id string
	var accepted bool
	var reason *string
	if len(m) != 3 || label != "OK" || json.Unmarshal(m[0], &id) != nil || id != auth.ID ||
		json.Unmarshal(m[1], &accepted) != nil || !accepted || json.Unmarshal(m[2], &reason) != nil ||
		reason == nil || strings.ContainsRune(*reason, utf8.RuneError) {
		return errors.New("the inbox did not confirm disposable sender AUTH")
	}
	return nil
}

// publish sends one wrap. Only an explicit public send can sign AUTH.
// An end after the wrap went out is errUnknown: the relay may hold it.
func (l *link) publish(ctx context.Context, w nostr.Event, disposable bool, now func() time.Time) error {
	if disposable && l.a.secret != "" {
		return errors.New("disposable sender AUTH needs a public inbox")
	}
	ctx, cancel := context.WithTimeout(ctx, l.t.relay)
	defer cancel()
	r, err := l.dialRelay(ctx)
	if err != nil {
		return err
	}
	defer r.close()
	if disposable {
		if err := r.senderAuth(l.a.relay(), now); err != nil {
			return fmt.Errorf("%w. No notice was sent", err)
		}
	}
	if err := r.send("EVENT", w); err != nil {
		return errUnknown{err.Error()}
	}
	ok, why, err := r.waitOK(w.ID, false)
	if err != nil {
		return errUnknown{err.Error()}
	}
	if !ok && l.a.secret == "" {
		return errors.New("the inbox answered OK false. It may still deliver the notice")
	}
	if !ok {
		return fmt.Errorf("the relay did not take the notice (%s)", said(why))
	}
	return nil
}

// fetchWraps asks for the reader's own wraps, after AUTH with the
// delivery key, and gives each until EOSE. full says that more may wait
// (R8): a private host gives 1000 at most. A public relay can give fewer
// than it holds, so there the client asks again for older ones. A CLOSED, or an end before EOSE, is no
// empty inbox (R4, R6).
func (l *link) fetchWraps(ctx context.Context, sk, pk string, now time.Time) (out [][]byte, full bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, l.t.relay)
	defer cancel()
	r, err := l.dialRelay(ctx)
	if err != nil {
		return nil, false, err
	}
	defer r.close()
	var gate sync.Mutex
	asked := false // by the relay: after its challenge no probe goes out
	if l.a.secret == "" {
		// Some public relays challenge only after a request. Ask for one
		// notice when the relay stays silent. Its answer is never used.
		ask := time.AfterFunc(l.t.ask, func() {
			gate.Lock()
			defer gate.Unlock()
			if !asked {
				r.send("REQ", probe, map[string]any{"kinds": []int{nostr.KindGiftWrap}, "#p": []string{pk}, "limit": 1})
			}
		})
		defer ask.Stop()
	}
	var challenge string
	for challenge == "" {
		label, m, err := r.next()
		if err != nil {
			return nil, false, err
		}
		if label == "AUTH" && len(m) == 1 {
			json.Unmarshal(m[0], &challenge)
			// The delivery key signs no repaired or oversized text.
			if len(challenge) > maxWords || strings.ContainsRune(challenge, utf8.RuneError) {
				return nil, false, errNotOfForm
			}
		}
		// Notices without a sign-in would be open to anyone who asks.
		if l.a.secret == "" && (label == "EVENT" || label == "EOSE") {
			return nil, false, errOpenInbox
		}
	}
	gate.Lock()
	asked = true
	gate.Unlock()
	url := l.a.relay()
	auth := nostr.Event{Kind: nostr.KindClientAuthentication, CreatedAt: nostr.Timestamp(now.Unix()),
		Tags: nostr.Tags{{"relay", url}, {"challenge", challenge}}}
	if err := auth.Sign(sk); err != nil {
		return nil, false, err
	}
	if err := r.send("AUTH", auth); err != nil {
		return nil, false, err
	}
	ok, why, err := r.waitOK(auth.ID, l.a.secret == "")
	if err != nil {
		return nil, false, err
	}
	if !ok {
		// R5: distinguish a public refusal from a stale private path.
		if l.a.secret == "" {
			return nil, false, errors.New("the public inbox refused AUTH. Check the chosen relay and this machine's clock")
		}
		return nil, false, fmt.Errorf("the relay refused the AUTH (%s). The address on record may not be current, or this machine's clock may be more than 10 minutes off. The person checks the clock first, then asks the operator for the current address", said(why))
	}
	filter := map[string]any{"kinds": []int{nostr.KindGiftWrap}, "#p": []string{pk}, "limit": maxWraps}
	if l.a.secret != "" {
		out, err = r.page("inbox", filter, true)
		return out, len(out) == maxWraps, err
	}
	seen := map[string]bool{}
	until := int64(math.MaxInt64)
	most := 2       // the largest answer so far
	before := false // the client went on before a whole second
	for n := 1; ; n++ {
		page, err := r.page(fmt.Sprintf("inbox%d", n), filter, false)
		if err != nil && n > 1 {
			return out, true, nil // the relay gave an answer, and no older one
		}
		if err != nil {
			return nil, false, err
		}
		most = max(most, len(page))
		fresh, oldest, newest, size := 0, until, int64(0), 0
		met := map[string]bool{} // of this page: receive counts a wrap that came twice in one
		for _, raw := range page {
			id, at := wrapPlace(raw)
			oldest, newest = min(oldest, at), max(newest, at)
			if seen[id] {
				continue
			}
			met[id] = true
			fresh++
			out = append(out, raw)
		}
		for _, raw := range out {
			size += len(raw)
		}
		maps.Copy(seen, met)
		// Older ones that the relay left out of an answer show its limit.
		full = full || before && fresh > 0
		switch {
		case len(out) >= maxInbox || size >= maxInboxBytes:
			return out, true, nil
		case fresh > 0 && oldest >= 0 && oldest < math.MaxInt64:
			until = oldest
		case len(page) >= most && oldest == newest && oldest == until:
			// One second may hold more than the relay gives at a time. Go on
			// before it. A long answer may be the relay's limit, so some may
			// wait.
			full = full || len(page) >= leastPage
			if until == 0 {
				return out, full, nil
			}
			before = true
			until--
		default:
			// A relay that passes over until gives its newest again.
			return out, full || newest > until, nil
		}
		filter["until"] = until
	}
}

// wrapPlace is where a wrap stands in an answer: its id and its time. Only
// the exact names count, since receive reads the wrap that way later. A
// wrap without them does not move the place.
func wrapPlace(raw []byte) (id string, at int64) {
	var m map[string]json.RawMessage
	at = math.MaxInt64
	if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m["id"], &id) != nil || id == "" {
		return string(raw[:min(len(raw), maxEvent)]), at
	}
	if json.Unmarshal(m["created_at"], &at) != nil {
		at = math.MaxInt64
	}
	return id, at
}

// tooLarge keeps only the place of an event past 64 KiB. checkWrap refuses
// what is left, since it is no whole event.
func tooLarge(raw []byte) []byte {
	id, at := wrapPlace(raw)
	b, err := json.Marshal(map[string]any{"id": id[:min(len(id), 64)], "created_at": at})
	if err != nil {
		return []byte("null")
	}
	return b
}

// page asks once, and gives each event until EOSE.
func (r *relay) page(sub string, filter map[string]any, private bool) (out [][]byte, err error) {
	if err := r.send("REQ", sub, filter); err != nil {
		return nil, err
	}
	for {
		label, m, err := r.next()
		if err != nil {
			return nil, err
		}
		var id string
		if len(m) == 0 || json.Unmarshal(m[0], &id) != nil || id != sub {
			continue
		}
		switch label {
		case "EVENT":
			if len(m) != 2 {
				return nil, errNotOfForm
			}
			if len(out) >= maxWraps {
				return nil, errors.New("the relay sent more than the 1000 notices that one answer holds")
			}
			if !private && len(m[1]) > maxEvent {
				m[1] = tooLarge(m[1])
			}
			out = append(out, m[1])
		case "EOSE":
			if !private {
				r.send("CLOSE", sub)
			}
			return out, nil
		case "CLOSED":
			if !private {
				return nil, errors.New("the public inbox refused the request")
			}
			why := ""
			if len(m) == 2 {
				json.Unmarshal(m[1], &why)
			}
			return nil, fmt.Errorf("the relay refused the request (%s)", said(asciiCut(why, 120)))
		}
	}
}

// paced cancels a request whose body makes no progress for idle.
type paced struct {
	r    io.Reader
	t    *time.Timer
	idle time.Duration
}

func (p *paced) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.t.Reset(p.idle)
	}
	return n, err
}

func (l *link) blobCtx(ctx context.Context) (context.Context, *time.Timer, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, l.t.blob)
	t := time.AfterFunc(l.t.idle, cancel)
	return ctx, t, func() { t.Stop(); cancel() }
}

// authorize signs an authorization of kind 24242 for one verb with the
// upload's own key. The server tag is the host's name alone.
func (l *link) authorize(verb, hash, key string, now time.Time) (string, error) {
	ev := nostr.Event{Kind: 24242, CreatedAt: nostr.Timestamp(now.Unix()), Content: verb,
		Tags: nostr.Tags{{"t", verb}, {"x", hash}, {"expiration", strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10)}, {"server", l.a.host}}}
	if err := ev.Sign(key); err != nil {
		return "", err
	}
	b, err := ev.MarshalJSON()
	if err != nil {
		return "", err
	}
	return "Nostr " + base64.StdEncoding.EncodeToString(b), nil
}

// Status of a request that had no answer. noRequest: nothing answered at
// the name, so no byte of it went out. noAnswer: it went out, or may have.
const (
	noRequest = -1
	noAnswer  = 0
)

func status(err error) int {
	if dialed(err) {
		return noRequest
	}
	return noAnswer
}

// upload puts the bytes. The request states its length. The answer is
// not parsed: the read-back by hash is the check.
func (l *link) upload(ctx context.Context, body []byte, hash, key string, now time.Time, code string) (int, error) {
	auth, err := l.authorize("upload", hash, key, now)
	if err != nil {
		return noRequest, err
	}
	ctx, t, stop := l.blobCtx(ctx)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, l.a.blob()+"/upload", &paced{r: bytes.NewReader(body), t: t, idle: l.t.idle})
	if err != nil {
		return noRequest, err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Authorization", auth)
	if code != "" {
		req.Header.Set("Bean-Write", code)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := l.c.Do(req)
	if err != nil {
		return status(err), errors.New(netErr(err))
	}
	defer resp.Body.Close()
	// BUD-02 distinguishes a new blob from an existing one. Both need read-back.
	created := l.a.secret == "" && resp.StatusCode == http.StatusCreated
	if resp.StatusCode != http.StatusOK && !created {
		if l.a.secret == "" {
			return resp.StatusCode, fmt.Errorf("the store answered %d", resp.StatusCode)
		}
		return resp.StatusCode, fmt.Errorf("the host answered %d (%s)", resp.StatusCode, said(words(resp)))
	}
	// The answer is drained to 4 KiB, and not read. The cap fails no
	// test alone, as the read caps do.
	io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	return resp.StatusCode, nil
}

// BUD-12 also permits an empty acknowledgement. Only public stores
// use that rule. The caller still has to check for a fresh 404.
func (l *link) deleteOK(status int) bool {
	return status == http.StatusOK || (l.a.secret == "" && status == http.StatusNoContent)
}

// remove deletes a blob with one upload's key (T3). It gives the status
// and the host's words.
func (l *link) remove(ctx context.Context, hash, key string, now time.Time) (int, string) {
	auth, err := l.authorize("delete", hash, key, now)
	if err != nil {
		return noRequest, "the authorization could not be signed"
	}
	ctx, _, stop := l.blobCtx(ctx)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, l.a.blob()+"/"+hash, nil)
	if err != nil {
		return noRequest, "the request could not be made"
	}
	req.Header.Set("Authorization", auth)
	resp, err := l.c.Do(req)
	if err != nil {
		return status(err), netErr(err)
	}
	defer resp.Body.Close()
	if l.deleteOK(resp.StatusCode) {
		// Drained to 4 KiB, and not read: no test alone, as above.
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
		return resp.StatusCode, ""
	}
	if l.a.secret == "" {
		return resp.StatusCode, "the store did not confirm deletion"
	}
	return resp.StatusCode, words(resp)
}

// fetch gets a blob by its hash, with no authorization, and reads at most
// the stated size and one byte (R25). It gives the status, or noAnswer.
func (l *link) fetch(ctx context.Context, hash string, size int64) ([]byte, int, error) {
	ctx, t, stop := l.blobCtx(ctx)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.a.blob()+"/"+hash, nil)
	if err != nil {
		return nil, noAnswer, err
	}
	resp, err := l.c.Do(req)
	if err != nil {
		return nil, status(err), errors.New(netErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if l.a.secret == "" {
			return nil, resp.StatusCode, fmt.Errorf("the store answered %d", resp.StatusCode)
		}
		return nil, resp.StatusCode, fmt.Errorf("the host answered %d (%s)", resp.StatusCode, said(words(resp)))
	}
	t.Reset(l.t.idle)
	b, err := io.ReadAll(io.LimitReader(&paced{r: resp.Body, t: t, idle: l.t.idle}, size+1))
	if err != nil {
		return nil, noAnswer, errors.New("the fetch was cut, or made no progress")
	}
	return b, resp.StatusCode, nil
}
