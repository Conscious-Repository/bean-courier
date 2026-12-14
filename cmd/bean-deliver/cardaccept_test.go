package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// The gate of peer cards for 0.9 (the scope's 3.12): nine items on
// loopback, with stand-in card relays and TLS, and no host, no bean and
// no nak. The people and their keys are made up.

var today = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// published has alice publish a card with her address, and gives her,
// the relay, and her address.
func published(t *testing.T, sc *standCards) (*person, string) {
	alice := carder(t, sc)
	alice.at(today)
	addr := madeAddr(t)
	alice.must([]string{"publish", testPass}, "card", "publish", "-address", addr)
	return alice, addr
}

// TestCardAccept1Publish: the relay holds one event of the form of 3.3,
// and its content is the address and nothing else.
func TestCardAccept1Publish(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	held := sc.held()
	if len(held) != 1 {
		t.Fatalf("the relay holds %d events", len(held))
	}
	ev, err := readEvent(held[0], true)
	if err != nil || ev.Kind != cardKind || len(ev.Tags) != 0 || ev.Content != `{"v":0,"address":"`+addr+`"}` || ev.PubKey != alice.pub() || int64(ev.CreatedAt) != today.Unix() {
		t.Fatalf("the event: %v %s", err, held[0])
	}
	if !bytes.Contains(held[0], []byte(`"tags":[]`)) {
		t.Fatalf("the event has no empty list of tags: %s", held[0])
	}
	if ok, _ := ev.CheckSignature(); !ok || !ev.CheckID() {
		t.Fatal("the event does not verify")
	}
	if !strings.Contains(alice.out.String(), "OK: "+sc.line()+": the relay answered OK.") {
		t.Fatalf("publish:\n%s", alice.out.String())
	}
}

// TestCardAccept2Find: a peer who pinned alice from a contact file sees
// the same address.
func TestCardAccept2Find(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	file, _ := contactOf(t, alice, addr)
	bob := carder(t, sc)
	bob.at(today)
	bob.pinOf("alice", file, aliceWords)
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	got := lineOf(since(bob, mark), "not checked: contact alice:")
	if got != "not checked: contact alice: a card of this key states the same address as your pin. A relay can show an old card." {
		t.Fatalf("find:\n%s", since(bob, mark))
	}
}

// TestCardAccept3FirstContact: a third person writes alice's card as a
// contact file from 16 digits typed at a terminal, and pins it.
func TestCardAccept3FirstContact(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	_, mine := contactOf(t, alice, addr)
	carol := carder(t, sc)
	carol.at(today)
	out := filepath.Join(t.TempDir(), "alice.contact")
	carol.must([]string{alice.pub()[:16]}, "card", "find", "-out", out)
	if !strings.Contains(carol.out.String(), "  Its key states the day 2026-12-14 UTC. Its event id starts ") || !strings.Contains(carol.out.String(), ". A relay can show an old card.") {
		t.Fatalf("-out names no day or id:\n%s", carol.out.String())
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, mine) {
		t.Fatalf("the file: %q, want the bytes of me: %q", got, mine)
	}
	carol.pinOf("alice", out, aliceWords)
}

// TestCardAccept4ChangedAddress: a second card a second later states
// another address. find says so, and the pin's file keeps its bytes.
func TestCardAccept4ChangedAddress(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	file, _ := contactOf(t, alice, addr)
	bob := carder(t, sc)
	bob.at(today.Add(time.Minute))
	bob.pinOf("alice", file, aliceWords)
	pin := filepath.Join(bob.dir, contactsDir, "alice")
	before, _ := os.ReadFile(pin)
	alice.at(today.Add(time.Second))
	next := madeAddr(t)
	alice.must([]string{"publish", testPass}, "card", "publish", "-address", next)
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	out := since(bob, mark)
	if !strings.Contains(out, "not checked: contact alice: a card of this key states ANOTHER address than your pin.") ||
		!strings.Contains(out, "  The card's address: "+next) || !strings.Contains(out, "  Your pin's address: "+addr) {
		t.Fatalf("find:\n%s", out)
	}
	if after, _ := os.ReadFile(pin); !bytes.Equal(after, before) {
		t.Fatal("the pin's file changed")
	}
}

// TestCardAccept5StolenKey: a card of the true key with another address
// gives the lines of item 4, and changes nothing. The holder's own find
// shows it.
func TestCardAccept5StolenKey(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	file, _ := contactOf(t, alice, addr)
	bob := carder(t, sc)
	bob.at(today.Add(time.Minute))
	bob.pinOf("alice", file, aliceWords)
	pin := filepath.Join(bob.dir, contactsDir, "alice")
	before, _ := os.ReadFile(pin)
	sk, _ := openWith(t, alice)
	thief := madeAddr(t)
	sc.hold(signed(t, sk, today.Unix()+30, cardKind, nil, cardContent(thief)))
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	if out := since(bob, mark); !strings.Contains(out, "ANOTHER address than your pin") || !strings.Contains(out, "  The card's address: "+thief) {
		t.Fatalf("find:\n%s", out)
	}
	if after, _ := os.ReadFile(pin); !bytes.Equal(after, before) {
		t.Fatal("the pin's file changed")
	}
	alice.at(today.Add(time.Minute))
	mark = alice.out.Len()
	alice.must(nil, "card", "find")
	if got := lineOf(since(alice, mark), "not checked: your own key:"); got != "not checked: your own key: a card of this key states the address "+thief+". A relay can show an old card." {
		t.Fatalf("the holder's find:\n%s", since(alice, mark))
	}
}

// TestCardAccept6DatedAhead: one relay keeps a card of today, and one a
// card of that key dated a year ahead. The card of today decides, and the
// count grows only when the second passes until over.
func TestCardAccept6DatedAhead(t *testing.T) {
	sk, pk := testKey()
	addr := madeAddr(t)
	now := signed(t, sk, today.Unix(), cardKind, nil, cardContent(addr))
	ahead := signed(t, sk, today.AddDate(1, 0, 0).Unix(), cardKind, nil, cardContent(madeAddr(t)))
	peer := filepath.Join(t.TempDir(), "peer.contact")
	os.WriteFile(peer, append(contactFile{delivery: pk, address: addr}.bytes(), '\n'), 0o600)
	for _, pass := range []bool{false, true} {
		one, two := newStandCards(t), newStandCards(t)
		one.hold(now)
		two.hold(ahead)
		two.passUntil = pass
		bob := carder(t, one, two)
		bob.at(today.Add(time.Minute))
		bob.pinOf("peer", peer, aliceWords)
		mark := bob.out.Len()
		bob.must(nil, "card", "find")
		out := since(bob, mark)
		want := "left out: 0 events"
		if pass {
			want = "left out: 1 event "
		}
		if !strings.Contains(out, "not checked: contact peer: a card of this key states the same address as your pin.") || !strings.Contains(out, want) {
			t.Fatalf("pass until %v:\n%s", pass, out)
		}
		// With the card ahead alone, no card of this key was kept.
		bob.writeRelays(two.line() + "\n")
		mark = bob.out.Len()
		bob.must(nil, "card", "find")
		if !strings.Contains(since(bob, mark), "not checked: contact peer: this tool kept no card of this key.") {
			t.Fatalf("the card ahead alone, pass until %v:\n%s", pass, since(bob, mark))
		}
	}
}

// TestCardAccept7LeftOut: a changed signature, a content changed after
// the signing, and an event of another kind that the relay sends against
// the filter. Each is counted, and the older card stays.
func TestCardAccept7LeftOut(t *testing.T) {
	sk, pk := testKey()
	addr := madeAddr(t)
	card := signed(t, sk, today.Unix()-60, cardKind, nil, cardContent(addr))
	var e1, e2 nostr.Event
	json.Unmarshal(signed(t, sk, today.Unix(), cardKind, nil, cardContent(madeAddr(t))), &e1)
	e1.Sig = strings.Repeat("1", 128)
	json.Unmarshal(signed(t, sk, today.Unix(), cardKind, nil, cardContent("")), &e2)
	e2.Content = cardContent(madeAddr(t))
	b1, _ := json.Marshal(e1)
	b2, _ := json.Marshal(e2)
	sc := newStandCards(t)
	sc.keepAll = true
	sc.hold(card, b1, b2)
	sc.extra = []json.RawMessage{signed(t, sk, today.Unix(), 1, nil, cardContent(""))}
	peer := filepath.Join(t.TempDir(), "peer.contact")
	os.WriteFile(peer, append(contactFile{delivery: pk, address: addr}.bytes(), '\n'), 0o600)
	bob := carder(t, sc)
	bob.at(today.Add(time.Minute))
	bob.pinOf("peer", peer, aliceWords)
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	out := since(bob, mark)
	if !strings.Contains(out, "not checked: contact peer: a card of this key states the same address as your pin.") || !strings.Contains(out, "left out: 3 events") {
		t.Fatalf("find:\n%s", out)
	}
}

// TestCardAccept8OtherForm: a later event of the true key in another
// form gives the key no card, and the older card does not come back.
func TestCardAccept8OtherForm(t *testing.T) {
	sk, pk := testKey()
	addr := madeAddr(t)
	card := signed(t, sk, today.Unix()-60, cardKind, nil, cardContent(addr))
	peer := filepath.Join(t.TempDir(), "peer.contact")
	os.WriteFile(peer, append(contactFile{delivery: pk, address: addr}.bytes(), '\n'), 0o600)
	for name, f := range map[string]struct {
		tags    nostr.Tags
		content string
	}{
		"a tag":            {nostr.Tags{{"d", "bean-card"}}, cardContent(addr)},
		"a member twice":   {nil, `{"v":0,"v":0,"address":"` + addr + `"}`},
		"an unknown one":   {nil, `{"v":0,"address":"` + addr + `","name":"x"}`},
		"another order":    {nil, `{"address":"` + addr + `","v":0}`},
		"a space":          {nil, `{"v":0, "address":"` + addr + `"}`},
		"a false checksum": {nil, cardContent(addr[:len(addr)-1] + flipLast(addr))},
		"upper case":       {nil, cardContent(strings.ToUpper(addr))},
	} {
		sc := newStandCards(t)
		sc.keepAll = true
		sc.hold(card, signed(t, sk, today.Unix(), cardKind, f.tags, f.content))
		bob := carder(t, sc)
		bob.at(today.Add(time.Minute))
		bob.pinOf("peer", peer, aliceWords)
		mark := bob.out.Len()
		bob.must(nil, "card", "find")
		if got := lineOf(since(bob, mark), "not checked: contact peer:"); !strings.HasPrefix(got, "not checked: contact peer: the latest event that this tool kept is of a form that it does not read.") {
			t.Errorf("%s:\n%s", name, since(bob, mark))
		}
		out := filepath.Join(t.TempDir(), "peer.contact")
		bob.refused("no card that this tool kept", []string{pk[:16]}, "card", "find", "-out", out)
	}
}

func flipLast(a string) string {
	if a[len(a)-1] == 'q' {
		return "p"
	}
	return "q"
}

// TestCardAccept9Empty: after publish -empty, the contact's line and the
// holder's own say that the latest event is an empty card, with its day
// and the 12 digits of its id.
func TestCardAccept9Empty(t *testing.T) {
	sc := newStandCards(t)
	alice, addr := published(t, sc)
	file, _ := contactOf(t, alice, addr)
	alice.at(today.Add(time.Second))
	alice.must([]string{"publish", testPass}, "card", "publish", "-empty")
	held := sc.held()
	if len(held) != 1 {
		t.Fatalf("the relay holds %d events", len(held))
	}
	ev, _ := readEvent(held[0], true)
	if ev.Content != emptyCard {
		t.Fatalf("the relay holds %s", held[0])
	}
	stamp := "  Its key states the day 2026-12-14 UTC. Its event id starts " + ev.ID[:12] + "."
	bob := carder(t, sc)
	bob.at(today.Add(time.Minute))
	bob.pinOf("alice", file, aliceWords)
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	out := since(bob, mark)
	if !strings.Contains(out, "not checked: contact alice: the latest event that this tool kept is an empty card.") || !strings.Contains(out, stamp) {
		t.Fatalf("find:\n%s", out)
	}
	alice.at(today.Add(time.Minute))
	mark = alice.out.Len()
	alice.must(nil, "card", "find")
	if out := since(alice, mark); !strings.Contains(out, "not checked: your own key: the latest event that this tool kept is an empty card.") || !strings.Contains(out, stamp) {
		t.Fatalf("the holder's find:\n%s", out)
	}
	// A relay that sends the old card with the empty one gives the same
	// line. One that sends the old card alone shows a card.
	sk, _ := openWith(t, alice)
	old := signed(t, sk, today.Unix(), cardKind, nil, cardContent(addr))
	both, only := newStandCards(t), newStandCards(t)
	both.keepAll = true
	both.hold(old, held[0])
	only.hold(old)
	for sc, want := range map[*standCards]string{
		both: "not checked: contact alice: the latest event that this tool kept is an empty card.",
		only: "not checked: contact alice: a card of this key states the same address as your pin.",
	} {
		bob.roots = certsOf(sc)
		bob.writeRelays(sc.line() + "\n")
		mark := bob.out.Len()
		bob.must(nil, "card", "find")
		if !strings.Contains(since(bob, mark), want) {
			t.Fatalf("want %q:\n%s", want, since(bob, mark))
		}
	}
}
