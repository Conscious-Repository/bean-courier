package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSendWrite(t *testing.T) {
	relay, s, other := newStandIn(t), publicStore(t), publicStore(t)
	alice, bob := storePeer(t, relay, s, other), storePeer(t, relay, s)
	storePin(t, alice, bob, "bob")
	storePin(t, bob, alice, "alice")
	file, hash := pkgFile(t, 5000)
	id, origin, code := madeUpShare(), s.s.URL, "abcdefg234567hijklmnopqrst"
	var got []string
	var mu sync.Mutex
	for _, m := range []string{"PUT", "GET", "DELETE"} {
		prev := s.hook[m]
		s.hook[m] = func(w http.ResponseWriter, r *http.Request) bool {
			mu.Lock()
			got = append(got, r.Method+":"+strings.Join(r.Header.Values("Bean-Write"), ","))
			mu.Unlock()
			if r.Method != "PUT" && strings.Contains(fmt.Sprint(r.Header), code) {
				t.Errorf("%s leaked credential", r.Method)
			}
			return prev(w, r)
		}
	}
	call := func(p *person, ans []string, args ...string) (int, []bool) {
		buf, hid := new(bytes.Buffer), []bool(nil)
		e := &env{out: buf, now: time.Now, roots: p.roots, factor: cheap, ask: func(pr string, h bool) (string, error) {
			buf.WriteString(pr)
			hid = append(hid, h)
			if len(ans) == 0 {
				return "", io.EOF
			}
			defer func() { ans = ans[1:] }()
			return ans[0], nil
		}}
		rc := run(e, append([]string{"-dir", p.dir}, args...))
		if bytes.Contains(buf.Bytes(), []byte(code)) {
			t.Fatalf("%v leaked code", args)
		}
		return rc, hid
	}
	if rc, h := call(alice, nil, "send", "-write", "bob", file, id); rc == 0 || len(h) != 0 {
		t.Fatalf("-write without -store: rc=%d prompts=%d", rc, len(h))
	}
	for _, ans := range [][]string{
		{testPass, other.s.URL + " " + code}, {testPass, origin + "  " + code}, {testPass, origin + " " + code + " "}, {testPass, origin + " " + code[:25]},
		{testPass, origin + " " + strings.ToUpper(code)}, {testPass, origin + " " + code[:25] + "8"}, {testPass, code}, {testPass, ""}, {testPass},
	} {
		if rc, h := call(alice, ans, "send", "-write", "-store", origin, "bob", file, id); rc == 0 || !slices.Equal(h, []bool{true, true}) {
			t.Fatalf("bad answer: rc=%d hidden=%v", rc, h)
		}
	}
	if s.logged("") != 0 || other.logged("") != 0 || relay.logged("") != 0 || uploadsOf(alice) != "" {
		t.Fatal("refused -write touched network or uploads")
	}
	if rc, h := call(alice, []string{testPass, origin + " " + code}, "send", "-write", "-store", origin, "bob", file, id); rc != 0 || !slices.Equal(h, []bool{true, true}) {
		t.Fatalf("good -write send: rc=%d hidden=%v", rc, h)
	}
	r1, _ := call(bob, []string{testPass}, "receive", "-store", origin, "-out", t.TempDir())
	r2, _ := call(alice, []string{testPass}, "take-back", "-store", origin, hash)
	if r1 != 0 || r2 != 0 {
		t.Fatalf("receive=%d take-back=%d", r1, r2)
	}
	if rc, h := call(alice, []string{testPass}, "send", "-store", origin, "bob", file, madeUpShare()); rc != 0 || !slices.Equal(h, []bool{true}) {
		t.Fatalf("opt-in send: rc=%d hidden=%v", rc, h)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"PUT:" + code, "GET:", "GET:", "DELETE:", "GET:", "PUT:", "GET:"}; !slices.Equal(got, want) {
		t.Fatal("wrong request sequence or write header")
	}
	_ = filepath.Walk(alice.dir, func(p string, fi os.FileInfo, err error) error {
		if b, e := os.ReadFile(p); err == nil && !fi.IsDir() && e == nil && bytes.Contains(b, []byte(code)) {
			t.Fatalf("%s stored code", p)
		}
		return nil
	})
}

func TestWriteRetry(t *testing.T) {
	relay, s := newStandIn(t), publicStore(t)
	p := storePeer(t, relay, s)
	storePin(t, p, storePeer(t, relay), "contact")
	file, hash := pkgFile(t, 5000)
	old, next := madeUpSecretOf(t), madeUpSecretOf(t)
	args := []string{"send", "-write", "-store", s.s.URL, "contact", file, madeUpShare()}
	p.secrets = []string{old, next}
	s.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Bean-Write") == next {
			return false
		}
		w.Header().Set("X-Reason", old)
		w.WriteHeader(403)
		return true
	}
	s.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool {
		if s.logged("DELETE") == 1 {
			w.Header().Set("X-Reason", old)
			w.WriteHeader(403)
			return true
		}
		return false
	}
	p.refused("403", []string{testPass, s.s.URL + " " + old}, args...)
	if relay.logged("") != 0 || s.logged("PUT") != 1 {
		t.Fatal("retried or sent notice after refusal")
	}
	p.must([]string{testPass, s.s.URL + " " + next}, args...)
	before := uploadsOf(p)
	if strings.Count(before, "\n") != 2 {
		t.Fatal("lost a key on retry")
	}
	p.refused("Deletion unconfirmed", []string{testPass}, "take-back", "-store", s.s.URL, hash)
	if uploadsOf(p) != before || s.logged("DELETE") != 2 || !strings.Contains(p.out.String(), "answered 404") {
		t.Fatal("claimed deletion on a partial acknowledgment")
	}
}

func TestWritePlain(t *testing.T) {
	p := newPerson(t)
	s, relay := publicStore(t), newStandIn(t)
	p.roots = rootsOf(s, relay)
	p.must([]string{"plain"}, "init", "-plain")
	p.must([]string{relay.address()}, "host")
	peer := storePeer(t, relay)
	f, _ := contactOf(t, peer, vectorAddr)
	p.must([]string{"one two three four five six seven eight"}, "contact", "add", "-write", f)
	file, _ := pkgFile(t, 5000)
	p.noTerm = true
	p.refused("terminal", nil, "send", "-write", "-store", s.s.URL, "-write", file, madeUpShare())
	if s.logged("")+relay.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("write without a terminal")
	}
	p.must(nil, "send", "-write", file, madeUpShare())
	if relay.logged("PUT") != 1 {
		t.Fatal("broke a contact named -write")
	}
	p.must(nil, "list")
	p.must(nil, "help")
	if !strings.Contains(p.out.String(), "Only the person may run send -write") || !strings.Contains(p.out.String(), "Never run send -write") {
		t.Fatal("missing assistant instructions")
	}
}
