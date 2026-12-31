package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip49"
)

// standIn is a made-up host: a blob store and a relay on one address, as
// the host is. Each part does as the host does, unless the test gives it
// an answer recorded in testdata, a file of frames for the socket, or a
// hook. It logs each request.
type standIn struct {
	t      *testing.T
	s      *httptest.Server
	mu     sync.Mutex
	blobs  map[string][]byte
	keys   map[string][]string // the keys that uploaded each hash
	wraps  []json.RawMessage
	log    []string          // PUT, GET <hash>, DELETE <hash> <key>, UPGRADE
	answer map[string]string // PUT, GET, DELETE or UPGRADE: a file of testdata/http
	frames string            // a file of testdata/relay, played on the socket
	hook   map[string]func(w http.ResponseWriter, r *http.Request) bool
	ok     []any  // the OK of an EVENT, after its id: true and "" when nil
	req    []byte // the last REQ, as the client sent it
	secret string // the segment that opens the gate: a test may set a new one

	challenge []any                     // first frame, nil for the usual challenge, empty for none
	mode      string                    // a fault of a public relay, for page_test.go
	most      int                       // the most wraps of one answer, newest first; 0 gives all
	reqs      atomic.Int32              // each REQ, before or after AUTH
	late      string                    // what a REQ before AUTH gets: "AUTH", or the label of an answer without one
	binaryAck bool                      // send the AUTH result as a binary frame
	authReply func(nostr.Event) [][]any // replies on this socket, nil result closes it
}

func newStandIn(t *testing.T) *standIn {
	si := &standIn{t: t, secret: madeUpSecret, blobs: map[string][]byte{}, keys: map[string][]string{}, answer: map[string]string{}, hook: map[string]func(http.ResponseWriter, *http.Request) bool{}}
	si.s = httptest.NewTLSServer(http.HandlerFunc(si.serve))
	t.Cleanup(si.s.Close)
	return si
}

func (si *standIn) roots() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(si.s.Certificate())
	return p
}

// address is the line that the operator gives.
func (si *standIn) address() string { return si.s.URL + "/" + si.secret }

// rootsOf is one set of roots for the certificates of several stand-ins,
// for a person who dials more than one.
func rootsOf(sis ...*standIn) *x509.CertPool {
	p := x509.NewCertPool()
	for _, si := range sis {
		p.AddCert(si.s.Certificate())
	}
	return p
}

// hold makes the stand-in hold a blob under a hash, for the public halves
// of the keys that uploaded it.
func (si *standIn) hold(hash string, pubs ...string) {
	si.mu.Lock()
	defer si.mu.Unlock()
	si.blobs[hash] = []byte("made-up bytes")
	si.keys[hash] = pubs
}

func (si *standIn) logged(prefix string) int {
	si.mu.Lock()
	defer si.mu.Unlock()
	n := 0
	for _, l := range si.log {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func (si *standIn) note(s string) {
	si.mu.Lock()
	si.log = append(si.log, s)
	si.mu.Unlock()
}

func (si *standIn) serve(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+si.secret)
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	kind := r.Method
	if r.Header.Get("Upgrade") != "" {
		kind = "UPGRADE"
	}
	hash := strings.TrimPrefix(rest, "/")
	switch kind {
	case "UPGRADE":
		si.note("UPGRADE")
	case "GET":
		si.note("GET " + hash)
	case "PUT":
		si.note("PUT")
	case "DELETE":
		si.note("DELETE " + hash + " " + authKey(r))
	}
	if h := si.hook[kind]; h != nil && h(w, r) {
		return
	}
	if f := si.answer[kind]; f != "" {
		playAnswer(si.t, w, f)
		return
	}
	if kind == "UPGRADE" {
		si.relay(w, r)
		return
	}
	si.mu.Lock()
	defer si.mu.Unlock()
	switch kind {
	case "PUT":
		b, _ := io.ReadAll(r.Body)
		h := hashOf(b)
		si.blobs[h] = b
		si.keys[h] = append(si.keys[h], authKey(r))
		fmt.Fprintf(w, `{"sha256":"%s","size":%d}`, h, len(b))
	case "GET":
		b, ok := si.blobs[hash]
		if !ok {
			w.Header().Set("X-Reason", "the host has no blob under this hash")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(b)
	case "DELETE":
		ks, ok := si.keys[hash]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		key, left := authKey(r), []string{}
		for _, k := range ks {
			if k != key {
				left = append(left, k)
			}
		}
		if len(left) == len(ks) {
			w.Header().Set("X-Reason", "only a key that uploaded this blob can delete it")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		si.keys[hash] = left
		if len(left) == 0 {
			delete(si.blobs, hash)
			delete(si.keys, hash)
		}
	}
}

// authKey is the key that signed a request's authorization.
func authKey(r *http.Request) string {
	b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(r.Header.Get("Authorization"), "Nostr "))
	var ev nostr.Event
	if json.Unmarshal(b, &ev) != nil {
		return ""
	}
	return ev.PubKey
}

// relay is the socket: it plays a file of frames, or does as the host.
func (si *standIn) relay(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx := r.Context()
	if si.frames != "" {
		playFrames(si.t, ctx, ws, si.frames)
		return
	}
	put := func(v ...any) {
		b, _ := json.Marshal(v)
		ws.Write(ctx, websocket.MessageText, b)
	}
	si.mu.Lock()
	challenge := si.challenge
	si.mu.Unlock()
	if challenge == nil {
		challenge = []any{"AUTH", "a made-up challenge"}
	}
	if len(challenge) > 0 && si.late == "" {
		put(challenge...)
	}
	authed := false
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m []json.RawMessage
		var label, sub string
		var ev nostr.Event
		if json.Unmarshal(b, &m) != nil || len(m) < 2 || json.Unmarshal(m[0], &label) != nil {
			continue
		}
		switch label {
		case "AUTH":
			json.Unmarshal(m[1], &ev)
			if si.secret == "" {
				ok, err := ev.CheckSignature()
				if err != nil || !ok || !ev.CheckID() || ev.Kind != nostr.KindClientAuthentication ||
					!ev.Tags.ContainsAny("relay", []string{inboxURL(si)}) || len(challenge) != 2 || !ev.Tags.ContainsAny("challenge", []string{fmt.Sprint(challenge[1])}) {
					si.t.Error("invalid public inbox AUTH")
				}
				authed = true
				si.note("AUTH " + ev.PubKey)
			}
			if si.authReply != nil {
				replies := si.authReply(ev)
				if replies == nil {
					return
				}
				for _, reply := range replies {
					if si.binaryAck {
						b, _ := json.Marshal(reply)
						ws.Write(ctx, websocket.MessageBinary, b)
					} else {
						put(reply...)
					}
				}
			} else {
				put("OK", ev.ID, true, "")
			}
		case "EVENT":
			json.Unmarshal(m[1], &ev)
			ok := si.ok
			// A public inbox may retain a wrap despite refusing it.
			if ok == nil || si.secret == "" {
				si.mu.Lock()
				si.wraps = append(si.wraps, m[1])
				si.mu.Unlock()
			}
			if ok == nil {
				ok = []any{true, ""}
			}
			put(append([]any{"OK", ev.ID}, ok...)...)
		case "REQ":
			si.reqs.Add(1)
			json.Unmarshal(m[1], &sub)
			if si.secret == "" && !authed {
				si.note("ASK " + sub)
				switch si.late {
				case "":
					si.t.Error("read without AUTH")
				case "AUTH":
					put(challenge...)
					put("CLOSED", sub, "auth-required: sign in")
				case "EVENT":
					put("EVENT", sub, json.RawMessage(`{}`))
				default:
					put(si.late, sub)
				}
				continue
			}
			si.mu.Lock()
			si.req = b
			ws := append([]json.RawMessage{}, si.wraps...)
			si.mu.Unlock()
			f := m[2]
			if si.mode == "no until" {
				f = []byte("{}")
			}
			if si.mode == "one request" && sub != "inbox1" {
				put("CLOSED", sub, "rate-limited: slow down")
				continue
			}
			if si.most > 0 {
				ws = newest(ws, f, si.most)
			}
			for _, w := range ws {
				put("EVENT", sub, w)
			}
			put("EOSE", sub)
			if si.mode == "closes" {
				return
			}
		}
	}
}

// playAnswer writes a recorded HTTP answer: a status line, headers, an
// empty line and the body.
func playAnswer(t *testing.T, w http.ResponseWriter, name string) {
	b, err := os.ReadFile(filepath.Join("testdata", "http", name))
	if err != nil {
		t.Errorf("the answer %s: %v", name, err)
		return
	}
	head, body, _ := strings.Cut(string(b), "\n\n")
	ls := strings.Split(head, "\n")
	code, _ := strconv.Atoi(ls[0])
	for _, h := range ls[1:] {
		k, v, _ := strings.Cut(h, ": ")
		w.Header().Set(k, strings.ReplaceAll(v, `\e`, "\x1b"))
	}
	w.WriteHeader(code)
	io.WriteString(w, strings.ReplaceAll(body, `\e`, "\x1b"))
}

// playFrames plays a file of testdata/relay. Each line is one step:
//
//	send <text>        a frame; {sub} and {id} are the client's last, and
//	                   {wrap-a} is testdata/relay/wrap-a.json
//	expect <label>     read one message of the client with that label
//	wrap <name>        ["EVENT", sub, testdata/relay/<name>.json]
//	pad <n> <name>     the same, with spaces to n bytes in all
//	repeat <n> <name>  wrap, n times
//	close <code>       close the socket with that code
//	stall              wait until the client goes
func playFrames(t *testing.T, ctx context.Context, ws *websocket.Conn, name string) {
	f, err := os.Open(filepath.Join("testdata", "relay", name))
	if err != nil {
		t.Errorf("the frames %s: %v", name, err)
		return
	}
	defer f.Close()
	var sub, id string
	put := func(s string) {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "{sub}", sub), "{id}", id)
		s = wrapRef.ReplaceAllStringFunc(s, func(m string) string {
			return strings.TrimSpace(string(readTestdata(t, "relay", m[1:len(m)-1]+".json")))
		})
		ws.Write(ctx, websocket.MessageText, []byte(s))
	}
	event := func(name string, n int) string {
		w := strings.TrimSpace(string(readTestdata(t, "relay", name+".json")))
		s := fmt.Sprintf(`["EVENT",%q,%s]`, sub, w)
		if n > len(s) {
			s = fmt.Sprintf(`["EVENT",%q,`, sub) + strings.Repeat(" ", n-len(s)) + w + "]"
		}
		return s
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		op, arg, _ := strings.Cut(line, " ")
		switch op {
		case "send":
			put(arg)
		case "expect":
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var m []json.RawMessage
			var label string
			json.Unmarshal(b, &m)
			if len(m) > 0 {
				json.Unmarshal(m[0], &label)
			}
			if label != arg {
				t.Errorf("%s: the client sent %s, not %s", name, label, arg)
				return
			}
			var ev struct {
				ID string `json:"id"`
			}
			if label == "REQ" && len(m) > 1 {
				json.Unmarshal(m[1], &sub)
			} else if len(m) > 1 && json.Unmarshal(m[1], &ev) == nil {
				id = ev.ID
			}
		case "wrap":
			put(event(arg, 0))
		case "pad":
			n, w, _ := strings.Cut(arg, " ")
			k, _ := strconv.Atoi(n)
			put(event(w, k))
		case "repeat":
			n, w, _ := strings.Cut(arg, " ")
			k, _ := strconv.Atoi(n)
			for range k {
				put(event(w, 0))
			}
		case "close":
			code, _ := strconv.Atoi(arg)
			ws.Close(websocket.StatusCode(code), "")
			return
		case "stall":
			for {
				if _, _, err := ws.Read(ctx); err != nil {
					return
				}
			}
		default:
			t.Errorf("%s: no step %q", name, op)
			return
		}
	}
}

var wrapRef = regexp.MustCompile(`\{wrap-[a-z0-9]+\}`)

func readTestdata(t *testing.T, parts ...string) []byte {
	b, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The recordings of testdata were made with these made-up keys, at the
// clock recordedAt. A test reads them at recordedAt and an hour.
const (
	readerSK   = "5c0f7d3b1a6e94c2d8f0b7a3e5c19d42f6a8b0c3e7d5f1a9b2c4e6d8f0a1b3c5"
	senderSK   = "3e8a1c5f7b9d2e4f6a8c0e2b4d6f8a1c3e5b7d9f0a2c4e6b8d1f3a5c7e9b0d2f"
	recordedAt = 1767225600 // 2026-01-01 00:00 UTC
)

var record = flag.Bool("record", false, "write the recordings of testdata again")

// TestRecord writes the recordings again, with -record only: two
// packages of random bytes after an age header, a wrap of each from the
// sender to the reader, and a second wrap of the first notice.
func TestRecord(t *testing.T) {
	if !*record {
		t.Skip("-record writes testdata again")
	}
	spk, _ := nostr.GetPublicKey(senderSK)
	rpk, _ := nostr.GetPublicKey(readerSK)
	now := time.Unix(recordedAt, 0)
	os.MkdirAll("testdata/blob", 0o755)
	for i, name := range []string{"a", "b"} {
		pkg := sealedLike(600 + 100*i)
		os.WriteFile("testdata/blob/"+name+".bean", pkg, 0o644)
		share := make([]byte, 32)
		copy(share, []byte("made-up share id of package "+name))
		n := notice{sha256: hashOf(pkg), size: int64(len(pkg)), share: "sha256:" + fmt.Sprintf("%x", share)}
		names := []string{name}
		if name == "a" {
			names = append(names, "a2")
		}
		for _, w := range names {
			ev, err := buildWrap(senderSK, spk, rpk, n, expiration(now), now)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := ev.MarshalJSON()
			os.WriteFile("testdata/relay/wrap-"+w+".json", append(b, '\n'), 0o644)
		}
	}
}

// recorded is a package of testdata/blob.
type recorded struct {
	body  []byte
	hash  string
	share string
}

func recording(t *testing.T, name string) recorded {
	b := readTestdata(t, "blob", name+".bean")
	ev, err := readEvent(bytes.TrimSpace(readTestdata(t, "relay", "wrap-"+name+".json")), true)
	if err != nil {
		t.Fatal(err)
	}
	o, err := openLayers(ev, expiration(time.Unix(recordedAt, 0)), readerSK)
	if err != nil {
		t.Fatalf("the recording of %s does not open: %v", name, err)
	}
	return recorded{body: b, hash: hashOf(b), share: o.n.share}
}

// recordedReader is the reader of the recordings: its key, the stand-in
// as its host, and the sender pinned as "sender", all at the recorded
// clock and an hour.
func recordedReader(t *testing.T, si *standIn) *person {
	p := newPerson(t)
	p.roots = si.roots()
	p.clock = func() time.Time { return time.Unix(recordedAt+3600, 0) }
	os.MkdirAll(p.dir, 0o700)
	enc, err := nip49.Encrypt(readerSK, testPass, cheap, nip49.NotKnownToHaveBeenHandledInsecurely)
	if err != nil {
		t.Fatal(err)
	}
	rpk, _ := nostr.GetPublicKey(readerSK)
	spk, _ := nostr.GetPublicKey(senderSK)
	os.WriteFile(p.dir+"/"+keyFile, []byte(enc+"\n"), 0o600)
	os.WriteFile(p.dir+"/"+pubFile, []byte(rpk+"\n"), 0o600)
	e := &env{dir: p.dir}
	a, err := parseAddress(si.address())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeHost(e, readerSK, rpk, a); err != nil {
		t.Fatal(err)
	}
	if err := writePin(e, readerSK, rpk, pin{name: "sender", delivery: spk, address: "age1madeup", at: recordedAt, words: "one two three four five six seven eight"}); err != nil {
		t.Fatal(err)
	}
	return p
}
