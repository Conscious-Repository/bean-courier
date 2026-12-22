package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func random(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

// B1: the authorization of an upload, each check apart.
func TestB1Authorization(t *testing.T) {
	f := start(t, testLimits(), "wss://host.example")
	sk, _ := newKey()
	b := random(100)
	x, exp := hashOf(b), f.clk.unix()+60
	other := authorization(t, sk, "upload", x, exp)
	otherID := func(e *nostr.Event) { e.Sign(sk); e.ID = strings.Repeat("a", 64) }
	badSig := func(e *nostr.Event) { e.Sign(sk); e.Sig = strings.Repeat("0", 128) }
	cases := map[string]string{
		"no header":        "",
		"no Nostr prefix":  strings.TrimPrefix(other, "Nostr "),
		"not base64":       "Nostr !!!",
		"a bad signature":  authorization(t, sk, "upload", x, exp, badSig),
		"another id":       authorization(t, sk, "upload", x, exp, otherID),
		"another kind":     authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Kind = 1059 }),
		"t delete":         authorization(t, sk, "delete", x, exp),
		"two t":            authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"t", "upload"}) }),
		"two x":            authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"x", x}) }),
		"x in upper case":  authorization(t, sk, "upload", strings.ToUpper(x), exp),
		"expired":          authorization(t, sk, "upload", x, f.clk.unix()),
		"no expiration":    authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Tags = e.Tags[:2] }),
		"a time ahead":     authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.CreatedAt = nostr.Timestamp(f.clk.unix() + 301) }),
		"another server":   authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"server", "other.example"}) }),
		"a key upper case": authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { signUpper(t, e) }),
	}
	for name, a := range cases {
		if why := refused(t, f.do("PUT", "/upload", a, b), 401); why == "" {
			t.Errorf("%s was taken", name)
		}
	}
	// A refusal for no length: a body sent in chunks.
	req, _ := http.NewRequest("PUT", f.blob+"/upload", io.NopCloser(strings.NewReader(string(b))))
	req.Header.Set("Authorization", other)
	resp, _ := http.DefaultClient.Do(req)
	refused(t, resp, 411)
	f.noFile()
	// Either alphabet of base64, padded or not; a server tag that names this host.
	// An authorization whose base64 has each sign that the alphabets differ in.
	var raw []byte
	for i := 0; ; i++ {
		if i == 1000 {
			t.Fatal("no authorization has each sign of the alphabets")
		}
		raw, _ = base64.RawURLEncoding.DecodeString(strings.TrimPrefix(authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Content = strings.Repeat("?\u00ff~", 1+i%3) + fmt.Sprint(i) }), "Nostr "))
		if s := base64.StdEncoding.EncodeToString(raw); strings.Contains(s, "+") && strings.Contains(s, "/") && strings.HasSuffix(s, "=") {
			break
		}
	}
	for _, a := range []string{
		"Nostr " + base64.StdEncoding.EncodeToString(raw),
		"Nostr " + base64.RawStdEncoding.EncodeToString(raw),
		"Nostr " + base64.URLEncoding.EncodeToString(raw),
		authorization(t, sk, "upload", x, exp, func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"server", "HOST.example"}) }),
	} {
		if resp := f.do("PUT", "/upload", a, b); resp.StatusCode != 200 {
			t.Errorf("%s: %d %s", a[:20], resp.StatusCode, resp.Header.Get("X-Reason"))
		}
	}
	// Any key may sign.
	sk2, _ := newKey()
	if resp := f.put(sk2, random(10)); resp.StatusCode != 200 {
		t.Fatal("a new key")
	}
}

// B2: the bytes have the hash of the x tag, or 409 and no file.
// B3, a test of an absence: X-SHA-256 is not read.
func TestB2B3Hash(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, _ := newKey()
	b := random(100)
	refused(t, f.do("PUT", "/upload", authorization(t, sk, "upload", hashOf(random(100)), f.clk.unix()+60), b), 409)
	f.noFile()
	if resp := f.do("PUT", "/upload", authorization(t, sk, "upload", hashOf(b), f.clk.unix()+60), b, "X-SHA-256", hashOf(random(1))); resp.StatusCode != 200 {
		t.Fatalf("a wrong X-SHA-256: %d", resp.StatusCode)
	}
	if resp := f.put(sk, random(50)); resp.StatusCode != 200 {
		t.Fatalf("no X-SHA-256: %d", resp.StatusCode)
	}
}

// B4: at most 64 MiB. A false length does not pass.
func TestB4Size(t *testing.T) {
	lim := testLimits()
	lim.Blob = 1000
	f := start(t, lim, "")
	sk, _ := newKey()
	refused(t, f.put(sk, random(1001)), 413)
	f.noFile()
	if resp := f.put(sk, random(1000)); resp.StatusCode != 200 {
		t.Fatalf("at the cap: %d", resp.StatusCode)
	}
	// A length of 10 with 20 bytes, and an x of the 20.
	b := random(20)
	a := authorization(t, sk, "upload", hashOf(b), f.clk.unix()+60)
	resp := f.raw("PUT /" + testSecret + "/upload HTTP/1.1\r\nHost: x\r\nAuthorization: " + a + "\r\nContent-Length: 10\r\nConnection: close\r\n\r\n" + string(b))
	refused(t, resp, 409)
	// A length past the cap with fewer bytes.
	resp = f.raw("PUT /" + testSecret + "/upload HTTP/1.1\r\nHost: x\r\nAuthorization: " + a + "\r\nContent-Length: 1001\r\nConnection: close\r\n\r\n" + string(b))
	refused(t, resp, 413)
	if n := len(f.files("blobs")); n != 1 {
		t.Fatalf("%d blobs", n)
	}
}

// B5: a blob is served by its hash with these headers and no more.
func TestB5Get(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, _ := newKey()
	b := random(300)
	f.put(sk, b)
	x := hashOf(b)
	for _, m := range []string{"GET", "HEAD"} {
		resp := f.raw(m + " /" + testSecret + "/" + x + " HTTP/1.1\r\nHost: x\r\nRange: bytes=0-9\r\nAuthorization: Nostr x\r\nConnection: close\r\n\r\n")
		var keys []string
		for k := range resp.Header {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if resp.StatusCode != 200 || strings.Join(keys, " ") != "Cache-Control Content-Length Content-Type X-Content-Type-Options" ||
			resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Content-Type") != "application/octet-stream" ||
			resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Content-Length") != "300" {
			t.Fatalf("%s: %d %v", m, resp.StatusCode, resp.Header)
		}
		got, _ := io.ReadAll(resp.Body)
		if m == "GET" && string(got) != string(b) {
			t.Fatal("a range was served, or other bytes")
		}
	}
	for _, p := range []string{"/" + x + ".bin", "/" + strings.ToUpper(x), "/" + x[:63], "/" + x + "/", "/sha256:" + x} {
		refused(t, f.do("GET", p, "", nil), 404)
	}
}

// B6: a delete removes the upload of the key that signed it.
func TestB6Delete(t *testing.T) {
	f := start(t, testLimits(), "")
	up, _ := newKey()
	two, _ := newKey()
	other, _ := newKey()
	b := random(100)
	x := hashOf(b)
	f.put(up, b)
	del := func(sk, h string) *http.Response {
		return f.do("DELETE", "/"+h, authorization(t, sk, "delete", h, f.clk.unix()+60), nil)
	}
	refused(t, del(other, x), 403)
	if f.do("GET", "/"+x, "", nil).StatusCode != 200 {
		t.Fatal("not served after a delete by another key")
	}
	refused(t, f.do("DELETE", "/"+x, authorization(t, up, "upload", x, f.clk.unix()+60), nil), 401)
	refused(t, f.do("DELETE", "/"+x, authorization(t, up, "delete", hashOf(random(1)), f.clk.unix()+60), nil), 401)
	f.put(two, b)
	if del(up, x).StatusCode != 200 || f.do("GET", "/"+x, "", nil).StatusCode != 200 {
		t.Fatal("of two uploaders, one deleted, and the blob went")
	}
	if del(two, x).StatusCode != 200 {
		t.Fatal("the second uploader")
	}
	refused(t, f.do("GET", "/"+x, "", nil), 404)
	refused(t, del(two, x), 404)
	if n := len(f.files("blobs")) + len(f.files("uploads")); n != 0 || f.h.store.bytes != 0 {
		t.Fatalf("%d files and %d bytes stay", n, f.h.store.bytes)
	}
}

// B7: an upload dies 7 days after its arrival, rounded up to the hour.
func TestB7Death(t *testing.T) {
	lim := testLimits()
	f := start(t, lim, "")
	sk, pk := newKey()
	b := random(100)
	x := hashOf(b)
	f.put(sk, b)
	recs := f.files("uploads")
	if len(recs) != 1 {
		t.Fatalf("records: %v", recs)
	}
	round := int64(lim.Round.Seconds())
	death := (f.clk.unix() + int64(lim.Keep.Seconds()) + round - 1) / round * round
	if recs[0] != fmt.Sprintf("uploads/%s/%d-%s", x, death, pk) {
		t.Fatalf("record %s, want death %d", recs[0], death)
	}
	f.clk.add(time.Duration(death-f.clk.unix()-1) * time.Second)
	if f.put(sk, b).StatusCode != 200 || f.do("GET", "/"+x, "", nil).StatusCode != 200 {
		t.Fatal("not served a second before its death")
	}
	if got := f.files("uploads"); len(got) != 1 || got[0] != recs[0] {
		t.Fatalf("the same key again moved the time: %v", got)
	}
	f.clk.add(time.Second)
	refused(t, f.do("GET", "/"+x, "", nil), 404)
	if len(f.files("blobs")) != 1 {
		t.Fatal("the file went before a sweep")
	}
	f.h.store.Sweep(false)
	if n := len(f.files("blobs")) + len(f.files("uploads")); n != 0 {
		t.Fatalf("%d files after the sweep", n)
	}
	// A new key starts its own 7 days. A dead record of a live blob goes.
	f.put(sk, b)
	other, _ := newKey()
	f.clk.add(time.Hour)
	f.put(other, b)
	if n := len(f.files("uploads")); n != 2 {
		t.Fatalf("%d records", n)
	}
	f.clk.add(lim.Keep - time.Hour + time.Second)
	f.h.store.Sweep(false)
	if got := f.files("uploads"); len(got) != 1 || !strings.HasSuffix(got[0], "-"+f.keyOf(other)) || f.do("GET", "/"+x, "", nil).StatusCode != 200 {
		t.Fatalf("after the first death: %v", got)
	}
}

// B8: the sweep removes what has no pair, and each name of another form.
func TestB8Sweep(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	keep := random(10)
	f.put(sk, keep)
	blobOnly := hashOf([]byte("blob only"))
	recordOnly := hashOf([]byte("record only"))
	future := fmt.Sprint(f.clk.unix() + 3600)
	write := func(p string) {
		os.MkdirAll(filepath.Dir(filepath.Join(f.dir, p)), 0o700)
		os.WriteFile(filepath.Join(f.dir, p), []byte("{}"), 0o600)
	}
	for _, p := range []string{
		"blobs/" + blobOnly,
		"uploads/" + recordOnly + "/" + future + "-" + pk,
		"blobs/notahash", "uploads/notahash/x", "uploads/" + hashOf(keep) + "/junk",
		"wraps/notakey/x", "wraps/" + pk + "/junk", "wraps/notakey/" + future + "-" + pk + ".json",
		"uploads/notahash2/" + future + "-" + pk, // a folder of another form, with a record of the form "wraps/" + pk + "/" + future + "-xyz.json",
		"tmp/old", "tmp/new",
	} {
		write(p)
	}
	os.MkdirAll(filepath.Join(f.dir, "wraps", strings.Repeat("b", 64)), 0o700)
	old := f.clk.now().Add(-61 * time.Minute)
	os.Chtimes(filepath.Join(f.dir, "tmp/old"), old, old)
	recent := f.clk.now().Add(-time.Minute)
	os.Chtimes(filepath.Join(f.dir, "tmp/new"), recent, recent)
	f.h.store.Sweep(false)
	var got []string
	filepath.Walk(f.dir, func(p string, info os.FileInfo, err error) error {
		got = append(got, strings.TrimPrefix(p, f.dir))
		return nil
	})
	want := []string{"", "/blobs", "/blobs/" + hashOf(keep), "/lock", "/tmp", "/tmp/new", "/uploads", "/uploads/" + hashOf(keep),
		"/uploads/" + hashOf(keep) + "/" + strings.TrimPrefix(f.files("uploads")[0], "uploads/"+hashOf(keep)+"/"), "/wraps"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("after the sweep:\n%v\nwant\n%v", got, want)
	}
	if len(f.files("blobs")) != 1 || f.h.store.bytes != 10 || f.h.store.wraps != 0 {
		t.Fatalf("counts %d %d %d", len(f.files("blobs")), f.h.store.bytes, f.h.store.wraps)
	}
}

// stall starts an upload that sends its headers and part of its body.
func (f *fixture) stall(sk string, b []byte, part int) net.Conn {
	f.t.Helper()
	c, err := net.Dial("tcp", f.addr)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.Close() })
	a := authorization(f.t, sk, "upload", hashOf(b), f.clk.unix()+60)
	fmt.Fprintf(c, "PUT /%s/upload HTTP/1.1\r\nHost: x\r\nAuthorization: %s\r\nContent-Length: %d\r\n\r\n", testSecret, a, len(b))
	c.Write(b[:part])
	time.Sleep(200 * time.Millisecond)
	return c
}

func answer(t *testing.T, c net.Conn) *http.Response {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// B9: at most the cap, with the stated length of each upload in flight.
func TestB9Reservation(t *testing.T) {
	lim := testLimits()
	lim.Store = 150
	f := start(t, lim, "")
	sk, _ := newKey()
	a := random(100)
	c := f.stall(sk, a, 10)
	refused(t, f.put(sk, random(60)), 507)
	c.Write(a[10:])
	if resp := answer(t, c); resp.StatusCode != 200 {
		t.Fatalf("the first upload: %d", resp.StatusCode)
	}
	refused(t, f.put(sk, random(51)), 507)
	if resp := f.put(sk, random(50)); resp.StatusCode != 200 {
		t.Fatalf("at the cap: %d", resp.StatusCode)
	}
	if !strings.Contains(f.log.String(), "cap: store") {
		t.Fatal("the log has no cap")
	}
}

// B10: at most 4 uploads at once, and two timeouts.
func TestB10Uploads(t *testing.T) {
	lim := testLimits()
	lim.Uploads, lim.UpIdle, lim.UpTotal = 1, 300*time.Millisecond, 1500*time.Millisecond
	f := start(t, lim, "")
	sk, _ := newKey()
	a := random(100)
	t0 := time.Now()
	c := f.stall(sk, a, 10)
	refused(t, f.put(sk, random(10)), 503)
	// No progress: the upload ends, before the time in all.
	refused(t, answer(t, c), 408)
	if s := time.Since(t0); s > lim.UpTotal-500*time.Millisecond {
		t.Fatalf("no progress ended after %v", s)
	}
	f.noFile()
	// One byte at each interval still ends at the total.
	d, err := net.Dial("tcp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	b := random(100)
	fmt.Fprintf(d, "PUT /%s/upload HTTP/1.1\r\nHost: x\r\nAuthorization: %s\r\nContent-Length: 100\r\n\r\n", testSecret, authorization(t, sk, "upload", hashOf(b), f.clk.unix()+60))
	t0 = time.Now()
	go func() {
		for i := range b {
			if _, err := d.Write(b[i : i+1]); err != nil {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
	}()
	refused(t, answer(t, d), 408)
	if s := time.Since(t0); s < lim.UpTotal-100*time.Millisecond || s > lim.UpTotal+time.Second {
		t.Fatalf("it ended after %v", s)
	}
	f.noFile()
	if resp := f.put(sk, random(10)); resp.StatusCode != 200 {
		t.Fatalf("after: %d", resp.StatusCode)
	}
	// A refusal whose body never comes does not hold the connection.
	e, err := net.Dial("tcp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	fmt.Fprintf(e, "PUT /%s/upload HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n", testSecret)
	refused(t, answer(t, e), 401)
	e.SetReadDeadline(time.Now().Add(lim.Header + time.Second))
	if _, err := e.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the connection stays: %v", err)
	}
}

// B12: the answer to an upload is a descriptor.
func TestB12Descriptor(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, _ := newKey()
	b := random(42)
	resp := f.put(sk, b)
	var d struct {
		URL, SHA256, Type string
		Size, Uploaded    int64
	}
	json.NewDecoder(resp.Body).Decode(&d)
	if d.URL != f.blob+"/"+hashOf(b) || d.SHA256 != hashOf(b) || d.Size != 42 || d.Type != "application/octet-stream" {
		t.Fatalf("descriptor %+v", d)
	}
}

// B13, a test of an absence: nothing else answers.
func TestB13NothingElse(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	f.put(sk, random(10))
	for _, r := range [][2]string{
		{"GET", "/list/" + pk}, {"GET", "/list"}, {"PUT", "/mirror"}, {"PUT", "/media"}, {"HEAD", "/media"},
		{"PUT", "/report"}, {"HEAD", "/upload"}, {"GET", "/upload"}, {"POST", "/upload"}, {"OPTIONS", "/upload"},
		{"PATCH", "/" + hashOf(random(1))}, {"GET", "/"},
	} {
		resp := f.do(r[0], r[1], "", nil)
		if resp.StatusCode != 404 {
			t.Errorf("%s %s: %d", r[0], r[1], resp.StatusCode)
		}
	}
}

// L1, a test of an absence: the log holds no secret, hash, key or address.
// The race detector runs it with uploads, requests and a sweep at once.
func TestL1LogAndRace(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	var wg sync.WaitGroup
	var hashes []string
	var mu sync.Mutex
	for i := range 4 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			b := random(100 + i)
			f.put(sk, b)
			mu.Lock()
			hashes = append(hashes, hashOf(b))
			mu.Unlock()
		}()
		go func() {
			defer wg.Done()
			c := f.dial()
			c.publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix()))
			c.authAs(sk, f.relay)
			c.ask("a", filterFor(pk))
		}()
		go func() {
			defer wg.Done()
			f.h.store.Sweep(false)
		}()
	}
	wg.Wait()
	lim := f.h.lim
	lim.Wraps = 0
	f.h.store.lim.Wraps = 0
	c := f.dial()
	c.publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix()))
	f.h.store.Sweep(false)
	out := f.log.String()
	for _, s := range append(hashes, testSecret, pk, sk, "127.0.0.1", f.addr) {
		if strings.Contains(out, s) {
			t.Fatalf("the log holds %q:\n%s", s, out)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(line, "sweep: ") && !strings.HasPrefix(line, "cap: ") {
			t.Fatalf("a line of the log is not a count: %q", line)
		}
	}
	if !strings.Contains(out, "cap: wraps") {
		t.Fatal("no cap in the log")
	}
}

// B4: a body that ends before its stated length is not stored.
func TestB4EarlyEnd(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, _ := newKey()
	b := random(20)
	c, err := net.Dial("tcp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	a := authorization(t, sk, "upload", hashOf(b[:10]), f.clk.unix()+60)
	fmt.Fprintf(c, "PUT /%s/upload HTTP/1.1\r\nHost: x\r\nAuthorization: %s\r\nContent-Length: 20\r\n\r\n%s", testSecret, a, b[:10])
	c.(*net.TCPConn).CloseWrite()
	refused(t, answer(t, c), 408)
	f.noFile()
}

// pipes is a listener of net.Pipe connections, which hold no buffer: a
// write waits until the other end reads, on every system.
type pipes chan net.Conn

func (p pipes) Accept() (net.Conn, error) {
	c, ok := <-p
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (p pipes) Close() error   { return nil }
func (p pipes) Addr() net.Addr { return &net.TCPAddr{} }
func (p pipes) dial() net.Conn { a, b := net.Pipe(); p <- b; return a }

// B5: a fetch that takes no bytes ends, so it holds no file for ever.
func TestB5SlowFetch(t *testing.T) {
	lim := testLimits()
	lim.UpIdle = 300 * time.Millisecond
	f := start(t, lim, "")
	sk, _ := newKey()
	b := random(1 << 20)
	f.put(sk, b)
	ln := make(pipes)
	go server(f.h, lim).Serve(ln)
	c := ln.dial()
	defer c.Close()
	fmt.Fprintf(c, "GET /%s/%s HTTP/1.1\r\nHost: x\r\n\r\n", testSecret, hashOf(b))
	time.Sleep(time.Second)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, _ := io.Copy(io.Discard, c)
	if n >= int64(len(b)) {
		t.Fatalf("a fetch that read nothing for a second got all %d bytes", n)
	}
}

// The state folder is for its owner only, and for one program at a time.
func TestStateFolder(t *testing.T) {
	dir := stateDir(t)
	h, err := New("ws://127.0.0.1:1", testSecret, dir, testLimits(), time.Now, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New("ws://127.0.0.1:1", testSecret, dir, testLimits(), time.Now, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("a second program took the same state folder")
	}
	h.Close()
	h.Unlock()
	h2, err := New("ws://127.0.0.1:1", testSecret, dir, testLimits(), time.Now, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("after Unlock: %v", err)
	}
	h2.Close()
	h2.Unlock()
	open := filepath.Join(t.TempDir(), "open")
	os.Mkdir(open, 0o755)
	if _, err := New("ws://127.0.0.1:1", testSecret, open, testLimits(), time.Now, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("a state folder that others can read was taken")
	}
}

// B9: the uploads on record have a cap too, so tiny blobs or many keys
// cannot fill the disk with files.
func TestB9Records(t *testing.T) {
	lim := testLimits()
	lim.Records = 2
	f := start(t, lim, "")
	b := random(1)
	var keys []string
	for range 2 {
		sk, _ := newKey()
		keys = append(keys, sk)
		if resp := f.put(sk, b); resp.StatusCode != 200 {
			t.Fatalf("an upload under the cap: %d", resp.StatusCode)
		}
	}
	sk, _ := newKey()
	refused(t, f.put(sk, b), 507)
	refused(t, f.put(sk, random(2)), 507)
	f.do("DELETE", "/"+hashOf(b), authorization(t, keys[0], "delete", hashOf(b), f.clk.unix()+60), nil)
	if resp := f.put(sk, b); resp.StatusCode != 200 {
		t.Fatalf("after a delete: %d", resp.StatusCode)
	}
	f.h.store.Sweep(false)
	if f.h.store.records != 2 {
		t.Fatalf("the sweep counts %d uploads", f.h.store.records)
	}
}

// G1: a request to the relay's path that is not an upgrade, and whose
// body never comes, does not hold the connection.
func TestG1RelayBody(t *testing.T) {
	f := start(t, testLimits(), "")
	c, err := net.Dial("tcp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "POST /%s HTTP/1.1\r\nHost: x\r\nContent-Length: 100000\r\n\r\n", testSecret)
	answer(t, c)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatalf("the connection stays: %v", err)
	}
}

// G2: the secret file is for its owner only.
func TestG2SecretFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(p, []byte(testSecret+"\n"), 0o644)
	// No address can be listened on, so without the check run fails at once.
	if err := run("256.0.0.1:1", "ws://127.0.0.1:1", p, stateDir(t)); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a secret file that every user can read: %v", err)
	}
	if err := run("256.0.0.1:1", "ws://127.0.0.1:1", p+".none", stateDir(t)); err == nil || !strings.Contains(err.Error(), "not there") {
		t.Fatalf("no secret file: %v", err)
	}
	// A group may read it in systemd's folder of credentials, and nowhere else.
	os.Chmod(p, 0o440)
	if err := run("256.0.0.1:1", "ws://127.0.0.1:1", p, stateDir(t)); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a secret file of mode 0440 outside the credentials: %v", err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", filepath.Dir(p))
	if err := run("256.0.0.1:1", "ws://127.0.0.1:1", p, stateDir(t)); err == nil || strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a credential of mode 0440: %v", err)
	}
}

// B6: an expired upload that the sweep has not yet removed is 404 on
// delete, for the uploader and for another key.
func TestB6DeleteExpired(t *testing.T) {
	lim := testLimits()
	f := start(t, lim, "")
	up, _ := newKey()
	other, _ := newKey()
	b := random(100)
	x := hashOf(b)
	f.put(up, b)
	// Advance past expiry without sweeping.
	f.clk.add(lim.Keep + lim.Round + time.Second)
	del := func(sk string) *http.Response {
		return f.do("DELETE", "/"+x, authorization(t, sk, "delete", x, f.clk.unix()+60), nil)
	}
	refused(t, del(other), 404)
	refused(t, del(up), 404)
	// A second key uploads fresh while the first key's record is expired.
	f.put(up, b)
	f.clk.add(lim.Round + time.Second)
	f.put(other, b)
	f.clk.add(lim.Keep)
	refused(t, del(up), 403)
	if del(other).StatusCode != 200 {
		t.Fatal("the live uploader could not delete")
	}
}

// Commit rolls back a newly renamed blob and leaves counts intact when
// writing the upload record fails.
func TestCommitRollback(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, _ := newKey()
	b := random(64)
	x := hashOf(b)
	// Block uploads/<hash> with a regular file so s.put fails on MkdirAll.
	if err := os.WriteFile(filepath.Join(f.dir, "uploads", x), []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused(t, f.put(sk, b), 500)
	if _, err := os.Stat(filepath.Join(f.dir, "blobs", x)); !os.IsNotExist(err) {
		t.Fatalf("orphaned blob left after failed Commit: %v", err)
	}
	if f.h.store.bytes != 0 || f.h.store.records != 0 {
		t.Fatalf("counters not rolled back: bytes=%d records=%d", f.h.store.bytes, f.h.store.records)
	}
}

// Close keeps the state lock held until Unlock, after HTTP shutdown.
func TestCloseHoldsLock(t *testing.T) {
	f := start(t, testLimits(), "")
	f.h.Close()
	if _, err := openStore(f.dir, testLimits(), f.clk.now, log.New(io.Discard, "", 0), false); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Fatalf("lock was released before Unlock: %v", err)
	}
	f.h.Unlock()
	st, err := openStore(f.dir, testLimits(), f.clk.now, log.New(io.Discard, "", 0), false)
	if err != nil {
		t.Fatalf("lock not released after Unlock: %v", err)
	}
	st.lock.Close()
}
