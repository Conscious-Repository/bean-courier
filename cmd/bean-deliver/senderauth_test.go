package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func routedSender(t *testing.T, box, store *standIn) (*person, *person, *standCards, []string, string) {
	t.Helper()
	cards := newStandCards(t)
	p, reader := carder(t, cards), carder(t, cards)
	reader.must([]string{"publish", testPass}, "card", "publish", "-address", vectorAddr, "-inbox", inboxURL(box))
	storePin(t, p, reader, "peer")
	file, hash := pkgFile(t, 5000)
	return p, reader, cards, []string{"-inbox", inboxURL(box), "-store", store.s.URL, "peer", file, madeUpShare()}, hash
}

func TestDisposableSend(t *testing.T) {
	box, store := publicInbox(t), publicStore(t)
	p, reader, cards, args, hash := routedSender(t, box, store)
	sk, pk := openWith(t, reader)
	// Advance the sender's clock only after the upload has been read back.
	start := time.Now().Truncate(time.Second)
	p.clock = func() time.Time { return start.Add(time.Duration(store.logged("GET")) * time.Minute) }
	auths := make(chan nostr.Event, 3)
	box.authReply = func(ev nostr.Event) [][]any { auths <- ev; return [][]any{{"OK", ev.ID, true, ""}} }
	keys := map[string]bool{p.pub(): true, pk: true}
	for i := 0; i < 2; i++ {
		challenge := []string{"first challenge & α", "next challenge > β"}[i]
		box.mu.Lock()
		box.challenge = []any{"AUTH", challenge}
		box.mu.Unlock()
		p.secrets = append(p.secrets, challenge)
		flags, pass := []string{"send", "-disposable-auth"}, []string{testPass}
		if i == 1 {
			flags = []string{"send", "-write", "-disposable-auth"}
			pass = append(pass, store.s.URL+" "+madeUpSecretOf(t))
		}
		mark := p.len()
		p.must(pass, append(flags, args...)...)
		if len(auths) != 1 || !strings.Contains(since(p, mark), "Disposable sender AUTH") {
			t.Fatal("expected one explicit AUTH and disclosure")
		}
		a := <-auths
		if len(a.Tags) != 2 || len(a.Tags[0]) != 2 || len(a.Tags[1]) != 2 || a.Content != "" || int64(a.CreatedAt) != p.clock().Unix() {
			t.Fatal("AUTH must contain only the two exact tags and use the clock after read-back")
		}
		box.mu.Lock()
		raw := box.wraps[i]
		box.mu.Unlock()
		var w nostr.Event
		o, err := openWrap(raw, sk, pk, time.Now().Unix())
		if err != nil || o.sender != p.pub() || o.n.sha256 != hash || o.n.store != store.s.URL || json.Unmarshal(raw, &w) != nil {
			t.Fatal("the sealed notice must still carry the pinned sender and chosen store")
		}
		store.mu.Lock()
		upload := store.keys[hash][i]
		store.mu.Unlock()
		for _, k := range []string{upload, w.PubKey, a.PubKey} {
			if k == "" || keys[k] {
				t.Fatal("AUTH, upload and wrap each need an independent fresh key")
			}
			keys[k] = true
		}
		if strings.Contains(p.out.String(), a.PubKey) {
			t.Fatal("printed the disposable identity")
		}
		if err := filepath.Walk(p.dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte(a.PubKey)) {
				t.Error("stored the disposable identity")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The next send uses the same relay but no AUTH.
	p.must([]string{testPass}, append([]string{"send"}, args...)...)
	cards.mu.Lock()
	defer cards.mu.Unlock()
	if cards.auths != 0 || len(auths) != 0 || box.logged("AUTH ") != 2 || box.logged("UPGRADE") != 3 {
		t.Fatal("sender AUTH persisted or reached card discovery")
	}
}

func TestDisposableRefusal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer []any
	}{
		{"refused", []any{"OK", "id", false, madeUpSecret}},
		{"wrong frame", []any{"NOTICE", "id", true, ""}},
		{"short positive", []any{"OK", "id", true}},
		{"wrong flag", []any{"OK", "id", "true", ""}},
		{"binary", []any{"OK", "id", true, ""}},
		{"invalid UTF-8", []any{"OK", "id", true, json.RawMessage{'"', 0xff, '"'}}},
		{"unpaired surrogate", []any{"OK", "id", true, json.RawMessage(`"\ud800"`)}},
		{"wrong reason", []any{"OK", "id", true, 1}},
		{"wrong id", []any{"OK", goodHash, true, ""}},
		{"short", []any{"OK", "id", false}},
		{"long", []any{"OK", "id", true, "", ""}},
		{"null flag", []any{"OK", "id", nil, ""}},
		{"null reason", []any{"OK", "id", true, nil}},
		{"new challenge", []any{"AUTH", "different"}},
		{"disconnect", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			p, _, _, args, hash := routedSender(t, box, s)
			box.binaryAck = tc.name == "binary"
			box.authReply = func(a nostr.Event) [][]any {
				if tc.answer == nil {
					return nil
				}
				reply := append([]any{}, tc.answer...)
				if reply[1] == "id" {
					reply[1] = a.ID
				}
				// No later positive answer can repair this failed handshake.
				return [][]any{reply, {"OK", a.ID, true, ""}}
			}
			p.refused("No notice was sent", []string{testPass}, append([]string{"send", "-disposable-auth"}, args...)...)
			box.mu.Lock()
			n := len(box.wraps)
			box.mu.Unlock()
			if n != 0 || box.logged("AUTH ") != 1 || box.logged("UPGRADE") != 1 || s.logged("PUT") != 1 || s.logged("GET") != 1 || s.logged("DELETE") != 0 ||
				uploadsOf(p) == "" || !strings.Contains(p.out.String(), "take-back -store "+s.s.URL+" "+hash) {
				t.Fatal("failed AUTH published, retried or lost recovery")
			}
		})
	}
}

func TestDisposableChallenge(t *testing.T) {
	for _, tc := range []struct {
		name      string
		challenge []any
	}{
		{"wrong type", []any{"NOTICE", "hello"}},
		{"outbound too large", []any{"AUTH", strings.Repeat("a", maxEvent-64)}},
		{"ambiguous", []any{"AUTH", "\uFFFD"}},
		{"empty", []any{"AUTH", ""}}, {"extra", []any{"AUTH", "hello", "extra"}}, {"null", []any{"AUTH", nil}}, {"missing", []any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			p, _, _, args, _ := routedSender(t, box, s)
			box.challenge = tc.challenge
			p.wait = &timeouts{dial: time.Second, relay: 500 * time.Millisecond, idle: time.Second, blob: 5 * time.Second}
			p.refused("No notice was sent", []string{testPass}, append([]string{"send", "-disposable-auth"}, args...)...)
			box.mu.Lock()
			defer box.mu.Unlock()
			if len(box.wraps) != 0 || len(box.log) != 1 || uploadsOf(p) == "" {
				t.Fatal("bad challenge led to AUTH, publication or lost key")
			}
		})
	}
}

func TestDisposableOutput(t *testing.T) {
	box, s := publicInbox(t), publicStore(t)
	p, _, sc, args, _ := routedSender(t, box, s)
	w := &failLine{match: "Disposable sender AUTH"}
	asked := false
	e := &env{out: w, now: time.Now, roots: p.roots, ask: func(string, bool) (string, error) { asked = true; return testPass, nil }}
	code := run(e, append([]string{"-dir", p.dir, "send", "-disposable-auth"}, args...))
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if code != 1 || !w.failed || asked || len(sc.reqs) > 0 || box.logged("")+s.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("failed disclosure must stop before prompting or contacting any service")
	}
}

func TestDisposablePrivate(t *testing.T) {
	h := newStandIn(t)
	l := linkTo(h.s, h.roots())
	if err := l.publish(context.Background(), nostr.Event{}, true, time.Now); err == nil || h.logged("") != 0 {
		t.Fatal("a private link must reject sender AUTH before dialing")
	}
}

func TestDisposableEvent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		auth  bool
		reply []any
		want  string
	}{
		{"incomplete", true, []any{true, nil}, "Delivery remains unknown"},
		{"no automatic opt in", false, []any{false, "auth-required: " + madeUpSecret}, "inbox answered OK false"},
		{"no second AUTH", true, []any{false, "auth-required: " + madeUpSecret}, "inbox answered OK false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			p, _, _, args, hash := routedSender(t, box, s)
			box.ok = tc.reply
			cmd, auths := []string{"send"}, 0
			if tc.auth {
				cmd, auths = append(cmd, "-disposable-auth"), 1
			}
			p.refused(tc.want, []string{testPass}, append(cmd, args...)...)
			if box.logged("UPGRADE") != 1 || box.logged("AUTH ") != auths || s.logged("PUT") != 1 || s.logged("DELETE") != 0 || uploadsOf(p) == "" ||
				!strings.Contains(p.out.String(), "take-back -store "+s.s.URL+" "+hash) || strings.Contains(p.out.String(), "No notice was sent") {
				t.Fatal("uncertain publication lost recovery or retried")
			}
			box.mu.Lock()
			defer box.mu.Unlock()
			if len(box.wraps) != 1 {
				t.Fatal("expected exactly one notice")
			}
		})
	}
}

func TestDisposableOptions(t *testing.T) {
	private, box, s := newStandIn(t), publicInbox(t), publicStore(t)
	p := sender(t, private)
	file, _ := pkgFile(t, 5000)
	origin := inboxURL(box)
	p.ends(2, "", nil, "receive", "-disposable-auth")
	p.ends(2, "", nil, "receive", "-disposable-auth", "-inbox", origin, "-store", s.s.URL, "-out", t.TempDir())
	for _, cmd := range [][]string{{"send", "peer", file, madeUpShare()}, {"receive", "-out", t.TempDir()}} {
		for _, bad := range [][]string{
			{"-disposable-auth"}, {"-write", "-disposable-auth"},
			{"-disposable-auth", "-store", s.s.URL}, {"-write", "-disposable-auth", "-store", s.s.URL},
			{"-disposable-auth", "-inbox", origin}, {"-store", s.s.URL, "-disposable-auth"},
			{"-disposable-auth", "-write", "-inbox", origin, "-store", s.s.URL},
			{"-inbox", origin, "-disposable-auth", "-store", s.s.URL},
			{"-inbox", origin, "-store", s.s.URL, "-disposable-auth"},
			{"-disposable-auth", "-disposable-auth", "-inbox", origin, "-store", s.s.URL},
			{"-disposable-auth", "-store", s.s.URL, "-inbox", origin},
		} {
			args := append([]string{cmd[0]}, bad...)
			p.ends(2, "", nil, append(args, cmd[1:]...)...)
		}
	}
	pass := []string{testPass}
	p.refused("no file of card relays", pass, "send", "-disposable-auth", "-inbox", origin, "-store", s.s.URL, "peer", file, madeUpShare())
	p.refused("no file of card relays", pass, "send", "-write", "-disposable-auth", "-inbox", origin, "-store", s.s.URL, "peer", file, madeUpShare())
	if private.logged("")+box.logged("")+s.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("invalid choice reached a service")
	}
	storePin(t, p, storePeer(t, private), "-disposable-auth")
	p.must(pass, "send", "-disposable-auth", file, madeUpShare())
	p.must(pass, "send", "-store", s.s.URL, "-disposable-auth", file, madeUpShare())
}
