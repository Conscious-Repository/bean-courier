package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// The same request goes out even with recorded keys and hosts. The relay
// learns none of them. Repeating a relay line still sends just one REQ.
func TestBrowseFilter(t *testing.T) {
	r := newReader(t)
	r.relay.first = func(ctx context.Context, c *websocket.Conn) {
		send(ctx, c, "AUTH", "a test challenge")
	}
	r.choices("publisher "+r.signer.pk+" lab-a", "relay "+r.relay.url(),
		"relay "+r.relay.url(), "host "+r.a.line(), "host "+r.b.line())
	before := tree(t, r.dir)
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, r.relay.url()+" gave 0 events", "0 candidates", "fewer than 1000")
	hasNot(t, out, r.signer.pk, "lab-a")
	reqs := r.relay.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want one", len(reqs))
	}
	var m []json.RawMessage
	if json.Unmarshal(reqs[0], &m) != nil || len(m) != 3 {
		t.Fatalf("unexpected request: %s", reqs[0])
	}
	var f map[string]any
	want := map[string]any{"kinds": []any{1063.0}, "#t": []any{"bean-pack"}, "limit": 1000.0}
	if json.Unmarshal(m[2], &f) != nil || !reflect.DeepEqual(f, want) {
		t.Fatalf("filter is %s, want %v", m[2], want)
	}
	r.relay.mu.Lock()
	labels := strings.Join(r.relay.labels, " ")
	r.relay.mu.Unlock()
	if labels != "REQ CLOSE" {
		t.Fatalf("sent %q, want only REQ and CLOSE", labels)
	}
	if len(r.a.requests())+len(r.b.requests()) != 0 || tree(t, r.dir) != before {
		t.Fatal("browse contacted a host or wrote a file")
	}
}

// A single relay line suffices. Two keys can name the same title and
// digest, and even a relay that ignores the filters cannot pick a key.
func TestBrowseSelectThenFind(t *testing.T) {
	r := newReader(t)
	r.choices("relay " + r.relay.url())
	a, b := r.signer, newSigner(t)
	if a.pk > b.pk {
		a, b = b, a
	}
	one := a.announce(t, exampleDigest, exampleTitle)
	two := b.announce(t, exampleDigest, exampleTitle)
	bad := b.announce(t, exampleDigest, "bad signature")
	bad.Sig = strings.Repeat("0", 128)
	wrong := b.sign(t, 1064, "other kind", one.Tags)
	unmarked := a.sign(t, 1063, "no mark", nostr.Tags{{"x", exampleDigest}})
	upper := strings.Replace(exampleEvent, exampleKey, strings.ToUpper(exampleKey), 1)
	r.relay.hold("", raw(t, two), raw(t, bad), raw(t, wrong), raw(t, unmarked), []byte(upper), raw(t, one))
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	for _, event := range []nostr.Event{one, two} {
		has(t, out, "candidate key "+event.PubKey+" (not recorded)\n"+
			"  claimed SHA-256 "+exampleDigest+"\n  event id "+event.ID+"\n"+
			"  the key's own title: "+quoted(exampleTitle)+"\n  seen on "+r.relay.url()+"\n")
	}
	has(t, out, "1 with bad id or signature, 2 malformed, 1 of another kind", "Anyone can sign", "independently")
	hasNot(t, out, "\npack ", quoted(bad.Content), bad.ID, wrong.ID, unmarked.ID, "url.invalid")
	if strings.Count(out, "\ncandidate key ") != 2 || strings.Index(out, one.ID) >= strings.Index(out, two.ID) {
		t.Fatalf("want two candidates ordered by key:\n%s", out)
	}
	out, code = r.run("find")
	exitIs(t, code, 1, out)
	has(t, out, "has no publisher line")
	if len(r.relay.requests()) != 1 {
		t.Fatal("find dialed without a recorded key")
	}

	// The person now records one key. The relay sends both on purpose.
	r.choices("publisher "+a.pk+" chosen", "relay "+r.relay.url())
	r.relay.hold(a.pk, raw(t, two), raw(t, one))
	out, code = r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, "candidate key "+a.pk+" (your name for it: chosen)", "candidate key "+b.pk+" (not recorded)")
	out, code = r.run("find")
	exitIs(t, code, 0, out)
	has(t, out, "\npack "+exampleDigest+"\n", "  stated by the key "+a.pk+" (your name for it: chosen)")
	hasNot(t, out, b.pk)
}

// A complete answer can be empty. It counts as an answer, never as
// another source of an announcement.
func TestBrowseEmptyRelay(t *testing.T) {
	w := newWorld(t)
	a, b := newRelay(t), newRelay(t)
	w.choices("relay "+a.url(), "relay "+b.url())
	a.hold("", []byte(exampleEvent))
	out, code := w.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, "1 candidate. 2 relays answered.", "  seen on "+a.url(), b.url()+" gave 0 events")
	hasNot(t, out, "  seen on "+b.url())
}

func TestBrowseSources(t *testing.T) {
	w := newWorld(t)
	a, b := newRelay(t), newRelay(t)
	w.choices("relay "+a.url(), "relay "+b.url())
	k := newSigner(t)
	first := k.announce(t, strings.Repeat("0", 64), "only on the second relay")
	shared := k.announce(t, exampleDigest, "shared claim")
	duplicate := raw(t, shared)
	fake := first
	fake.Sig = strings.Repeat("0", 128)
	a.hold("", duplicate, raw(t, fake), duplicate)
	b.hold("", duplicate, raw(t, first), duplicate)
	out, code := w.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, a.url()+" gave 3 events. Left out here: 1 with bad id or signature, 0 malformed, 0 of another kind, 1 repeated.",
		b.url()+" gave 3 events. Left out here: 0 with bad id or signature, 0 malformed, 0 of another kind, 1 repeated.",
		"  seen on "+a.url()+"\n  seen on "+b.url()+"\n", first.ID, shared.ID)
	if strings.Count(out, "  seen on ") != 3 || strings.Count(out, shared.ID) != 1 || strings.Index(out, first.ID) >= strings.Index(out, shared.ID) {
		t.Fatalf("want both claims in digest order and each source once:\n%s", out)
	}
}

// An incomplete answer is neither an empty answer nor a source.
func TestBrowseFailure(t *testing.T) {
	w := newWorld(t)
	bad, good := newRelay(t), newRelay(t)
	bad.play = func(ctx context.Context, c *websocket.Conn, sub, author string) bool {
		sendRaw(ctx, c, sub, []byte(exampleEvent))
		send(ctx, c, "CLOSED", sub, "dropped before the end")
		return true
	}
	w.choices("relay " + bad.url())
	out, code := w.run("browse")
	exitIs(t, code, 1, out)
	has(t, out, bad.url()+" failed:")
	hasNot(t, out, exampleKey, "0 candidates")
	good.hold("", []byte(exampleEvent))
	w.choices("relay "+bad.url(), "relay "+good.url())
	out, code = w.run("browse")
	exitIs(t, code, 1, out)
	has(t, out, bad.url()+" failed:", "  seen on "+good.url(), exampleKey)
	hasNot(t, out, "  seen on "+bad.url())
}

func TestBrowseLimit(t *testing.T) {
	r := newReader(t)
	r.relay.hold("", []byte(exampleEvent))
	for i := 1; i < 1000; i++ {
		r.relay.hold("", []byte("{}"))
	}
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, exampleKey, "gave 1000 events", "999 malformed", "More may wait there.")
	r.relay.hold("", []byte("{}"))
	out, code = r.run("browse")
	exitIs(t, code, 1, out)
	has(t, out, "no relay gave a complete answer")
	hasNot(t, out, exampleKey, "0 candidates")
}

func TestBrowseLargeMessage(t *testing.T) {
	r := newReader(t)
	other := newRelay(t)
	r.choices("relay "+r.relay.url(), "relay "+other.url())
	r.relay.hold("", []byte(exampleEvent), []byte(`{"title":"`+strings.Repeat("a", maxPublic)+`"}`))
	other.hold("", []byte(exampleEvent))
	out, code := r.run("browse")
	exitIs(t, code, 1, out)
	has(t, out, "past 1 MiB", "  seen on "+other.url(), "1 candidate. 1 relay answered.")
	hasNot(t, out, "  seen on "+r.relay.url())
}

// One event past 64 KiB is left out, and the rest of the relay's answer
// stays.
func TestBrowseBigEvent(t *testing.T) {
	r := newReader(t)
	big := newSigner(t).announce(t, strings.Repeat("a", 64), strings.Repeat("a", maxEvent)) // valid but for its size
	r.relay.hold("", raw(t, big), []byte(exampleEvent))
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, exampleKey, "gave 2 events", "1 malformed", "1 candidate. 1 relay answered.")
	hasNot(t, out, big.PubKey)
}

func TestBrowseTitles(t *testing.T) {
	r := newReader(t)
	title := "quoted \"\n\x1b " + strings.Repeat("x", 120)
	r.relay.hold("", raw(t, r.signer.announce(t, exampleDigest, title)),
		raw(t, r.signer.announce(t, exampleDigest, "-UNKNOWN-pack")))
	before := tree(t, r.dir)
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, quoted(title), withheld, "2 candidates")
	hasNot(t, out, "-UNKNOWN-pack", "\x1b", "url.invalid", "fallback.invalid")
	if len(r.a.requests())+len(r.b.requests()) != 0 || tree(t, r.dir) != before {
		t.Fatal("browse contacted a host or wrote a file")
	}
}

func TestBrowseArgs(t *testing.T) {
	r := newReader(t)
	for _, args := range [][]string{{"browse", "extra"}, {"browse", "-file", "events"}} {
		out, code := r.run(args...)
		exitIs(t, code, 2, out)
	}
	r.choices("publisher "+r.signer.pk+" lab-a", "host "+r.a.line())
	out, code := r.run("browse")
	exitIs(t, code, 1, out)
	has(t, out, "no relay line")
	if len(r.relay.requests())+len(r.a.requests()) != 0 {
		t.Fatal("dialed on invalid arguments or without a relay")
	}
}
