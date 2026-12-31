package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const openURL = "wss://open.example"
const testLine = "https://open.example " + testSecret

func config(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// nil selects all readers. A non-nil empty slice suspends receipt.
func openFixture(t *testing.T, readers ...string) *fixture {
	t.Helper()
	var file string
	if readers != nil {
		var lines string
		for _, key := range readers {
			lines += key + "\n"
		}
		file = config(t, lines)
	}
	srv := httptest.NewUnstartedServer(nil)
	addr := srv.Listener.Addr().String()
	f := &fixture{t: t, srv: srv, clk: &clock{t: time.Now().Truncate(time.Second)}, dir: stateDir(t), log: &safeBuf{}, addr: addr}
	h, err := openHost(openURL, f.dir, config(t, testLine+"\n"), file, readers == nil, testLimits(), f.clk.now, log.New(f.log, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	srv.Config = server(h, h.lim)
	srv.Start()
	t.Cleanup(func() { h.Close(); srv.Close(); h.Unlock() })
	f.relay = "ws://" + addr
	f.blob = "http://" + addr
	return f
}

func TestOpenBlobs(t *testing.T) {
	f := openFixture(t)
	sk, _ := newKey()
	otherSK, _ := newKey()
	blob := []byte("open host synthetic blob payload")
	hash := hashOf(blob)
	exp := f.clk.unix() + 60
	withServer := func(e *nostr.Event) {
		e.CreatedAt = nostr.Timestamp(f.clk.unix())
		e.Tags = append(e.Tags, nostr.Tag{"server", "open.example"})
	}
	do := func(method, path, auth string, body []byte, writes ...string) *http.Response {
		t.Helper()
		var r io.Reader
		if body != nil {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequest(method, f.srv.URL+path, r)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		for _, w := range writes {
			req.Header.Add("Bean-Write", w)
		}
		resp, err := f.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	putAuth := authorization(t, sk, "upload", hash, exp, withServer)
	for name, writes := range map[string][]string{
		"missing":   nil,
		"wrong":     {"wrong-write-secret"},
		"duplicate": {testSecret, testSecret},
	} {
		if resp := do("PUT", "/upload", putAuth, blob, writes...); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s Bean-Write: status %d, want 4xx", name, resp.StatusCode)
		}
	}
	if resp := do("GET", "/"+hash, "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET before upload: status %d, want 404", resp.StatusCode)
	}

	refused(t, do("PUT", "/upload", "", blob, testSecret), 401)
	for _, tags := range []nostr.Tags{nil, {{"server", "other.example"}}, {{"server", "open.example"}, {"server", "elsewhere"}}, {{"server", "open.example", "extra"}}} {
		auth := authorization(t, sk, "upload", hash, exp, func(e *nostr.Event) { e.Tags = append(e.Tags, tags...) })
		refused(t, do("PUT", "/upload", auth, blob, testSecret), 401)
	}
	refused(t, do("GET", "/"+hash, "", nil), 404)
	resp := do("PUT", "/upload", putAuth, blob, testSecret)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /upload: status %d (%s)", resp.StatusCode, resp.Header.Get("X-Reason"))
	}
	var desc struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&desc); err != nil {
		t.Fatalf("decode descriptor: %v", err)
	}
	if desc.URL != "https://open.example/"+hash || strings.Contains(desc.URL, testSecret) || desc.SHA256 != hash || desc.Size != int64(len(blob)) {
		t.Fatalf("unexpected descriptor: %+v", desc)
	}

	resp = do("GET", "/"+hash, "", nil)
	if got, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || !bytes.Equal(got, blob) {
		t.Fatalf("GET /%s: status %d, body mismatch", hash, resp.StatusCode)
	}
	if resp = do("HEAD", "/"+hash, "", nil); resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(blob)) {
		t.Fatalf("HEAD /%s: status %d, len %d", hash, resp.StatusCode, resp.ContentLength)
	}

	for _, path := range []string{"/" + hash + "?x", "//" + hash, "/" + testSecret + "/" + hash, "/list", "/" + hash + "/"} {
		refused(t, do("GET", path, "", nil), 404)
	}
	refused(t, do("DELETE", "/"+hash, authorization(t, sk, "delete", hash, exp), nil, testSecret), 401)
	if resp = do("DELETE", "/"+hash, authorization(t, otherSK, "delete", hash, exp, withServer), nil); resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Fatalf("DELETE wrong key: status %d, want 4xx", resp.StatusCode)
	}
	if resp = do("GET", "/"+hash, "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("blob missing after refused DELETE: status %d", resp.StatusCode)
	}
	if resp = do("DELETE", "/"+hash, authorization(t, sk, "delete", hash, exp, withServer), nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /%s: status %d (%s)", hash, resp.StatusCode, resp.Header.Get("X-Reason"))
	}
	if resp = do("GET", "/"+hash, "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET after DELETE: status %d, want 404", resp.StatusCode)
	}
}

func TestOpenInbox(t *testing.T) {
	sk, key := newKey()
	other, peer := newKey()
	stranger, no := newKey()
	f := openFixture(t, key, peer)
	send := f.dial()
	now := f.clk.unix()
	if ok, _ := send.publish(wrap(t, no, now+600, now)); ok {
		t.Fatal("stored a wrap for an unhosted key")
	}
	if ok, _ := send.authAs(stranger, openURL); ok {
		t.Fatal("served an unhosted key")
	}
	for _, to := range []string{key, peer} {
		if ok, why := send.publish(wrap(t, to, now+600, now)); !ok {
			t.Fatalf("send without AUTH: %s", why)
		}
	}
	if ms := send.ask("before", filterFor(key)); events(ms) != 0 || ms[len(ms)-1][0] != "CLOSED" {
		t.Fatal("sender could read without AUTH")
	}
	r := f.dial()
	for _, addr := range []string{openURL + "/", openURL + "/secret", openURL + "?x", openURL + "#x", "wss://user@open.example", "wss://OPEN.example"} {
		if ok, _ := r.authAs(sk, addr); ok {
			t.Fatalf("accepted nonliteral origin %s", addr)
		}
	}
	for _, i := range []int{0, 1} {
		if ok, _ := r.authAs(sk, openURL, func(e *nostr.Event) { e.Tags[i] = append(e.Tags[i], "extra") }); ok {
			t.Fatal("extra AUTH tag value")
		}
	}
	if ok, _ := r.authAs(sk, openURL, func(e *nostr.Event) { e.Tags[1][1] = send.challenge }); ok {
		t.Fatal("wrong challenge")
	}
	for i, pair := range [][2]string{{sk, key}, {other, peer}} {
		if ok, why := r.authAs(pair[0], openURL); !ok {
			t.Fatal(why)
		}
		for j, to := range []string{key, peer} {
			ms := r.ask("get", filterFor(to))
			if i == j {
				if len(ms) != 2 || ms[0][0] != "EVENT" || ms[1][0] != "EOSE" {
					t.Fatal("missing own event")
				}
			} else if events(ms) != 0 || ms[len(ms)-1][0] != "CLOSED" {
				t.Fatal("read another inbox")
			}
		}
	}
	if strings.Contains(f.log.String(), key) || strings.Contains(f.log.String(), testSecret) {
		t.Fatal("sensitive log")
	}
	suspend := openFixture(t, []string{}...)
	if ok, _ := suspend.dial().publish(wrap(t, key, now+600, now)); ok {
		t.Fatal("empty file allowed delivery")
	}
	all := openFixture(t)
	if ok, _ := all.dial().publish(wrap(t, no, now+600, now)); !ok {
		t.Fatal("all-readers refused valid wrap")
	}
	if ok, _ := all.dial().authAs(stranger, openURL); !ok {
		t.Fatal("all-readers refused valid AUTH")
	}
}

func TestOpenRestart(t *testing.T) {
	sk, key := newKey()
	up, _ := newKey()
	body := random(500)
	hash := hashOf(body)
	root := stateDir(t)
	lg := log.New(io.Discard, "", 0)
	tag := func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"server", "open.example"}) }
	start := func(code, readers string) *fixture {
		h, err := openHost(openURL, root, config(t, "https://open.example "+code), config(t, readers), false, testLimits(), time.Now, lg)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h)
		t.Cleanup(func() { h.Close(); srv.Close(); h.Unlock() })
		return &fixture{t: t, srv: srv, h: h, relay: "ws" + strings.TrimPrefix(srv.URL, "http"), blob: srv.URL}
	}
	stop := func(f *fixture) { f.h.Close(); f.srv.Close(); f.h.Unlock() }
	now := time.Now().Unix()
	auth := authorization(t, up, "upload", hash, now+600, tag)
	f := start(testSecret, key+"\n")
	if got := f.do("PUT", "/upload", auth, body, "Bean-Write", testSecret); got.StatusCode != 200 {
		t.Fatal(got.StatusCode)
	}
	if ok, _ := f.dial().publish(wrap(t, key, now+600, now)); !ok {
		t.Fatal("first send")
	}
	stop(f)
	rotated := strings.Repeat("b", 26)
	f = start(rotated, "")
	refused(t, f.do("PUT", "/upload", auth, body, "Bean-Write", testSecret), 403)
	if ok, _ := f.dial().authAs(sk, openURL); ok {
		t.Fatal("removed reader could still log in")
	}
	if resp := f.do("GET", "/"+hash, "", nil); resp.StatusCode != 200 {
		t.Fatal("lost blob on rotation")
	}
	if got := f.do("DELETE", "/"+hash, authorization(t, up, "delete", hash, now+600, tag), nil); got.StatusCode != 200 {
		t.Fatal("rotation blocked existing uploader's delete")
	}
	stop(f)
	f = start(rotated, key+"\n")
	reader := f.dial()
	if ok, _ := reader.authAs(sk, openURL); !ok || events(reader.ask("q", filterFor(key))) != 1 {
		t.Fatal("pending notice lost when key readded")
	}
	refused(t, f.do("GET", "/"+hash, "", nil), 404)
	if got := f.do("PUT", "/upload", auth, body, "Bean-Write", rotated); got.StatusCode != 200 {
		t.Fatal("rotated grant refused")
	}
}

// A stranger who fills a mailbox hides nothing: the next sender is told.
// Another mailbox still takes notices.
func TestOpenMailboxFull(t *testing.T) {
	f := openFixture(t)
	sk, key := newKey()
	_, peer := newKey()
	c, now := f.dial(), f.clk.unix()
	var last nostr.Event
	for i := 0; i < f.h.lim.Answer; i++ {
		last = wrap(t, key, now+600, now+int64(i%300))
		if ok, why := c.publish(last); !ok {
			t.Fatalf("notice %d: %s", i, why)
		}
	}
	if ok, why := c.publish(wrap(t, key, now+600, now)); ok || !strings.Contains(why, "mailbox is full") {
		t.Fatalf("a full mailbox: %v %s", ok, why)
	}
	if ok, why := c.publish(last); !ok || !strings.Contains(why, "duplicate") {
		t.Fatalf("a duplicate in a full mailbox: %v %s", ok, why)
	}
	if ok, why := c.publish(wrap(t, peer, now+600, now)); !ok {
		t.Fatalf("another mailbox: %s", why)
	}
	if ok, why := c.authAs(sk, openURL); !ok {
		t.Fatal(why)
	}
	if ms := c.ask("all", filterFor(key)); events(ms) != f.h.lim.Answer {
		t.Fatalf("%d notices", events(ms))
	}
}

// Many senders at once do not pass the cap together. A notice that has
// expired leaves its place before the sweep.
func TestOpenMailboxRace(t *testing.T) {
	f := openFixture(t)
	_, key := newKey()
	now, most := f.clk.unix(), f.h.lim.Answer
	add := func(i int, exp int64) bool {
		ok, _ := f.h.store.AddWrap(key, fmt.Sprintf("%064x", i), exp, []byte("{}"))
		return ok
	}
	var took atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < most+40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if add(i, now+5) {
				took.Add(1)
			}
		}()
	}
	wg.Wait()
	if int(took.Load()) != most {
		t.Fatalf("took %d of at most %d", took.Load(), most)
	}
	f.clk.add(6 * time.Second)
	if !add(most+50, now+600) {
		t.Fatal("expired notices still fill the mailbox")
	}
}
