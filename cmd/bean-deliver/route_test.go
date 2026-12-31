package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func inboxURL(r *standIn) string {
	return "wss://" + strings.TrimPrefix(r.s.URL, "https://")
}

func publicInbox(t *testing.T) *standIn {
	r := newStandIn(t)
	r.secret = ""
	r.hook["UPGRADE"] = func(w http.ResponseWriter, req *http.Request) bool {
		if req.RequestURI != "/" || req.Header.Get("Authorization") != "" {
			t.Error("expected a root websocket without credentials")
		}
		return false
	}
	return r
}

// nak signed this card with the public example secret in card_test.go.
const vectorRoute = `{"kind":19944,"id":"8e37cc5897ba1b95d26287fe74d483068a60b41d91fdbecc4f8be5fe4919008c","pubkey":"a540ada131c7777d2162ed545e2f744ea4efee19e357e60eb3f69afd4d182185","created_at":1796400300,"tags":[],"content":"{\"v\":1,\"address\":\"age15mhk44k6jxyf575ccsqlw37wyu6xu70g9y45v95t0akf6tsfn38qnnvpje\",\"inbox\":\"wss://inbox.example\"}","sig":"bc710c29a35004defd43626a444150d04c580c362713a6a7d38dad447b549cebd4d4ec99939c28ff42b5bdf8c424320b8d2c5b94f91bbd353b6ee1782e003335"}`

func TestRouteForm(t *testing.T) {
	const inbox = "wss://inbox.example"
	h := keepCards([]json.RawMessage{json.RawMessage(vectorCard), json.RawMessage(vectorRoute)}, 1796400300)
	ev := h.latest[vectorKey]
	if w, a, r := readCard(ev); w != isCard || a != vectorAddr || r != inbox || h.left != 0 {
		t.Fatal("the independent card did not verify")
	}
	signed, err := signCard(vectorSecret(), 1796400300, routeContent(vectorAddr, inbox))
	if err != nil || signed.ID != ev.ID {
		t.Fatal("different event ID")
	}
	for _, s := range []string{"", "box", "ws://box", "https://box", "wss://BOX", "wss://box/", "wss://box/" + madeUpSecret, "wss://name@box", "wss://box?arg", "wss://box#tag", "wss://box:443", "wss://box:0", "wss://box:65536", "wss://nsec1fake", "wss://" + strings.Repeat("a.", 127) + "b"} {
		if _, ok := parseInbox(s); ok {
			t.Errorf("accepted inbox %q", s)
		}
		ev.Content = routeContent(vectorAddr, s)
		if w, _, r := readCard(ev); w != isOther || r != "" {
			t.Error("accepted bad inbox on card")
		}
	}
	for _, s := range []string{
		`{"v":1}`, `{"v":1,"address":"` + vectorAddr + `"}`,
		`{"v":1,"inbox":"wss://box","address":"` + vectorAddr + `"}`,
		routeContent(vectorAddr, `wss://box","inbox":"wss://other`),
		strings.TrimPrefix(signed.Content, routeHead), routeContent("invalid", inbox), signed.Content + " ", " " + signed.Content,
		strings.Replace(signed.Content, `":1,`, `":2,`, 1),
		strings.Replace(signed.Content, `":1,`, `":0,`, 1),
		strings.Replace(signed.Content, "inbox", "other", 1),
	} {
		ev.Content = s
		if w, _, r := readCard(ev); w != isOther || r != "" {
			t.Errorf("accepted %q", s)
		}
	}
	hybrid := hybridAddress(t)
	ev.Content = routeContent(hybrid, "wss://relay.example:65535")
	if w, a, r := readCard(ev); w != isCard || a != hybrid || r != "wss://relay.example:65535" {
		t.Fatal("hybrid route rejected")
	}
	ev.Tags = nostr.Tags{{"d", "extra"}}
	if w, _, _ := readCard(ev); w != isOther {
		t.Error("accepted a tag")
	}
}

func TestRoutePublish(t *testing.T) {
	sc := newStandCards(t)
	alice := carder(t, sc)
	r := publicInbox(t)
	inbox := inboxURL(r)
	publish := []string{"card", "publish", "-address", vectorAddr, "-inbox", inbox}
	for _, args := range [][]string{
		{"card", "publish", "-empty", "-inbox", inbox},
		append(publish, "-inbox", inbox),
		append(publish[:5:5], ""),
		append(publish[:5:5], inbox+"/"+madeUpSecret),
	} {
		alice.ends(2, "", nil, args...)
	}
	alice.refused("nothing was signed", []string{"no"}, publish...)
	if len(sc.held()) != 0 {
		t.Fatal("published without confirmation")
	}
	mark := alice.len()
	alice.must([]string{"publish", testPass}, publish...)
	before := alice.out.String()[mark:alice.atAsk[len(alice.atAsk)-2]]
	for _, want := range []string{inbox, "Anyone can link", "Older clients"} {
		if !strings.Contains(before, want) {
			t.Errorf("missing before confirmation: %s", want)
		}
	}
	h := keepCards(sc.held(), time.Now().Unix())
	ev := h.latest[alice.pub()]
	if ev.Content != routeContent(vectorAddr, inbox) {
		t.Fatal("wrong signed content")
	}
	bob := carder(t, sc)
	path := filepath.Join(t.TempDir(), "contact")
	bob.must([]string{alice.pub()[:16]}, "card", "find", "-out", path)
	b, err := os.ReadFile(path)
	want := contactFile{delivery: alice.pub(), address: vectorAddr}
	if err != nil || !bytes.Equal(b, append(want.bytes(), '\n')) {
		t.Error("route changed contact bytes")
	}
	bob.pinOf("alice", path, "one two three four five six seven eight")
	for _, p := range []*person{alice, bob} {
		mark := p.len()
		p.must(nil, "card", "find")
		for _, want := range []string{inbox, ev.ID, ev.PubKey, "Choose the inbox independently"} {
			if !strings.Contains(since(p, mark), want) {
				t.Errorf("missing %q", want)
			}
		}
	}
	if r.logged("") != 0 {
		t.Fatal("discovery contacted a route")
	}
}

func TestRouteSend(t *testing.T) {
	sk, pk := testKey()
	other, _ := testKey()
	peer := filepath.Join(t.TempDir(), "peer.contact")
	contact := contactFile{delivery: pk, address: vectorAddr}
	if err := os.WriteFile(peer, append(contact.bytes(), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	box, alt, store, private := publicInbox(t), publicInbox(t), publicStore(t), newStandIn(t)
	inbox := inboxURL(box)
	file, _ := pkgFile(t, 5000)
	content := routeContent(vectorAddr, inbox)
	raw := signed(t, sk, today.Unix(), cardKind, nil, content)
	ev, err := readEvent(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	id := ev.ID
	ev.Sig = strings.Repeat("1", 128)
	broken, _ := json.Marshal(ev)
	next := func(c string) json.RawMessage { return signed(t, sk, today.Unix()+1, cardKind, nil, c) }
	pass := []string{testPass}
	args := []string{"send", "-inbox", inbox, "-store", store.s.URL, "peer", file, madeUpShare()}
	for _, tc := range []struct {
		name, why string
		events    []json.RawMessage
	}{
		{"missing", "no card", nil},
		{"other key", "no card", []json.RawMessage{signed(t, other, today.Unix(), cardKind, nil, content)}},
		{"bad signature", "no card", []json.RawMessage{broken}},
		{"withdrawn", "no usable inbox", []json.RawMessage{raw, next(emptyCard)}},
		{"v0", "no usable inbox", []json.RawMessage{raw, next(cardContent(vectorAddr))}},
		{"unknown", "no usable inbox", []json.RawMessage{raw, next(`{"v":2}`)}},
		{"address", "different addresses", []json.RawMessage{raw, next(routeContent(madeAddr(t), inbox))}},
		{"inbox", "different inboxes", []json.RawMessage{raw, next(routeContent(vectorAddr, inboxURL(alt)))}},
		{"ahead", "too far ahead", []json.RawMessage{raw, signed(t, sk, today.Unix()+skew+1, cardKind, nil, emptyCard)}},
		{"failed", "failed or reached", []json.RawMessage{raw}},
		{"full", "failed or reached", []json.RawMessage{raw}},
		{"clock", "clock cannot date", []json.RawMessage{raw}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := newStandCards(t), newStandCards(t)
			a.keepAll, a.passUntil = true, true
			a.hold(tc.events...)
			if tc.name == "failed" {
				b.closeReq = "error: down"
			}
			if tc.name == "full" {
				for i := 0; i < maxWraps; i++ {
					b.extra = append(b.extra, json.RawMessage("null"))
				}
			}
			p := carder(t, a, b)
			p.at(today)
			p.must([]string{private.address(), testPass}, "host")
			p.pinOf("peer", peer, "one two three four five six seven eight")
			path := filepath.Join(p.dir, contactsDir, "peer")
			before, _ := os.ReadFile(path)
			if tc.name == "clock" {
				p.at(time.Unix(-1, 0))
			}
			p.refused(tc.why, pass, args...)
			after, _ := os.ReadFile(path)
			if len(before) == 0 || !bytes.Equal(before, after) || uploadsOf(p) != "" ||
				box.logged("")+alt.logged("")+store.logged("")+private.logged("") != 0 {
				t.Fatal("refused route moved a pin, recorded an upload or contacted a delivery service")
			}
		})
	}
	old, current := newStandCards(t), newStandCards(t)
	old.hold(signed(t, sk, today.Unix()-1, cardKind, nil, emptyCard))
	current.hold(raw)
	p := carder(t, old, current)
	p.pinOf("peer", peer, "one two three four five six seven eight")
	p.at(today.Add(time.Minute))
	mark := p.len()
	p.must(pass, args...)
	for _, want := range []string{id, pk, "relay 2 (" + current.line() + ")", utc(today), utc(today.Add(time.Minute)), "Receipt remains unknown"} {
		if !strings.Contains(since(p, mark), want) {
			t.Errorf("missing %s", want)
		}
	}
	if store.logged("PUT") != 1 || box.logged("UPGRADE") != 1 || box.logged("AUTH") != 0 || !strings.Contains(uploadsOf(p), "store="+store.s.URL) {
		t.Fatal("expected an upload, a journal entry and one write without AUTH")
	}
	for _, sc := range []*standCards{old, current} {
		sc.mu.Lock()
		if len(sc.reqs) != 1 || sc.auths != 0 || bytes.Contains(sc.reqs[0], []byte(pk)) {
			t.Error("expected one card query without a key")
		}
		sc.mu.Unlock()
	}
	partial := newStandCards(t)
	partial.raw = []string{`["EVENT","cards",` + string(raw) + `]`}
	partial.closeReq = "error: partial"
	p = carder(t, partial, current)
	p.pinOf("peer", peer, "one two three four five six seven eight")
	p.at(today)
	p.refused("did not answer whole", nil, "card", "find")
	if !strings.Contains(p.out.String(), "relay 2 ("+current.line()+")") {
		t.Fatal("credited a partial answer")
	}
}

func TestRouteReceive(t *testing.T) {
	private, box, s, other := newStandIn(t), publicInbox(t), publicStore(t), publicStore(t)
	a, b := storePeer(t, private), storePeer(t, private, box, s, other)
	storePin(t, b, a, "peer")
	sk, pk := openWith(t, a)
	to := b.pub()
	body := sealedLike(5000)
	hash := hashOf(body)
	s.blobs[hash] = body
	hold := func(sk, pk, id, origin string) {
		t.Helper()
		n := notice{sha256: hash, size: 5000, share: id, store: origin}
		w, err := buildWrap(sk, pk, to, n, expiration(today), today)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		box.mu.Lock()
		box.wraps = append(box.wraps, raw)
		box.mu.Unlock()
	}
	id := madeUpShare()
	hold(sk, pk, id, s.s.URL)
	out := t.TempDir()
	pass := []string{testPass}
	b.at(today)
	args := []string{"receive", "-inbox", inboxURL(box), "-store", s.s.URL, "-out", out}
	preview := []string{"receive", "-inbox", inboxURL(box), "-out", out}
	mark := b.len()
	b.refused("pinned as peer names "+s.s.URL, pass, preview...)
	if !strings.Contains(since(b, mark), "AUTH links") || s.logged("")+private.logged("")+box.logged("GET") != 0 {
		t.Fatal("preview fetched a file or omitted AUTH disclosure")
	}
	for _, name := range []string{seenWraps, seenShares} {
		if b, err := os.ReadFile(filepath.Join(b.dir, name)); len(b) > 0 || (err != nil && !os.IsNotExist(err)) {
			t.Fatal("premature receipt")
		}
	}
	b.must(pass, args...)
	if !bytes.Equal(sealedFile(t, filepath.Join(out, hash+".bean")), body) || box.logged("AUTH "+to) != 2 || s.logged("GET") != 1 {
		t.Fatal("expected only reader AUTH and the selected store")
	}
	seen := func() string {
		data, err := os.ReadFile(filepath.Join(b.dir, seenWraps))
		if err != nil {
			t.Fatal(err)
		}
		shares, err := os.ReadFile(filepath.Join(b.dir, seenShares))
		if err != nil {
			t.Fatal(err)
		}
		return string(data) + string(shares)
	}
	before := seen()
	hold(sk, pk, id, s.s.URL)
	b.refused("did not choose", pass, preview...)
	if seen() != before {
		t.Fatal("a prior receipt bypassed the store check")
	}
	b.must(pass, args...) // the approved replay may now use the matching local file
	if seen() == before || s.logged("GET") != 1 {
		t.Fatal("expected a local receipt without another GET")
	}
	before = seen()
	hold(sk, pk, id, "") // a local receipt cannot authorize an older notice
	hold(sk, pk, madeUpShare(), "")
	hold(sk, pk, madeUpShare(), other.s.URL)
	stranger, key := testKey()
	hold(stranger, key, madeUpShare(), s.s.URL)
	mark = b.len()
	b.refused("not pinned", pass, args...)
	if strings.Count(since(b, mark), "named no store.") != 2 || !strings.Contains(since(b, mark), other.s.URL) || seen() != before ||
		box.logged("GET")+private.logged("")+other.logged("") != 0 || s.logged("GET") != 1 {
		t.Fatal("retried through a different service or counted an unauthorized receipt")
	}
}

func TestRouteOptions(t *testing.T) {
	private, box, s := newStandIn(t), publicInbox(t), publicStore(t)
	p := sender(t, private)
	file, _ := pkgFile(t, 5000)
	origin := inboxURL(box)
	p.ends(2, "", nil, "send", "-inbox", origin, "peer", file, madeUpShare())
	p.ends(2, "", nil, "receive", "-inbox")
	for _, cmd := range [][]string{{"send", "peer", file, madeUpShare()}, {"receive", "-out", t.TempDir()}} {
		for _, bad := range [][]string{
			{"-inbox", "", "-store", s.s.URL}, {"-inbox", origin + "/" + madeUpSecret, "-store", s.s.URL},
			{"-inbox", origin, "-store", private.address()}, {"-inbox", origin, "-inbox", origin}, {"-store", s.s.URL, "-inbox", origin},
		} {
			args := append([]string{cmd[0]}, bad...)
			p.ends(2, "", nil, append(args, cmd[1:]...)...)
		}
	}
	pass := []string{testPass}
	p.refused("no file of card relays", pass, "send", "-inbox", origin, "-store", s.s.URL, "peer", file, madeUpShare())
	if private.logged("")+box.logged("")+s.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("invalid choice reached a service")
	}
	storePin(t, p, storePeer(t, private), "-inbox")
	p.must(pass, "send", "-inbox", file, madeUpShare())
	p.must(pass, "send", "-store", s.s.URL, "-inbox", file, madeUpShare())
}

func TestRouteRefusal(t *testing.T) {
	private, s := newStandIn(t), publicStore(t)
	p := sender(t, private)
	host := filepath.Join(p.dir, hostFile)
	before, _ := os.ReadFile(host)
	for _, why := range []string{"403", "refused AUTH", "refused the request"} {
		box := publicInbox(t)
		if why == "403" {
			box.answer["UPGRADE"] = "gate-403"
		} else if why == "refused AUTH" {
			box.frames = "auth-refused.frames"
		} else {
			box.frames = "closed.frames"
		}
		mark := p.len()
		p.refused(why, []string{testPass}, "receive", "-inbox", inboxURL(box), "-store", s.s.URL, "-out", t.TempDir())
		said := since(p, mark)
		if strings.Contains(said, "bean-deliver host") || strings.Contains(said, "address on record") || strings.Contains(said, "it said:") {
			t.Fatal("private recovery or server text on public refusal")
		}
	}
	after, _ := os.ReadFile(host)
	if !bytes.Equal(before, after) || private.logged("")+s.logged("") != 0 {
		t.Fatal("public refusal touched another service")
	}
}

func TestRouteDenied(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply []any
		want  string
	}{
		{"refused", []any{false, "blocked"}, "inbox answered OK false. It may still deliver the notice"},
		{"null flag", []any{nil, "blocked"}, "not of its form"},
		{"null reason", []any{true, nil}, "not of its form"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, box, s := newStandCards(t), publicInbox(t), publicStore(t)
			box.ok = tc.reply
			p, reader := carder(t, sc), carder(t, sc)
			reader.must([]string{"publish", testPass}, "card", "publish", "-address", vectorAddr, "-inbox", inboxURL(box))
			storePin(t, p, reader, "reader")
			file, hash := pkgFile(t, 5000)
			mark := p.len()
			code := p.run([]string{testPass}, "send", "-inbox", inboxURL(box), "-store", s.s.URL, "reader", file, madeUpShare())
			box.mu.Lock()
			n := len(box.wraps)
			box.mu.Unlock()
			said := since(p, mark)
			if n != 1 || s.logged("PUT") != 1 || s.logged("DELETE") != 0 || uploadsOf(p) == "" || !strings.Contains(said, "take-back -store "+s.s.URL+" "+hash) {
				t.Errorf("retained %d notices, missing recovery or unexpected delete", n)
			}
			if code != 1 || !strings.Contains(said, tc.want) || strings.Contains(said, "did not take the notice") ||
				(tc.name != "refused" && !strings.Contains(said, "Delivery remains unknown")) {
				t.Errorf("exit %d, retained %d, got %s", code, n, lineOf(said, "send: "))
			}
		})
	}
}

// A public inbox may challenge only after a request. The client then asks
// once, signs in, and reads. It refuses an inbox that needs no sign-in.
func TestRouteLateChallenge(t *testing.T) {
	quick := standard
	quick.ask, quick.relay = 10*time.Millisecond, 5*time.Second
	for _, late := range []string{"AUTH", "EVENT", "EOSE"} {
		t.Run(late, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			box.late = late
			p := newPerson(t)
			p.at(today)
			p.roots, p.wait = rootsOf(box, s), &quick
			p.must([]string{testPass, testPass}, "init")
			key, from := testKey()
			holdNotice(t, box, key, p.pub(), notice{sha256: goodHash, size: 4321, share: madeUpShare(), store: s.s.URL})
			mark := p.len()
			if late == "AUTH" {
				p.must([]string{testPass}, "requests", "-inbox", inboxURL(box))
				if !strings.Contains(since(p, mark), from) || box.logged("AUTH "+p.pub()) != 1 {
					t.Fatal("no sign-in, or no notice after it")
				}
			} else {
				p.refused("without asking the reader to sign in", []string{testPass}, "receive", "-inbox", inboxURL(box), "-out", t.TempDir())
				if box.logged("AUTH ") != 0 {
					t.Fatal("signed in to an inbox that did not ask")
				}
			}
			if box.logged("ASK "+probe) != 1 {
				t.Fatal("expected one request before AUTH")
			}
		})
	}
}
