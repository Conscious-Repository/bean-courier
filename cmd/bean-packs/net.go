package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// The network rules, copied from cmd/bean-deliver/net.go: newClient,
// onlyTLS, timeouts, standard, paced, netErr, dialed and words. dialRelay,
// send, next, ended, fetch and the timer of blobCtx are adapted to an
// address with no secret. No other code dials.
const (
	maxWords  = 1 << 10  // a host's words, read
	maxHeader = 16 << 10 // the headers of an answer
	maxEvent  = 64 << 10 // one event, and one line of a file
	maxPublic = 1 << 20  // one message of a relay that anyone writes to
	maxAnswer = 1000     // the events of one request
	maxPack   = 64 << 20 // one pack, as bean's pack.MaxBytes
)

// timeouts are the limits of each step, the client's own.
type timeouts struct {
	dial  time.Duration // to connect, and for TLS
	relay time.Duration // the whole talk with one relay
	idle  time.Duration // a fetch with no progress, and a header
	blob  time.Duration // a fetch in all
}

var standard = timeouts{dial: 10 * time.Second, relay: 2 * time.Minute, idle: 30 * time.Second, blob: 30 * time.Minute}

// newClient is the one transport: https only, no proxy, no redirect, and
// a timeout on each step.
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

// netErr gives the tool's own words for a fault. An error of Go's HTTP
// client holds the whole address, so its text is never shown.
func netErr(err error) string {
	var ne net.Error
	var ce *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || (errors.As(err, &ne) && ne.Timeout()):
		return "it did not answer in time"
	case errors.As(err, &ce):
		return "its certificate does not hold"
	case dialed(err):
		return "nothing answered there"
	}
	return "the connection failed: check this machine's network"
}

// dialed is a fault before any byte of a request went out.
func dialed(err error) bool {
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}

// words gives a host's words, quoted. It reads at most 1 KiB. The
// client's read of a header of the courier's host is cut: a pack host
// sets none.
func words(resp *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxWords))
	return said(string(b))
}

// said puts a text that is not the tool's own after "it said:".
func said(why string) string {
	if why == "" {
		return "it gave no words"
	}
	return "it said: " + quoted(why)
}

// link is the one client, with its times.
type link struct {
	c *http.Client
	t timeouts
}

func (e *env) link() *link {
	t := standard
	if e.wait != nil {
		t = *e.wait
	}
	return &link{c: newClient(e.roots, t), t: t}
}

// relay is one talk with one relay.
type relay struct {
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
}

func (l *link) dialRelay(ctx context.Context, url string) (*relay, error) {
	ctx, cancel := context.WithTimeout(ctx, l.t.relay)
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: l.c, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		defer cancel()
		if resp == nil {
			return nil, errors.New(netErr(err))
		}
		defer resp.Body.Close()
		return nil, fmt.Errorf("it answered %d at the upgrade, and %s", resp.StatusCode, words(resp))
	}
	ws.SetReadLimit(maxPublic)
	return &relay{ws: ws, ctx: ctx, cancel: cancel}, nil
}

func (r *relay) close() {
	r.ws.Close(websocket.StatusNormalClosure, "")
	r.cancel()
}

func (r *relay) send(v ...any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := r.ws.Write(r.ctx, websocket.MessageText, b); err != nil {
		return r.ended(err)
	}
	return nil
}

// ended gives the words for a talk that stopped.
func (r *relay) ended(err error) error {
	switch {
	case r.ctx.Err() != nil:
		return errors.New("it did not answer in time")
	case errors.Is(err, websocket.ErrMessageTooBig):
		return errors.New("it sent a message past 1 MiB")
	}
	return errors.New("it ended the talk before its answer was whole")
}

// next reads one message: its label and the rest.
func (r *relay) next() (string, []json.RawMessage, error) {
	_, b, err := r.ws.Read(r.ctx)
	if err != nil {
		return "", nil, r.ended(err)
	}
	var m []json.RawMessage
	var label string
	if json.Unmarshal(b, &m) != nil || len(m) == 0 || json.Unmarshal(m[0], &label) != nil {
		return "", nil, errNotOfForm
	}
	return label, m[1:], nil
}

var errNotOfForm = errors.New("it sent a message that is not of its form")

func packFilter() map[string]any {
	return map[string]any{"kinds": []int{announceKind}, "#t": []string{mark}, "limit": maxAnswer}
}

// Only browse asks for announcements of any key. It sends no local choices.
func (l *link) browse(ctx context.Context, url string) ([]json.RawMessage, error) {
	r, err := l.dialRelay(ctx, url)
	if err != nil {
		return nil, err
	}
	defer r.close()
	return r.request("bean-packs-0", packFilter())
}

// answer is what one relay gave for each key, before any check.
type answer struct {
	events map[string][]json.RawMessage // by key
	full   []string                     // keys that got exactly 1000
}

// ask sends one request for each key, one after another, and reads each
// until the relay says that it has no more. It answers no AUTH. Each
// event for the request counts, whatever it is. More than 1000, a
// CLOSED, or an end before EOSE fails the whole relay: what it sent
// before is not given.
func (l *link) ask(ctx context.Context, url string, keys []string) (*answer, error) {
	r, err := l.dialRelay(ctx, url)
	if err != nil {
		return nil, err
	}
	defer r.close()
	a := &answer{events: map[string][]json.RawMessage{}}
	for i, key := range keys {
		sub := fmt.Sprintf("bean-packs-%d", i)
		filter := packFilter()
		filter["authors"] = []string{key}
		got, err := r.request(sub, filter)
		if err != nil {
			return nil, err
		}
		if len(got) == maxAnswer {
			a.full = append(a.full, key)
		}
		a.events[key] = got
	}
	return a, nil
}

// A failed request gives no events, even those sent before the failure.
func (r *relay) request(sub string, filter map[string]any) ([]json.RawMessage, error) {
	if err := r.send("REQ", sub, filter); err != nil {
		return nil, err
	}
	got, err := r.read(sub)
	if err != nil {
		return nil, err
	}
	if err := r.send("CLOSE", sub); err != nil {
		return nil, err
	}
	return got, nil
}

// read reads the events of one request until its EOSE. A message for
// another request is passed over.
func (r *relay) read(sub string) ([]json.RawMessage, error) {
	var out []json.RawMessage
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
			if len(out) >= maxAnswer {
				return nil, errors.New("it sent more than the 1000 events that the request allowed")
			}
			if len(m[1]) > maxEvent {
				m[1] = json.RawMessage("null") // no announcement, but it counts to 1000
			}
			out = append(out, m[1])
		case "EOSE":
			return out, nil
		case "CLOSED":
			why := ""
			if len(m) == 2 {
				json.Unmarshal(m[1], &why)
			}
			return nil, fmt.Errorf("it refused the request, and %s", said(why))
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

// fetch gets one pack by its digest from one host line, with no
// authorization, and reads at most 64 MiB and one byte.
func (l *link) fetch(ctx context.Context, host, digest string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, l.t.blob)
	t := time.AfterFunc(l.t.idle, cancel)
	defer func() { t.Stop(); cancel() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/"+digest, nil)
	if err != nil {
		return nil, errors.New("the request could not be made")
	}
	resp, err := l.c.Do(req)
	if err != nil {
		return nil, errors.New(netErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("it answered %d, a redirect, which this tool does not follow", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %d, and %s", resp.StatusCode, words(resp))
	}
	t.Reset(l.t.idle)
	b, err := io.ReadAll(io.LimitReader(&paced{r: resp.Body, t: t, idle: l.t.idle}, maxPack+1))
	if err != nil {
		return nil, errors.New("the fetch was cut, or made no progress")
	}
	if len(b) > maxPack {
		return nil, errors.New("it sent more than 64 MiB, which no pack is")
	}
	return b, nil
}
