package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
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

const testSecret = "abcdefghijklmnopqrstuvwxyz"

// clock is the injected clock of a test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}
func (c *clock) unix() int64 { return c.now().Unix() }

// safeBuf is a log that a test reads while the host writes it.
type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type fixture struct {
	t     *testing.T
	h     *Host
	srv   *httptest.Server
	clk   *clock
	dir   string
	log   *safeBuf
	addr  string // 127.0.0.1:port
	relay string // the address that a client dials
	blob  string // the base of the blob store
}

func testLimits() Limits {
	l := DefaultLimits()
	l.Header, l.Write, l.Idle = 2*time.Second, 2*time.Second, 5*time.Second
	l.UpIdle, l.UpTotal, l.Shutdown = 2*time.Second, 5*time.Second, time.Second
	return l
}

// start runs a host on loopback. public is the address in its settings,
// or "" for the address that it listens on.
func start(t *testing.T, lim Limits, public string) *fixture {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	addr := srv.Listener.Addr().String()
	if public == "" {
		public = "ws://" + addr
	}
	f := &fixture{t: t, srv: srv, clk: &clock{t: time.Now().Truncate(time.Second)}, dir: stateDir(t), log: &safeBuf{}, addr: addr}
	h, err := New(public, testSecret, f.dir, lim, f.clk.now, log.New(f.log, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	srv.Config = server(h, lim)
	srv.Start()
	t.Cleanup(func() { h.Close(); srv.Close(); h.Unlock() })
	f.relay = "ws://" + addr + "/" + testSecret
	f.blob = "http://" + addr + "/" + testSecret
	return f
}

func (f *fixture) keyOf(sk string) string { pk, _ := nostr.GetPublicKey(sk); return pk }

// stateDir is a state folder that New makes, inside one of the test.
func stateDir(t *testing.T) string { return filepath.Join(t.TempDir(), "state") }

func newKey() (sk, pk string) {
	sk = nostr.GeneratePrivateKey()
	pk, _ = nostr.GetPublicKey(sk)
	return sk, pk
}

// wrap makes a signed wrap to the reader p.
func wrap(t *testing.T, p string, exp, created int64, mod ...func(*nostr.Event)) nostr.Event {
	t.Helper()
	sk, _ := newKey()
	e := nostr.Event{Kind: 1059, CreatedAt: nostr.Timestamp(created), Content: "sealed bytes",
		Tags: nostr.Tags{{"p", p}, {"expiration", fmt.Sprint(exp)}}}
	for _, m := range mod {
		m(&e)
	}
	if err := e.Sign(sk); err != nil {
		t.Fatal(err)
	}
	return e
}

// client is one socket to the relay.
type client struct {
	t         *testing.T
	ws        *websocket.Conn
	challenge string
}

func (f *fixture) dial() *client {
	f.t.Helper()
	ws, _, err := websocket.Dial(context.Background(), f.relay, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	ws.SetReadLimit(1 << 24)
	c := &client{t: f.t, ws: ws}
	f.t.Cleanup(func() { ws.CloseNow() })
	m := c.read()
	if len(m) != 2 || m[0] != "AUTH" {
		f.t.Fatalf("the first message is not a challenge: %v", m)
	}
	c.challenge = m[1].(string)
	return c
}

func (c *client) send(v ...any) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	c.sendRaw(b)
}

func (c *client) sendRaw(b []byte) {
	c.t.Helper()
	if err := c.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
}

// read gives one message, or nil when nothing came in a second.
func (c *client) read() []any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, b, err := c.ws.Read(ctx)
	if err != nil {
		return nil
	}
	var m []any
	if err := json.Unmarshal(b, &m); err != nil {
		c.t.Fatalf("not JSON: %s", b)
	}
	return m
}

func (c *client) readRaw() []byte {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, b, err := c.ws.Read(ctx)
	if err != nil {
		c.t.Fatal(err)
	}
	return b
}

// publish sends a wrap and gives the OK.
func (c *client) publish(e nostr.Event) (bool, string) {
	c.t.Helper()
	b, _ := json.Marshal(e)
	c.sendRaw([]byte(`["EVENT",` + string(b) + `]`))
	m := c.read()
	if len(m) != 4 || m[0] != "OK" {
		c.t.Fatalf("no OK: %v", m)
	}
	return m[2].(bool), m[3].(string)
}

// authAs signs the challenge. mod changes the event before it is signed.
func (c *client) authAs(sk, relay string, mod ...func(*nostr.Event)) (bool, string) {
	c.t.Helper()
	pk, _ := nostr.GetPublicKey(sk)
	e := nostr.Event{PubKey: pk, Kind: 22242, CreatedAt: nostr.Now(),
		Tags: nostr.Tags{{"relay", relay}, {"challenge", c.challenge}}}
	for _, m := range mod {
		m(&e)
	}
	e.Sign(sk)
	c.send("AUTH", e)
	m := c.read()
	if len(m) != 4 || m[0] != "OK" {
		c.t.Fatalf("no OK: %v", m)
	}
	return m[2].(bool), m[3].(string)
}

// ask sends a request and gives each message until EOSE or CLOSED.
func (c *client) ask(id string, filters ...any) [][]any {
	c.t.Helper()
	c.send(append([]any{"REQ", id}, filters...)...)
	var out [][]any
	for {
		m := c.read()
		if m == nil {
			c.t.Fatalf("no EOSE or CLOSED after %v", out)
		}
		out = append(out, m)
		if m[0] == "EOSE" || m[0] == "CLOSED" || m[0] == "NOTICE" {
			return out
		}
	}
}

func events(ms [][]any) int {
	n := 0
	for _, m := range ms {
		if m[0] == "EVENT" {
			n++
		}
	}
	return n
}

func filterFor(p string) map[string]any {
	return map[string]any{"kinds": []int{1059}, "#p": []string{p}}
}

// authorization makes the header of kind 24242.
func authorization(t *testing.T, sk, verb, x string, exp int64, mod ...func(*nostr.Event)) string {
	t.Helper()
	e := nostr.Event{Kind: 24242, CreatedAt: nostr.Now(), Content: "blossom stuff",
		Tags: nostr.Tags{{"t", verb}, {"x", x}, {"expiration", fmt.Sprint(exp)}}}
	for _, m := range mod {
		m(&e)
	}
	if e.Sig == "" {
		e.Sign(sk)
	}
	b, _ := json.Marshal(e)
	return "Nostr " + base64.RawURLEncoding.EncodeToString(b)
}

func hashOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (f *fixture) do(method, path, auth string, body []byte, hdr ...string) *http.Response {
	f.t.Helper()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, f.blob+path, r)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// put uploads bytes with a new authorization of sk.
func (f *fixture) put(sk string, b []byte) *http.Response {
	f.t.Helper()
	return f.do("PUT", "/upload", authorization(f.t, sk, "upload", hashOf(b), f.clk.unix()+60), b)
}

// refused checks a refusal: its code, and one line of words with no
// colon, in X-Reason and in the body (B11).
func refused(t *testing.T, resp *http.Response, code int) string {
	t.Helper()
	body, _ := io.ReadAll(resp.Body)
	why := resp.Header.Get("X-Reason")
	if resp.StatusCode != code {
		t.Fatalf("status %d, want %d (%s)", resp.StatusCode, code, why)
	}
	if why == "" || strings.Contains(why, ":") || string(body) != why+"\n" {
		t.Fatalf("a refusal is one line with no colon, in X-Reason and the body: %q %q", why, body)
	}
	return why
}

func (f *fixture) files(sub string) []string {
	var out []string
	filepath.Walk(filepath.Join(f.dir, sub), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			out = append(out, strings.TrimPrefix(p, f.dir+"/"))
		}
		return nil
	})
	return out
}

// noFile checks that no blob and no temporary file is left.
func (f *fixture) noFile() {
	f.t.Helper()
	if got := append(f.files("blobs"), f.files("tmp")...); len(got) != 0 {
		f.t.Fatalf("files are left: %v", got)
	}
}

// raw sends bytes on a new TCP connection and reads one answer.
func (f *fixture) raw(req string) *http.Response {
	f.t.Helper()
	c, err := net.Dial("tcp", f.addr)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.Close() })
	c.Write([]byte(req))
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return resp
}
