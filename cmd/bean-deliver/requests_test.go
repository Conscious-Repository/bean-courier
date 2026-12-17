package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func holdNotice(t *testing.T, box *standIn, key, to string, n notice) json.RawMessage {
	t.Helper()
	sender, err := nostr.GetPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := buildWrap(key, sender, to, n, expiration(today), today)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	box.mu.Lock()
	box.wraps = append(box.wraps, raw)
	box.mu.Unlock()
	return raw
}

func TestRequests(t *testing.T) {
	box, s := publicInbox(t), publicStore(t)
	p := newPerson(t)
	p.at(today)
	p.roots = rootsOf(box, s)
	p.must([]string{testPass, testPass}, "init")
	pk := p.pub()
	// The key that signed the seal is different from every wrap key.
	k1, a := testKey()
	k2, b := testKey()
	if a > b {
		a, b = b, a
		k1, k2 = k2, k1
	}
	n := notice{sha256: goodHash, size: 4321, share: madeUpShare(), store: s.s.URL}
	holdNotice(t, box, k2, pk, n)
	raw := holdNotice(t, box, k1, pk, n)
	box.wraps = append(box.wraps, raw)
	holdNotice(t, box, k1, pk, n)
	var outer nostr.Event
	if err := json.Unmarshal(raw, &outer); err != nil {
		t.Fatal(err)
	}
	args := []string{"requests", "-inbox", inboxURL(box)}
	for _, bad := range [][]string{
		{"requests", "-out", t.TempDir()}, {"requests", "-other", inboxURL(box)}, {"requests", "-inbox"}, {"requests", "-inbox", box.s.URL},
		{"requests", "-inbox", inboxURL(box) + "/" + madeUpSecret}, append(args, "-store", s.s.URL), append(args, "-out", t.TempDir()),
	} {
		p.ends(2, "", nil, bad...)
	}
	if box.logged("") != 0 {
		t.Fatal("invalid requests option dialed")
	}
	pass := []string{testPass}
	for i := 0; i < 2; i++ {
		mark := p.len()
		p.must(pass, args...)
		said := since(p, mark)
		if !strings.Contains(said, a+"  2 distinct wraps\n  "+b+"  1 distinct wrap") || !strings.Contains(said, "AUTH links") ||
			!strings.Contains(said, "Never pin") || !strings.Contains(said, "A relay can hide") {
			t.Fatal("wrong sender, ordering, count or disclosure")
		}
		for _, hidden := range []string{outer.PubKey, outer.ID, n.store, n.sha256, n.share, "4321 bytes"} {
			if strings.Contains(said, hidden) {
				t.Fatal("printed notice data or a wrap identity")
			}
		}
	}
	if s.logged("")+box.logged("GET") != 0 || box.logged("AUTH "+pk) != 2 {
		t.Fatal("expected two authenticated inbox queries only")
	}
	for _, name := range []string{contactsDir, blocksFile, seenWraps, seenShares, uploadsFile} {
		if _, err := os.Lstat(filepath.Join(p.dir, name)); !os.IsNotExist(err) {
			t.Fatalf("requests wrote %s", name)
		}
	}
	mark := p.len()
	p.refused("not pinned", pass, "receive", "-inbox", inboxURL(box), "-out", t.TempDir())
	for _, key := range []string{a, b, s.s.URL} {
		if strings.Contains(since(p, mark), key) {
			t.Fatal("ordinary receive disclosed a request")
		}
	}
	if s.logged("") != 0 {
		t.Fatal("fetched from an unknown key")
	}
	// A valid outer key has the same form. It cannot stand for the signer.
	p.must([]string{testPass, outer.PubKey}, "block", "add")
	mark = p.len()
	p.must(pass, args...)
	if !strings.Contains(since(p, mark), a+"  2 distinct wraps") {
		t.Fatal("blocked by the outer key")
	}
}

func TestBlockDelivery(t *testing.T) {
	for _, routed := range []bool{false, true} {
		mode := "private"
		if routed {
			mode = "public"
		}
		t.Run(mode, func(t *testing.T) {
			host, store := newStandIn(t), publicStore(t)
			reader, sender := storePeer(t, host, store), storePeer(t, host)
			reader.at(today)
			sk, key := openWith(t, sender)
			box, files := host, host
			out := t.TempDir()
			req, receive := []string{"requests"}, []string{"receive"}
			body := sealedLike(5000)
			n := notice{sha256: hashOf(body), size: 5000, share: madeUpShare()}
			if routed {
				box, files = publicInbox(t), store
				reader.roots.AddCert(box.s.Certificate())
				n.store = store.s.URL
				req = append(req, "-inbox", inboxURL(box))
				receive = append(receive, "-inbox", inboxURL(box), "-store", n.store)
			}
			receive = append(receive, "-out", out)
			files.blobs[n.sha256] = body
			holdNotice(t, box, sk, reader.pub(), n)
			pass := []string{testPass}
			mark := reader.len()
			reader.must(pass, req...)
			if !strings.Contains(since(reader, mark), key) {
				t.Fatal("missing unknown sender")
			}
			reader.must([]string{testPass, key}, "block", "add")
			mark = reader.len()
			reader.must(pass, req...)
			reader.must(pass, receive...)
			if strings.Contains(since(reader, mark), key) || !strings.Contains(since(reader, mark), "Skipped by local block") {
				t.Fatal("blocked sender was visible")
			}
			storePin(t, reader, sender, "first")
			reader.must(pass, receive...)
			// Moving the pin away and adding another name cannot undo a block.
			if err := os.Rename(filepath.Join(reader.dir, contactsDir, "first"), filepath.Join(t.TempDir(), "old")); err != nil {
				t.Fatal(err)
			}
			storePin(t, reader, sender, "second")
			mark = reader.len()
			reader.must(pass, receive...)
			local := filepath.Join(out, n.sha256+".bean")
			if err := os.WriteFile(local, body, 0600); err != nil {
				t.Fatal(err)
			}
			reader.must(pass, receive...)
			if !strings.Contains(since(reader, mark), "Skipped by local block") || strings.Contains(since(reader, mark), "second") ||
				strings.Contains(since(reader, mark), n.sha256) || files.logged("GET")+box.logged("GET") != 0 {
				t.Fatal("renaming bypassed a block or exposed a package")
			}
			for _, name := range []string{seenWraps, seenShares} {
				if _, err := os.Stat(filepath.Join(reader.dir, name)); !os.IsNotExist(err) {
					t.Fatalf("blocked delivery wrote %s", name)
				}
			}
			if err := os.Remove(local); err != nil {
				t.Fatal(err)
			}
			reader.must([]string{testPass, key}, "block", "remove")
			mark = reader.len()
			reader.must(pass, req...)
			if strings.Contains(since(reader, mark), key) || files.logged("GET") != 0 {
				t.Fatal("requests showed or fetched a pinned delivery")
			}
			reader.must(pass, receive...)
			if !bytes.Equal(sealedFile(t, local), body) || files.logged("GET") != 1 {
				t.Fatal("pending delivery unavailable after unblock")
			}
			if routed && host.logged("") != 0 {
				t.Fatal("routed requests used private host")
			}
		})
	}
}

func TestRequestsRejectsBadWraps(t *testing.T) {
	box := publicInbox(t)
	reader := newPerson(t)
	reader.roots = box.roots()
	reader.must([]string{testPass, testPass}, "init")
	sk, pk := openWith(t, reader)
	now := today
	reader.at(now)
	exp := strconv.FormatInt(expiration(now), 10)
	past := strconv.FormatInt(now.Unix()-60, 10)
	otherSK, otherPK := testKey()
	_, forgedRumorPK := testKey()
	add := func(edit func(*hand)) string {
		s, spk := testKey()
		h := hand{
			rumorKind: noticeKind, rumorKey: spk, rumorTags: nostr.Tags{},
			sealKind: nostr.KindSeal, sealTags: nostr.Tags{{"expiration", exp}}, sealSigner: s,
			wrapKind: nostr.KindGiftWrap, wrapTags: nostr.Tags{{"p", pk}, {"expiration", exp}},
		}
		if edit != nil {
			edit(&h)
		}
		box.wraps = append(box.wraps, json.RawMessage(h.build(t, s, sk)))
		return spk
	}
	goodPK := add(nil)
	prior := add(nil)
	var seen nostr.Event
	if err := json.Unmarshal(box.wraps[1], &seen); err != nil {
		t.Fatal(err)
	}
	old := []byte("stale\n" + seen.ID + " " + exp + " " + strconv.FormatInt(now.Unix(), 10) + "\n")
	path := filepath.Join(reader.dir, seenWraps)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reader.dir, seenShares), []byte("torn"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := []string{
		otherPK, forgedRumorPK, prior,
		add(func(h *hand) { h.wrapTags[0][1] = otherPK }),
		add(func(h *hand) { h.wrap = func(w *nostr.Event) { w.Sig = flip(w.Sig) } }),
		add(func(h *hand) { h.sealTo = otherPK }),
		add(func(h *hand) { h.sealKind = 1 }),
		add(func(h *hand) { h.rumorKind = 1 }),
		add(func(h *hand) { h.sealSigner = otherSK }),
		add(func(h *hand) { h.rumorKey = forgedRumorPK }),
		add(func(h *hand) {
			h.sealTags, h.wrapTags = nostr.Tags{{"expiration", past}}, nostr.Tags{{"p", pk}, {"expiration", past}}
		}),
		add(func(h *hand) { h.sealTags = nostr.Tags{{"expiration", past}} }),
	}
	mark := reader.len()
	reader.must([]string{testPass}, "requests", "-inbox", inboxURL(box))
	out := since(reader, mark)
	if !strings.Contains(out, goodPK) {
		t.Fatalf("missing valid author %s", goodPK)
	}
	for _, key := range bad {
		if strings.Contains(out, key) {
			t.Errorf("displayed rejected author %s", key)
		}
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, old) {
		t.Fatal("requests changed seen-wraps")
	}
}

// The inbox authenticates just before expiry. Its answer arrives at expiry.
func TestRequestsExpiry(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	sk, key := testKey()
	end := time.Unix(expiration(today), 0)
	for _, cmd := range []string{"requests", "receive"} {
		box := publicInbox(t)
		p.roots = box.roots()
		holdNotice(t, box, sk, p.pub(), notice{sha256: goodHash, size: 5000, share: madeUpShare()})
		p.clock = func() time.Time {
			if box.logged("AUTH ") == 0 {
				return end.Add(-time.Second)
			}
			return end
		}
		args := []string{cmd, "-inbox", inboxURL(box)}
		if cmd == "receive" {
			p.refused("expired, by this machine's clock", []string{testPass}, append(args, "-out", t.TempDir())...)
		} else {
			mark := p.len()
			p.must([]string{testPass}, args...)
			if said := since(p, mark); strings.Contains(said, key) || !strings.Contains(said, "0 unpinned keys") {
				t.Fatal("listed a notice that expired during the query")
			}
		}
	}
}

func TestRequestsAnswer(t *testing.T) {
	host := newStandIn(t)
	p := storePeer(t, host)
	host.frames = "closed.frames"
	mark := p.len()
	p.refused("complete authenticated answer", []string{testPass}, "requests")
	if s := since(p, mark); strings.Contains(s, "it said") || strings.Contains(s, "restricted") || strings.Contains(s, "unpinned keys") {
		t.Fatal("quoted a remote refusal or claimed an answer")
	}
	host2 := newStandIn(t)
	q := storePeer(t, host2)
	q.at(today)
	sk, _ := testKey()
	raw := holdNotice(t, host2, sk, q.pub(), notice{sha256: goodHash, size: 5000, share: madeUpShare()})
	for len(host2.wraps) < maxWraps {
		host2.wraps = append(host2.wraps, raw)
	}
	q.must([]string{testPass}, "requests")
	if !strings.Contains(q.out.String(), "reached 1000") || !strings.Contains(q.out.String(), "1 distinct wrap\n") {
		t.Fatal("missing limit or wrong count")
	}
}

func TestBlockMixed(t *testing.T) {
	host, s := newStandIn(t), publicStore(t)
	p := storePeer(t, host, s)
	p.at(today)
	blocked, allowed := storePeer(t, host), storePeer(t, host)
	storePin(t, p, blocked, "stop")
	storePin(t, p, allowed, "allow")
	stop, ban := openWith(t, blocked)
	yes, pin := openWith(t, allowed)
	unknown, key := testKey()
	p.must([]string{testPass, ban}, "block", "add")
	sibling := secondFolder(t, p, keyFile)
	mark := sibling.len()
	sibling.must([]string{testPass}, "block", "list")
	if strings.Contains(since(sibling, mark), ban) {
		t.Fatal("a second folder inherited the block")
	}
	body := sealedLike(5000)
	n := notice{sha256: hashOf(body), size: 5000, share: madeUpShare(), store: s.s.URL}
	s.blobs[n.sha256] = body
	holdNotice(t, host, stop, p.pub(), n)
	holdNotice(t, host, unknown, p.pub(), n)
	// The same bytes can arrive under an independent, unblocked pin.
	holdNotice(t, host, yes, p.pub(), n)
	n.store = "https://other.example"
	holdNotice(t, host, stop, p.pub(), n)
	pass := []string{testPass}
	mark = p.len()
	p.must(pass, "requests")
	if said := since(p, mark); !strings.Contains(said, key) || strings.Contains(said, pin) || strings.Contains(said, ban) || strings.Contains(said, n.store) || strings.Contains(said, s.s.URL) || s.logged("") != 0 {
		t.Fatal("mixed requests did not isolate the unpinned sender")
	}
	mark = p.len()
	out := t.TempDir()
	p.refused("not pinned", pass, "receive", "-store", s.s.URL, "-out", out)
	if said := since(p, mark); !strings.Contains(said, "Skipped by local block: 2 notices") || strings.Contains(said, n.store) || strings.Contains(said, "as stop") || s.logged("GET") != 1 || !bytes.Equal(sealedFile(t, filepath.Join(out, n.sha256+".bean")), body) {
		t.Fatal("blocked notices affected the unblocked delivery or revealed a store")
	}
	for _, file := range []string{seenShares, seenWraps} {
		lines, err := os.ReadFile(filepath.Join(p.dir, file))
		if err != nil || bytes.Count(lines, []byte("\n")) != 1 {
			t.Fatalf("expected only one receipt in %s", file)
		}
	}
}

// Reject one line, then accept later output. A later success cannot
// make a partial list complete.
type failLine struct {
	match  string
	failed bool
}

func (w *failLine) Write(b []byte) (int, error) {
	if !w.failed && bytes.Contains(b, []byte(w.match)) {
		w.failed = true
		return 0, io.ErrShortWrite
	}
	return len(b), nil
}

func TestRequestsOutput(t *testing.T) {
	box := publicInbox(t)
	p := newPerson(t)
	p.at(today)
	p.must([]string{"plain"}, "init", "-plain")
	_, block := testKey()
	p.must([]string{block}, "block", "add")
	sk, key := testKey()
	holdNotice(t, box, sk, p.pub(), notice{sha256: goodHash, size: 5000, share: madeUpShare()})
	check := func(match string, args ...string) {
		t.Helper()
		w := &failLine{match: match}
		e := &env{out: w, now: p.clock, roots: box.roots()}
		if code := run(e, append([]string{"-dir", p.dir}, args...)); code != 1 || !w.failed {
			t.Errorf("lost output for %s: exit %d, failed write %t", args[0], code, w.failed)
		}
	}
	check(block, "block", "list")
	check("AUTH links", "requests", "-inbox", inboxURL(box))
	if box.logged("") != 0 {
		t.Error("dialed before printing the AUTH warning")
	}
	check(key, "requests", "-inbox", inboxURL(box))
}
