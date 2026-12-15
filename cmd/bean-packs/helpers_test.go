package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// The example of scope 3.1. nak 0.22.3 signed it, with a key made for the
// example, and not the library that checks it here. Its digest is that of
// bean's made-up fixture pack, testdata/SYNTHETIC-survey.pack.
const (
	exampleEvent  = `{"kind":1063,"id":"a241e458fbe0a95d2009d15d4c7a8f94bb01baf0c2b28eba052ade5cdd629c7e","pubkey":"3de6c9a668ade6524d82df9cc03119589512e84105f1703606a00abb22e0f235","created_at":1796319398,"tags":[["x","6bbce73702a06d6b3f7e6e76973889e767d04e3f727ffaafdbe2e5f72d2331da"],["ox","6bbce73702a06d6b3f7e6e76973889e767d04e3f727ffaafdbe2e5f72d2331da"],["m","application/json"],["size","37079"],["url","https://a.invalid/6bbce73702a06d6b3f7e6e76973889e767d04e3f727ffaafdbe2e5f72d2331da"],["fallback","https://b.invalid/6bbce73702a06d6b3f7e6e76973889e767d04e3f727ffaafdbe2e5f72d2331da"],["t","bean-pack"]],"content":"made-up survey pack, for an example","sig":"997afd10b1029448197f1a36b9d580a18fd00092c09d29a375f74580154e26c17016852dcad88fd5260a06b35d94085e3ba3de2fa9c9f9abc06103adb7494c26"}`
	exampleKey    = "3de6c9a668ade6524d82df9cc03119589512e84105f1703606a00abb22e0f235"
	exampleDigest = "6bbce73702a06d6b3f7e6e76973889e767d04e3f727ffaafdbe2e5f72d2331da"
	exampleTitle  = "made-up survey pack, for an example"
)

func fixture(t *testing.T) []byte {
	b, err := os.ReadFile("testdata/SYNTHETIC-survey.pack")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// signer is a made-up publisher key of a test.
type signer struct{ sk, pk string }

func newSigner(t *testing.T) signer {
	sk := nostr.GeneratePrivateKey()
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		t.Fatal(err)
	}
	return signer{sk, pk}
}

// announce signs an announcement of digest, whole by NIP-94, with the mark.
func (s signer) announce(t *testing.T, digest, title string) nostr.Event {
	return s.sign(t, 1063, title, nostr.Tags{{"x", digest}, {"ox", digest}, {"m", "application/json"}, {"size", "37079"},
		{"url", "https://url.invalid/" + digest}, {"fallback", "https://fallback.invalid/" + digest}, {"t", "bean-pack"}})
}

func (s signer) sign(t *testing.T, kind int, content string, tags nostr.Tags) nostr.Event {
	e := nostr.Event{Kind: kind, CreatedAt: nostr.Timestamp(time.Now().Unix()), Tags: tags, Content: content}
	if err := e.Sign(s.sk); err != nil {
		t.Fatal(err)
	}
	return e
}

func raw(t *testing.T, e nostr.Event) json.RawMessage {
	b, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// standRelay is a made-up relay on loopback with TLS. For each REQ it
// sends the events held for the filter's one author ("" for browse),
// then EOSE, unless a hook plays the answer. It logs each REQ as it came.
type standRelay struct {
	s      *httptest.Server
	mu     sync.Mutex
	events map[string][]json.RawMessage // by author
	reqs   [][]byte
	labels []string // the label of each message of the tool
	closes int
	// first runs on each new socket before any read. play answers one
	// REQ in place of the default, and gives true when it did.
	first func(ctx context.Context, c *websocket.Conn)
	play  func(ctx context.Context, c *websocket.Conn, sub, author string) bool
}

func newRelay(t *testing.T) *standRelay {
	r := &standRelay{events: map[string][]json.RawMessage{}}
	r.s = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.s.Close)
	return r
}

func (r *standRelay) url() string { return "wss://" + strings.TrimPrefix(r.s.URL, "https://") }

func (r *standRelay) hold(author string, raws ...json.RawMessage) {
	r.mu.Lock()
	r.events[author] = append(r.events[author], raws...)
	r.mu.Unlock()
}

func (r *standRelay) requests() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.reqs...)
}

func send(ctx context.Context, c *websocket.Conn, v ...any) error {
	b, _ := json.Marshal(v)
	return c.Write(ctx, websocket.MessageText, b)
}

func sendRaw(ctx context.Context, c *websocket.Conn, sub string, e json.RawMessage) error {
	b := []byte(`["EVENT",` + mustJSON(sub) + `,` + string(e) + `]`)
	return c.Write(ctx, websocket.MessageText, b)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (r *standRelay) serve(w http.ResponseWriter, req *http.Request) {
	c, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx := req.Context()
	if r.first != nil {
		r.first(ctx, c)
	}
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m []json.RawMessage
		var label, sub string
		if json.Unmarshal(b, &m) == nil && len(m) > 0 && json.Unmarshal(m[0], &label) == nil {
			r.mu.Lock()
			r.labels = append(r.labels, label)
			r.mu.Unlock()
		}
		if json.Unmarshal(b, &m) != nil || len(m) < 2 || json.Unmarshal(m[0], &label) != nil || json.Unmarshal(m[1], &sub) != nil {
			continue
		}
		if label == "CLOSE" {
			r.mu.Lock()
			r.closes++
			r.mu.Unlock()
			continue
		}
		if label != "REQ" {
			continue
		}
		r.mu.Lock()
		r.reqs = append(r.reqs, b)
		r.mu.Unlock()
		var f struct {
			Authors []string `json:"authors"`
		}
		author := ""
		if len(m) == 3 && json.Unmarshal(m[2], &f) == nil && len(f.Authors) == 1 {
			author = f.Authors[0]
		}
		if r.play != nil && r.play(ctx, c, sub, author) {
			continue
		}
		r.mu.Lock()
		evs := append([]json.RawMessage(nil), r.events[author]...)
		r.mu.Unlock()
		for _, e := range evs {
			sendRaw(ctx, c, sub, e)
		}
		send(ctx, c, "EOSE", sub)
	}
}

// standHost is a made-up host of packs on loopback with TLS. It serves
// GET /<path>/<sha256> from its blobs, unless a hook answers. It logs the
// path and the headers of each request.
type standHost struct {
	s      *httptest.Server
	prefix string
	mu     sync.Mutex
	blobs  map[string][]byte
	log    []string
	heads  []http.Header
	hook   func(w http.ResponseWriter, r *http.Request) bool
}

func newHost(t *testing.T, prefix string) *standHost {
	h := &standHost{blobs: map[string][]byte{}, prefix: prefix}
	h.s = httptest.NewTLSServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.s.Close)
	return h
}

func (h *standHost) line() string { return h.s.URL + h.prefix }

func (h *standHost) put(b []byte) string {
	d := sum(b)
	h.mu.Lock()
	h.blobs[d] = b
	h.mu.Unlock()
	return d
}

func (h *standHost) requests() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.log...)
}

func (h *standHost) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.log = append(h.log, r.Method+" "+r.URL.Path)
	h.heads = append(h.heads, r.Header.Clone())
	h.mu.Unlock()
	if h.hook != nil && h.hook(w, r) {
		return
	}
	d, ok := strings.CutPrefix(r.URL.Path, h.prefix+"/")
	h.mu.Lock()
	b, have := h.blobs[d]
	h.mu.Unlock()
	if !ok || !have || r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Write(b)
}

// world is one person's folder, with the roots of the stand-ins.
type world struct {
	t    *testing.T
	dir  string
	wait timeouts
	pool *x509.CertPool
}

// testWait is short, so that a test of a stall ends soon.
var testWait = timeouts{dial: 2 * time.Second, relay: 3 * time.Second, idle: 500 * time.Millisecond, blob: 5 * time.Second}

func newWorld(t *testing.T) *world {
	// httptest gives each server the same certificate.
	s := httptest.NewTLSServer(http.NotFoundHandler())
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	s.Close()
	dir := filepath.Join(t.TempDir(), "my packs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return &world{t: t, dir: dir, wait: testWait, pool: pool}
}

// choices writes the file of choices, as a person would.
func (w *world) choices(lines ...string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, "choices"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// run runs the tool in this world, and gives its output and exit code.
func (w *world) run(args ...string) (string, int) {
	var out bytes.Buffer
	wait := w.wait
	e := &env{out: &out, roots: w.pool, wait: &wait}
	code := run(e, append([]string{"-dir", w.dir}, args...))
	return out.String(), code
}

func (w *world) pack(d string) string { return filepath.Join(w.dir, "packs", d) }

func has(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Errorf("the output lacks %q:\n%s", s, out)
		}
	}
}

func hasNot(t *testing.T, out string, bad ...string) {
	t.Helper()
	for _, s := range bad {
		if strings.Contains(out, s) {
			t.Errorf("the output holds %q:\n%s", s, out)
		}
	}
}

func exitIs(t *testing.T, got, want int, out string) {
	t.Helper()
	if got != want {
		t.Fatalf("exit %d, want %d:\n%s", got, want, out)
	}
}

// noFile holds that nothing is at path.
func noFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Errorf("%s is there", path)
	}
}

// entries counts the entries of find.
func entries(out string) int { return strings.Count(out, "\npack ") }

const lastLine = "The page and this list are one publisher's word, by two ways. Neither is a check by a second party."
