package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// newest is the answer of a relay that gives at most n events: the newest
// of those that are not after until (NIP-01, and max_limit of NIP-11).
func newest(ws []json.RawMessage, filter json.RawMessage, n int) []json.RawMessage {
	var f struct{ Until *int64 }
	json.Unmarshal(filter, &f)
	at := func(w json.RawMessage) int64 {
		var e nostr.Event
		json.Unmarshal(w, &e)
		return int64(e.CreatedAt)
	}
	ws = slices.DeleteFunc(ws, func(w json.RawMessage) bool { return f.Until != nil && at(w) > *f.Until })
	slices.SortStableFunc(ws, func(a, b json.RawMessage) int { return int(at(b) - at(a)) })
	return ws[:min(n, len(ws))]
}

// junk is a stranger's wrap that opens for nobody.
func junk(t *testing.T, to, content string, at int64) json.RawMessage {
	t.Helper()
	e := nostr.Event{Kind: nostr.KindGiftWrap, CreatedAt: nostr.Timestamp(at), Content: content,
		Tags: nostr.Tags{{"p", to}, {"expiration", fmt.Sprint(expiration(today))}}}
	if err := e.Sign(nostr.GeneratePrivateKey()); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A relay can give fewer notices than it holds. A contact's notice under
// a stranger's newer ones is still found, and where it cannot be, the
// client says that more may wait.
func TestInboxPages(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  string
		most  int
		junk  int
		step  int64 // seconds between two of them
		found bool
		more  bool
	}{
		"under two pages":              {"", 60, 130, 1, true, false},
		"under a page of one second":   {"", 60, 60, 0, true, true},
		"a small page of one second":   {"", 20, 25, 0, true, true},
		"a tiny page of one second":    {"", 5, 8, 0, true, true},
		"no junk":                      {"", 60, 0, 1, true, false},
		"under more than is asked for": {"", maxWraps, maxInbox + 2*maxWraps, 1, false, true},
		"a relay without until":        {"no until", 60, 130, 1, false, true},
		"a relay that then refuses":    {"one request", 60, 3, 1, true, true},
		"a relay that then closes":     {"closes", 60, 3, 1, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			box.most, box.mode = tc.most, tc.mode
			p := newPerson(t)
			p.at(today)
			p.roots = rootsOf(box, s)
			p.must([]string{testPass, testPass}, "init")
			key, from := testKey()
			holdNotice(t, box, key, p.pub(), notice{sha256: goodHash, size: 4321, share: madeUpShare(), store: s.s.URL})
			for i := range tc.junk {
				box.wraps = append(box.wraps, junk(t, p.pub(), "x", today.Unix()+200-int64(i)*tc.step/40))
			}
			mark := p.len()
			p.must([]string{testPass}, "requests", "-inbox", inboxURL(box))
			out := since(p, mark)
			if strings.Contains(out, from) != tc.found || strings.Contains(out, "More may wait") != tc.more {
				t.Fatalf("after %d requests:\n%s", box.reqs.Load(), out)
			}
		})
	}
}

// The client says that more may wait where the relay may hold more, and
// not for a few notices of one second.
func TestInboxPageLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		most, held int
		at         int64
		more       bool
	}{
		"two of one second":         {500, 2, today.Unix(), false},
		"a whole page at time zero": {60, 70, 0, true},
		"two at time zero":          {500, 2, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			box, s := publicInbox(t), publicStore(t)
			box.most = tc.most
			p := newPerson(t)
			p.at(today)
			p.roots = rootsOf(box, s)
			p.must([]string{testPass, testPass}, "init")
			for range tc.held {
				box.wraps = append(box.wraps, junk(t, p.pub(), "x", tc.at))
			}
			mark := p.len()
			p.must([]string{testPass}, "requests", "-inbox", inboxURL(box))
			if out := since(p, mark); strings.Contains(out, "More may wait") != tc.more {
				t.Fatalf("after %d requests:\n%s", box.reqs.Load(), out)
			}
		})
	}
}

// One wrap past 64 KiB on a relay that anyone writes to is one notice that
// cannot be read. It does not hide the others.
func TestInboxBigWrap(t *testing.T) {
	box, s := publicInbox(t), publicStore(t)
	p := newPerson(t)
	p.at(today)
	p.roots = rootsOf(box, s)
	p.must([]string{testPass, testPass}, "init")
	key, from := testKey()
	box.wraps = append(box.wraps, junk(t, p.pub(), strings.Repeat("x", 200<<10), today.Unix()))
	holdNotice(t, box, key, p.pub(), notice{sha256: goodHash, size: 4321, share: madeUpShare(), store: s.s.URL})
	mark := p.len()
	p.must([]string{testPass}, "requests", "-inbox", inboxURL(box))
	if !strings.Contains(since(p, mark), from) {
		t.Fatal(since(p, mark))
	}
}

// A card relay takes events of any size too.
func TestCardFindPassesABigEvent(t *testing.T) {
	sc := newStandCards(t)
	bob, sk, _ := pinned(t, sc)
	big := signed(t, sk, today.Unix()-1, cardKind, nil, strings.Repeat("x", 200<<10))
	sc.raw = []string{`["EVENT","cards",` + string(big) + `]`}
	mark := bob.out.Len()
	bob.must(nil, "card", "find")
	if !strings.Contains(since(bob, mark), sameLine) {
		t.Fatal(since(bob, mark))
	}
}

// The bytes of a large event go as it comes, so that many of them do not
// use up the room for the inbox. Its place in the answer stays.
func TestTooLarge(t *testing.T) {
	raw := junk(t, strings.Repeat("a", 64), strings.Repeat("x", 900<<10), 1234)
	id, at := wrapPlace(raw)
	cut := tooLarge(raw)
	cid, cat := wrapPlace(cut)
	if len(cut) > 200 || cid != id || cat != at || at != 1234 {
		t.Fatal(len(cut), cid, cat)
	}
}
