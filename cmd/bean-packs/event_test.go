package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// eventFile writes events, one on each line, and gives the path.
func eventFile(t *testing.T, w *world, raws ...json.RawMessage) string {
	var b strings.Builder
	for _, r := range raws {
		b.Write(r)
		b.WriteByte('\n')
	}
	f := w.dir + "/events"
	if err := os.WriteFile(f, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestEventForm holds the form of scope 3.1. Each event is signed, and
// none is shown: each counts as of another form.
func TestEventForm(t *testing.T) {
	s := newSigner(t)
	d := strings.Repeat("ab", 32)
	cases := map[string]nostr.Tags{
		"x twice":                 {{"x", d}, {"x", strings.Repeat("cd", 32)}, {"t", "bean-pack"}},
		"the same x twice":        {{"x", d}, {"x", d}, {"t", "bean-pack"}},
		"x of three elements":     {{"x", d, "more"}, {"t", "bean-pack"}},
		"a mark of three":         {{"x", d}, {"t", "bean-pack", "more"}},
		"no mark":                 {{"x", d}, {"m", "application/json"}},
		"another mark":            {{"x", d}, {"t", "bean-packs"}},
		"x in upper case":         {{"x", strings.ToUpper(d)}, {"t", "bean-pack"}},
		"x of 63 digits":          {{"x", d[:63]}, {"t", "bean-pack"}},
		"no x":                    {{"t", "bean-pack"}},
		"x of one element":        {{"x"}, {"t", "bean-pack"}},
		"x with a digest and ../": {{"x", "../" + d[3:]}, {"t", "bean-pack"}},
	}
	for name, tags := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.choices("publisher " + s.pk + " lab-a")
			out, code := w.run("find", "-file", eventFile(t, w, raw(t, s.sign(t, 1063, "a title", tags))))
			exitIs(t, code, 0, out)
			if entries(out) != 0 {
				t.Fatalf("shown:\n%s", out)
			}
			has(t, out, "0 announcements of these keys in the file. A file can leave announcements out.\n", "0 events with a signature that does not hold, 1 of another form, 0 that were not asked for.")
		})
	}
	// A mark among other t tags is a mark.
	w := newWorld(t)
	w.choices("publisher " + s.pk + " lab-a")
	out, _ := w.run("find", "-file", eventFile(t, w, raw(t, s.sign(t, 1063, "", nostr.Tags{{"t", "survey"}, {"x", d}, {"t", "bean-pack"}}))))
	if entries(out) != 1 {
		t.Fatalf("a mark beside another t tag is not read:\n%s", out)
	}
}

// TestEventStrict holds the copied strict reader: a member twice, a
// member that the form does not name, and bytes that are no UTF-8.
func TestEventStrict(t *testing.T) {
	w := newWorld(t)
	w.choices("publisher " + exampleKey + " example")
	twice := strings.Replace(exampleEvent, `"kind":1063,`, `"kind":1063,"kind":1063,`, 1)
	extra := strings.Replace(exampleEvent, `"kind":1063,`, `"kind":1063,"more":1,`, 1)
	notUTF := strings.Replace(exampleEvent, "made-up", "made\xffup", 1)
	upper := strings.Replace(exampleEvent, `"kind"`, `"Kind"`, 1)
	f := eventFile(t, w, []byte(twice), []byte(extra), []byte(notUTF), []byte(upper), []byte("not json"))
	out, code := w.run("find", "-file", f)
	exitIs(t, code, 0, out)
	has(t, out, "0 events with a signature that does not hold, 5 of another form")
}

// TestEventNotAsked: an event of a key that is not recorded, of another
// kind, or with no mark is not shown, also when the relay sends it
// against the filter. Each is in one count.
func TestEventNotAsked(t *testing.T) {
	r := newReader(t)
	stranger := newSigner(t)
	d := sum(fixture(t))
	r.relay.hold(r.signer.pk,
		raw(t, stranger.announce(t, d, "a stranger")),
		raw(t, r.signer.sign(t, 1064, "another kind", nostr.Tags{{"x", d}, {"t", "bean-pack"}})),
		raw(t, r.signer.sign(t, 1063, "no mark", nostr.Tags{{"x", d}})),
		raw(t, r.signer.announce(t, d, "the one")))
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	if entries(out) != 1 {
		t.Fatalf("one entry:\n%s", out)
	}
	hasNot(t, out, "a stranger", "another kind", "no mark", stranger.pk)
	has(t, out, "Left out: 0 events with a signature that does not hold, 1 of another form, 2 that were not asked for.")
	// A recorded key that the relay sends for another key's request is
	// not asked for there.
	other := newSigner(t)
	r.choices("publisher "+r.signer.pk+" lab-a", "publisher "+other.pk+" lab-b", "relay "+r.relay.url())
	r.relay.hold(other.pk, raw(t, r.signer.announce(t, d, "sent for the other key")))
	out, _ = r.run("find")
	hasNot(t, out, "sent for the other key")
	// The same by -file: a key that is not recorded is not asked for.
	w := newWorld(t)
	w.choices("publisher " + r.signer.pk + " lab-a")
	out, _ = w.run("find", "-file", eventFile(t, w, raw(t, stranger.announce(t, d, "a stranger"))))
	has(t, out, "0 events with a signature that does not hold, 0 of another form, 1 that were not asked for.")
}

// TestEventDuplicates: two events of one key for one digest are two
// entries. One event from two relays is one.
func TestEventDuplicates(t *testing.T) {
	r := newReader(t)
	d := sum(fixture(t))
	one := raw(t, r.signer.announce(t, d, "first"))
	two := raw(t, r.signer.announce(t, d, "second"))
	r.relay.hold(r.signer.pk, one, two)
	second := newRelay(t)
	second.hold(r.signer.pk, one)
	r.choices("publisher "+r.signer.pk+" lab-a", "relay "+r.relay.url(), "relay "+second.url())
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	if entries(out) != 2 {
		t.Fatalf("two entries:\n%s", out)
	}
	has(t, out, "2 announcements of 1 key from 2 relays.")
}

// TestEventOrder: the order is by digest, then key, then id, whatever
// dates the events state.
func TestEventOrder(t *testing.T) {
	s := newSigner(t)
	low, high := strings.Repeat("1", 64), strings.Repeat("f", 64)
	at := func(digest string, when int64) json.RawMessage {
		e := nostr.Event{Kind: 1063, CreatedAt: nostr.Timestamp(when), Content: digest[:1], Tags: nostr.Tags{{"x", digest}, {"t", "bean-pack"}}}
		if err := e.Sign(s.sk); err != nil {
			t.Fatal(err)
		}
		return raw(t, e)
	}
	for _, dates := range [][2]int64{{1, 2000000000}, {2000000000, 1}} {
		w := newWorld(t)
		w.choices("publisher " + s.pk + " lab-a")
		out, _ := w.run("find", "-file", eventFile(t, w, at(high, dates[0]), at(low, dates[1])))
		if i, j := strings.Index(out, "pack "+low), strings.Index(out, "pack "+high); i < 0 || j < 0 || i > j {
			t.Fatalf("the order follows the dates:\n%s", out)
		}
	}
}

// TestEventOrderTies: for one digest, the order is by key, then by id.
func TestEventOrderTies(t *testing.T) {
	a, b := newSigner(t), newSigner(t)
	if a.pk > b.pk {
		a, b = b, a
	}
	w := newWorld(t)
	w.choices("publisher "+a.pk+" a", "publisher "+b.pk+" b")
	ea1, ea2 := a.announce(t, exampleDigest, "one"), a.announce(t, exampleDigest, "two")
	if ea1.ID > ea2.ID {
		ea1, ea2 = ea2, ea1
	}
	out, _ := w.run("find", "-file", eventFile(t, w, raw(t, b.announce(t, exampleDigest, "b")), raw(t, ea2), raw(t, ea1)))
	i1, i2, ib := strings.Index(out, quoted(ea1.Content)), strings.Index(out, quoted(ea2.Content)), strings.Index(out, `"b"`)
	if !(i1 >= 0 && i1 < i2 && i2 < ib) {
		t.Fatalf("not by key, then id:\n%s", out)
	}
}

// TestEventNoPlaces: no url, fallback or size of an event reaches the
// output.
func TestEventNoPlaces(t *testing.T) {
	w := newWorld(t)
	w.choices("publisher " + exampleKey + " example")
	out, _ := w.run("find", "-file", eventFile(t, w, []byte(exampleEvent)))
	hasNot(t, out, "a.invalid", "b.invalid", "37079", "application/json")
	r := newReader(t)
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, exampleDigest, "t")))
	out, _ = r.run("find")
	hasNot(t, out, "url.invalid", "fallback.invalid", "37079")
}

// TestFileLimits: a file past 1000 events of one key is refused. A line
// past 64 KiB is refused.
func TestFileLimits(t *testing.T) {
	s := newSigner(t)
	w := newWorld(t)
	w.choices("publisher " + s.pk + " lab-a")
	one := raw(t, s.announce(t, exampleDigest, "t"))
	many := make([]json.RawMessage, 1001)
	for i := range many {
		many[i] = one
	}
	out, code := w.run("find", "-file", eventFile(t, w, many...))
	exitIs(t, code, 1, out)
	has(t, out, "more than 1000 events of the key "+s.pk)
	if entries(out) != 0 {
		t.Fatal("an entry of a refused file is shown")
	}
	out, code = w.run("find", "-file", eventFile(t, w, many[:1000]...))
	exitIs(t, code, 0, out)
	big := json.RawMessage(`{"pad":"` + strings.Repeat("a", maxEvent) + `"}`)
	out, code = w.run("find", "-file", eventFile(t, w, one, big))
	exitIs(t, code, 1, out)
	has(t, out, "line 2 of", "is past 64 KiB")
}
