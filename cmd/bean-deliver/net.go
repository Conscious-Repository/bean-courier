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
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// The network rules (3.11). One function makes the one client, for the
// relay and the blob store. No other code dials. A test passes it other
// roots, and nothing else.
const (
	dialTimeout  = 10 * time.Second
	relayTimeout = 2 * time.Minute  // the whole conversation with the relay
	idleTimeout  = 30 * time.Second // an upload or a fetch with no progress
	blobTimeout  = 30 * time.Minute // an upload or a fetch in all
	maxWords     = 1 << 10          // a refusal's words, read
	maxAnswer    = 4 << 10          // the answer to an upload, read
	maxWraps     = 1000             // one answer of the relay
)

// newClient is the one transport: https only (N1), no proxy (N2), no
// redirect (N3), and a timeout on each step (N5).
func newClient(roots *x509.CertPool) *http.Client {
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            (&net.Dialer{Timeout: dialTimeout}).DialContext,
		TLSHandshakeTimeout:    dialTimeout,
		TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ResponseHeaderTimeout:  idleTimeout,
		MaxResponseHeaderBytes: 16 << 10,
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
	var oe *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "the host did not answer in time"
	case errors.As(err, &ce):
		return "the host's certificate does not hold"
	case errors.As(err, &oe) && oe.Op == "dial":
		return "nothing answered at the host's name"
	}
	return "the connection failed"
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
	if len(out) == 0 {
		return "no words"
	}
	return string(out)
}

// relay is one conversation with the relay.
type relay struct {
	ws  *websocket.Conn
	ctx context.Context
}

func dialRelay(ctx context.Context, c *http.Client, url string) (*relay, error) {
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: c, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if resp != nil {
			// Lap two: R3, a 403 at the upgrade, with the words of host.
			return nil, fmt.Errorf("the relay answered %d at the upgrade (it said: %s)", resp.StatusCode, words(resp))
		}
		return nil, errors.New(netErr(err))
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
	if err := r.ws.Write(r.ctx, websocket.MessageText, b); err != nil {
		return errors.New("the relay closed the socket")
	}
	return nil
}

// next reads one message: its label and the rest.
func (r *relay) next() (string, []json.RawMessage, error) {
	_, b, err := r.ws.Read(r.ctx)
	if err != nil {
		// Lap two: R6, the words for a close before EOSE.
		return "", nil, errors.New("the relay ended the conversation before its answer was whole")
	}
	var m []json.RawMessage
	var label string
	if json.Unmarshal(b, &m) != nil || len(m) == 0 || json.Unmarshal(m[0], &label) != nil {
		return "", nil, errors.New("the relay sent a message that is not of its form")
	}
	return label, m[1:], nil
}

// waitOK reads until the OK for id, and gives its flag and words. A
// challenge on the way is not answered: an EVENT needs no AUTH.
func (r *relay) waitOK(id string) (bool, string, error) {
	for {
		label, m, err := r.next()
		if err != nil {
			return false, "", err
		}
		var got, why string
		var ok bool
		if label != "OK" || len(m) != 3 || json.Unmarshal(m[0], &got) != nil || got != id {
			continue
		}
		if json.Unmarshal(m[1], &ok) != nil || json.Unmarshal(m[2], &why) != nil {
			return false, "", errors.New("the relay sent an OK that is not of its form")
		}
		return ok, asciiCut(why, 120), nil
	}
}

// publish sends one wrap, with no AUTH: the relay learns no key of the
// sender. Any OK false is a failure.
func publish(ctx context.Context, c *http.Client, url string, w nostr.Event) error {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	r, err := dialRelay(ctx, c, url)
	if err != nil {
		return err
	}
	defer r.close()
	if err := r.send("EVENT", w); err != nil {
		return err
	}
	ok, why, err := r.waitOK(w.ID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("the relay did not take the notice (it said: %s)", why)
	}
	return nil
}

// fetchWraps asks for the reader's own wraps, after AUTH with the
// delivery key, and gives each until EOSE. A CLOSED, or an end before
// EOSE, is no empty inbox.
func fetchWraps(ctx context.Context, c *http.Client, url, sk, pk string, now time.Time) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	r, err := dialRelay(ctx, c, url)
	if err != nil {
		return nil, err
	}
	defer r.close()
	var challenge string
	for challenge == "" {
		label, m, err := r.next()
		if err != nil {
			return nil, err
		}
		if label == "AUTH" && len(m) == 1 {
			json.Unmarshal(m[0], &challenge)
		}
	}
	auth := nostr.Event{Kind: nostr.KindClientAuthentication, CreatedAt: nostr.Timestamp(now.Unix()),
		Tags: nostr.Tags{{"relay", url}, {"challenge", challenge}}}
	if err := auth.Sign(sk); err != nil {
		return nil, err
	}
	if err := r.send("AUTH", auth); err != nil {
		return nil, err
	}
	ok, why, err := r.waitOK(auth.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		// Lap two: R5, the two causes, the address and the clock.
		return nil, fmt.Errorf("the relay refused the AUTH (it said: %s)", why)
	}
	const sub = "inbox"
	if err := r.send("REQ", sub, map[string]any{"kinds": []int{nostr.KindGiftWrap}, "#p": []string{pk}, "limit": maxWraps}); err != nil {
		return nil, err
	}
	var out [][]byte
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
			if len(m) != 2 || len(out) >= maxWraps {
				return nil, errors.New("the relay sent more than its answer holds")
			}
			out = append(out, m[1])
		case "EOSE":
			// Lap two: R8, an answer of 1000 says that more may wait.
			return out, nil
		case "CLOSED":
			why := ""
			if len(m) == 2 {
				json.Unmarshal(m[1], &why)
			}
			return nil, fmt.Errorf("the relay refused the request (it said: %s)", asciiCut(why, 120))
		}
	}
}

// paced cancels a request whose body makes no progress for idleTimeout.
type paced struct {
	r io.Reader
	t *time.Timer
}

func (p *paced) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.t.Reset(idleTimeout)
	}
	return n, err
}

func blobCtx(ctx context.Context) (context.Context, *time.Timer, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, blobTimeout)
	t := time.AfterFunc(idleTimeout, cancel)
	return ctx, t, func() { t.Stop(); cancel() }
}

// upload puts the bytes with an authorization of kind 24242 that the
// upload's own key signs. The server tag is the host's name alone. The
// request states its length. The answer is not parsed: the read-back by
// hash is the check.
func upload(ctx context.Context, c *http.Client, a address, body []byte, hash, key string, now time.Time) error {
	ev := nostr.Event{Kind: 24242, CreatedAt: nostr.Timestamp(now.Unix()), Content: "upload",
		Tags: nostr.Tags{{"t", "upload"}, {"x", hash}, {"expiration", strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10)}, {"server", a.host}}}
	if err := ev.Sign(key); err != nil {
		return err
	}
	auth, err := ev.MarshalJSON()
	if err != nil {
		return err
	}
	ctx, t, stop := blobCtx(ctx)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, a.blob()+"/upload", &paced{r: bytes.NewReader(body), t: t})
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Authorization", "Nostr "+base64.StdEncoding.EncodeToString(auth))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.Do(req)
	if err != nil {
		return errors.New(netErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the host answered %d (it said: %s)", resp.StatusCode, words(resp))
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	return nil
}

// fetch gets a blob by its hash, with no authorization, and reads at most
// the stated size and one byte (R25). It gives the status, or 0 when no
// answer came.
func fetch(ctx context.Context, c *http.Client, a address, hash string, size int64) ([]byte, int, error) {
	ctx, t, stop := blobCtx(ctx)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.blob()+"/"+hash, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, 0, errors.New(netErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("the host answered %d (it said: %s)", resp.StatusCode, words(resp))
	}
	t.Reset(idleTimeout)
	b, err := io.ReadAll(io.LimitReader(&paced{r: resp.Body, t: t}, size+1))
	if err != nil {
		return nil, resp.StatusCode, errors.New("the fetch was cut, or made no progress")
	}
	return b, resp.StatusCode, nil
}
