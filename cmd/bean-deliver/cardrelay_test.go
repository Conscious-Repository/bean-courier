package main

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// standCards is a made-up card relay (3.11). It stores events, keeps the
// latest of each key as NIP-01 says, and caps an answer at its limit.
// For some tests it does wrong on purpose: it keeps every event, sends
// past until, or sends events against the filter.
type standCards struct {
	t         *testing.T
	s         *httptest.Server
	mu        sync.Mutex
	events    []json.RawMessage
	keepAll   bool              // keep each event of a key, and not the latest alone
	passUntil bool              // send events dated past until
	extra     []json.RawMessage // sent with each answer, against the filter
	challenge bool              // an AUTH challenge at the connection
	closeReq  string            // a CLOSED with these words for each REQ
	notice    string            // a NOTICE with these words before each answer
	refuse    string            // an OK false with these words for each EVENT
	okWhy     string            // the words of an OK true
	raw       []string          // messages sent as they are, before each answer
	drop      bool              // take an EVENT, and close with no OK
	silent    bool              // answer nothing at all
	upgrade   int               // refuse the upgrade with this code
	body      string            // and this body
	big       bool              // send one message past 1 MiB before the answer
	reqs      [][]byte          // each REQ as the client sent it
	auths     int               // each AUTH that the client sent
	conns     int
}

func newStandCards(t *testing.T) *standCards {
	sc := &standCards{t: t}
	sc.s = httptest.NewTLSServer(http.HandlerFunc(sc.serve))
	t.Cleanup(sc.s.Close)
	return sc
}

// line is the stand-in's line of card-relays.
func (sc *standCards) line() string { return "wss://" + strings.TrimPrefix(sc.s.URL, "https://") }

// certsOf is one set of roots for several card relays.
func certsOf(scs ...*standCards) *x509.CertPool {
	p := x509.NewCertPool()
	for _, sc := range scs {
		p.AddCert(sc.s.Certificate())
	}
	return p
}

// hold stores events as if a client had sent them, by the rule of NIP-01
// unless keepAll.
func (sc *standCards) hold(raws ...json.RawMessage) {
	for _, r := range raws {
		sc.store(r)
	}
}

// store keeps one event, and gives the words of a refusal, as nos.lol
// gave them in the trial of 7.4.
func (sc *standCards) store(raw json.RawMessage) string {
	var ev nostr.Event
	if json.Unmarshal(raw, &ev) != nil {
		return "invalid: not an event"
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if !sc.keepAll && ev.Kind == cardKind {
		for i, r := range sc.events {
			var old nostr.Event
			json.Unmarshal(r, &old)
			if old.PubKey != ev.PubKey || old.Kind != ev.Kind {
				continue
			}
			if old.CreatedAt > ev.CreatedAt || old.CreatedAt == ev.CreatedAt && old.ID <= ev.ID {
				return "replaced: have newer event"
			}
			sc.events = append(sc.events[:i], sc.events[i+1:]...)
			break
		}
	}
	sc.events = append(sc.events, raw)
	return ""
}

func (sc *standCards) held() []json.RawMessage {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return append([]json.RawMessage{}, sc.events...)
}

func (sc *standCards) serve(w http.ResponseWriter, r *http.Request) {
	if sc.upgrade != 0 {
		w.WriteHeader(sc.upgrade)
		w.Write([]byte(sc.body))
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx := r.Context()
	sc.mu.Lock()
	sc.conns++
	sc.mu.Unlock()
	put := func(v ...any) {
		b, _ := json.Marshal(v)
		ws.Write(ctx, websocket.MessageText, b)
	}
	if sc.challenge {
		put("AUTH", "a made-up challenge")
	}
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if sc.silent {
			continue
		}
		var m []json.RawMessage
		var label, sub string
		if json.Unmarshal(b, &m) != nil || len(m) < 2 || json.Unmarshal(m[0], &label) != nil {
			continue
		}
		switch label {
		case "AUTH":
			sc.mu.Lock()
			sc.auths++
			sc.mu.Unlock()
		case "EVENT":
			var ev nostr.Event
			json.Unmarshal(m[1], &ev)
			if sc.drop {
				sc.store(m[1])
				return
			}
			if sc.refuse != "" {
				put("OK", ev.ID, false, sc.refuse)
				continue
			}
			why := sc.store(m[1])
			if why == "" {
				put("OK", ev.ID, true, sc.okWhy)
				continue
			}
			put("OK", ev.ID, false, why)
		case "REQ":
			json.Unmarshal(m[1], &sub)
			sc.mu.Lock()
			sc.reqs = append(sc.reqs, b)
			sc.mu.Unlock()
			if sc.notice != "" {
				put("NOTICE", sc.notice)
			}
			if sc.big {
				put("NOTICE", strings.Repeat("x", maxPublic))
			}
			for _, m := range sc.raw {
				ws.Write(ctx, websocket.MessageText, []byte(m))
			}
			if sc.closeReq != "" {
				put("CLOSED", sub, sc.closeReq)
				continue
			}
			var f struct {
				Kinds []int `json:"kinds"`
				Until int64 `json:"until"`
				Limit int   `json:"limit"`
			}
			if len(m) > 2 {
				json.Unmarshal(m[2], &f)
			}
			for _, e := range sc.answer(f.Until, f.Limit) {
				put("EVENT", sub, e)
			}
			for _, e := range sc.extra {
				put("EVENT", sub, e)
			}
			put("EOSE", sub)
		}
	}
}

// answer gives the events of the card's kind up to until, newest first,
// at most limit.
func (sc *standCards) answer(until int64, limit int) []json.RawMessage {
	type one struct {
		at  int64
		raw json.RawMessage
	}
	var got []one
	for _, r := range sc.held() {
		var ev nostr.Event
		json.Unmarshal(r, &ev)
		if ev.Kind != cardKind || (!sc.passUntil && int64(ev.CreatedAt) > until) {
			continue
		}
		got = append(got, one{int64(ev.CreatedAt), r})
	}
	sort.SliceStable(got, func(i, j int) bool { return got[i].at > got[j].at })
	var out []json.RawMessage
	for i, g := range got {
		if limit > 0 && i >= limit {
			break
		}
		out = append(out, g.raw)
	}
	return out
}

// madeAddr is a made-up age recipient, from random bytes that are thrown
// away.
func madeAddr(t *testing.T) string {
	raw := make([]byte, 32)
	rand.Read(raw)
	five, _ := bech32.ConvertBits(raw, 8, 5, true)
	a, err := bech32.Encode("age", five)
	if err != nil || !recipient(a) {
		t.Fatal("no address was made")
	}
	return a
}

// carder is a made-up person with a key, a file of card relays, and the
// roots of those relays.
func carder(t *testing.T, scs ...*standCards) *person {
	p := newPerson(t)
	p.roots = certsOf(scs...)
	p.secrets = []string{testPass}
	p.must([]string{testPass, testPass}, "init")
	var ls []string
	for _, sc := range scs {
		ls = append(ls, sc.line())
	}
	p.writeRelays(strings.Join(ls, "\n") + "\n")
	return p
}

func (p *person) writeRelays(s string) {
	if err := os.WriteFile(filepath.Join(p.dir, relaysFile), []byte(s), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// pub is the person's delivery key.
func (p *person) pub() string {
	b, err := os.ReadFile(filepath.Join(p.dir, pubFile))
	if err != nil {
		p.t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// contactOf writes the contact file of a person with me, and gives its
// path and bytes.
func contactOf(t *testing.T, p *person, address string) (string, []byte) {
	f := filepath.Join(t.TempDir(), "me.contact")
	p.must(nil, "me", "-address", address, "-out", f)
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return f, b
}

// pinOf pins a peer from a contact file, with the peer's words.
func (p *person) pinOf(name, file, words string) {
	p.secrets = append(p.secrets, words)
	p.must([]string{words, testPass}, "contact", "add", name, file)
}

// since is the output of a person after a mark.
func since(p *person, mark int) string { return p.out.String()[mark:] }

// lineOf is the first line of the output that starts with prefix.
func lineOf(out, prefix string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

// at sets the clock of a person.
func (p *person) at(t time.Time) { p.clock = func() time.Time { return t } }

const (
	aliceWords = "able baker charlie delta echo foxtrot golf hotel"
	bobWords   = "india juliet kilo lima mike november oscar papa"
)
