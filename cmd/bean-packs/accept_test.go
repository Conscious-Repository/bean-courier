package main

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"testing"
)

// The acceptance test of bean DECISIONS 369 (d), one test for each item
// (scope 3.12). Item 6 is in offline_test.go, and runs in make accept.

// reader is a person with one recorded key, one relay and two hosts.
type reader struct {
	*world
	relay  *standRelay
	a, b   *standHost
	signer signer
}

func newReader(t *testing.T) *reader {
	r := &reader{world: newWorld(t), relay: newRelay(t), a: newHost(t, ""), b: newHost(t, "/packs/v1"), signer: newSigner(t)}
	r.choices("# made-up choices of a test",
		"publisher "+r.signer.pk+" lab-a",
		"relay "+r.relay.url(),
		"host "+r.a.line(),
		"host "+r.b.line())
	return r
}

func TestAccept1Discovery(t *testing.T) {
	r := newReader(t)
	d := sum(fixture(t))
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, d, "a made-up pack")))
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	has(t, out, "asking "+r.relay.url()+" for the key "+r.signer.pk+" (your name for it: lab-a)",
		"\npack "+d+"\n",
		"  stated by the key "+r.signer.pk+" (your name for it: lab-a)",
		`  the key's own title: "a made-up pack"`,
		"1 announcement of 1 key from 1 relay.")
	if entries(out) != 1 || strings.Count(out, lastLine) != 1 {
		t.Errorf("one entry and its last lines once:\n%s", out)
	}
}

func TestAccept2ExplicitSelection(t *testing.T) {
	r := newReader(t)
	one := r.a.put(fixture(t))
	other := r.a.put([]byte("another made-up pack"))
	out, code := r.run("fetch")
	exitIs(t, code, 2, out)
	if len(r.a.requests())+len(r.b.requests()) != 0 {
		t.Fatal("fetch with no digest dialed a host")
	}
	out, code = r.run("fetch", one)
	exitIs(t, code, 0, out)
	for _, h := range []*standHost{r.a, r.b} {
		for _, q := range h.requests() {
			if !strings.HasSuffix(q, "/"+one) || strings.Contains(q, other) {
				t.Errorf("a request for another digest: %s", q)
			}
		}
	}
	noFile(t, r.pack(other))
}

func TestAccept3Download(t *testing.T) {
	r := newReader(t)
	d := r.b.put(fixture(t)) // only the second host has it
	out, code := r.run("fetch", d)
	exitIs(t, code, 0, out)
	got, err := os.ReadFile(r.pack(d))
	if err != nil || !bytes.Equal(got, fixture(t)) {
		t.Fatalf("packs/%s does not hold the pack: %v", d, err)
	}
	has(t, out, d+": fetched from "+r.b.line()+", with that SHA-256, to "+r.pack(d))
}

func TestAccept4SignatureVerification(t *testing.T) {
	// The example of scope 3.1, signed by nak, and one that the test signs.
	w := newWorld(t)
	own := newSigner(t)
	w.choices("publisher "+exampleKey+" example", "publisher "+own.pk+" own")
	ownEvent := raw(t, own.announce(t, exampleDigest, "signed by the test"))
	f := w.dir + "/events"
	os.WriteFile(f, []byte(exampleEvent+"\n"+string(ownEvent)+"\n"), 0o600)
	out, code := w.run("find", "-file", f)
	exitIs(t, code, 0, out)
	has(t, out, "pack "+exampleDigest, "stated by the key "+exampleKey+" (your name for it: example)",
		`the key's own title: "`+exampleTitle+`"`, "stated by the key "+own.pk+" (your name for it: own)",
		"2 announcements of 2 keys from the file.", "Left out: 0 events with a signature that does not hold, 0 of another form, 0 that were not asked for.")
	// The same two from a relay.
	rl := newRelay(t)
	rl.hold(exampleKey, []byte(exampleEvent))
	rl.hold(own.pk, ownEvent)
	w.choices("publisher "+exampleKey+" example", "publisher "+own.pk+" own", "relay "+rl.url())
	out, code = w.run("find")
	exitIs(t, code, 0, out)
	if entries(out) != 2 {
		t.Fatalf("two entries:\n%s", out)
	}
}

func TestAccept5HashVerification(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	out, code := r.run("fetch", d)
	exitIs(t, code, 0, out)
	b, err := os.ReadFile(r.pack(d))
	if err != nil || sum(b) != d {
		t.Fatalf("the file does not have the SHA-256 that it is named by")
	}
}

func TestAccept7RejectionOfChangedBytes(t *testing.T) {
	good := fixture(t)
	d := sum(good)
	changed := append([]byte(nil), good...)
	changed[100] ^= 1
	big := bytes.Repeat([]byte{'a'}, maxPack+1)
	for name, served := range map[string][]byte{"one byte changed": changed, "a short file": good[:len(good)-1], "past 64 MiB": big} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t)
			r.a.hook = func(w http.ResponseWriter, q *http.Request) bool { w.Write(served); return true }
			out, code := r.run("fetch", d)
			exitIs(t, code, 1, out)
			noFile(t, r.pack(d))
			if len(r.b.requests()) != 1 {
				t.Errorf("the next host was not tried:\n%s", out)
			}
			if name == "past 64 MiB" {
				has(t, out, "it sent more than 64 MiB, which no pack is")
			}
			if ents, _ := os.ReadDir(r.dir + "/packs"); len(ents) != 0 {
				t.Errorf("packs/ holds %d files", len(ents))
			}
		})
	}
}

func TestAccept8RejectionOfInvalidSignatures(t *testing.T) {
	r := newReader(t)
	d := sum(fixture(t))
	good := r.signer.announce(t, d, "the title as signed")
	sig := good
	sig.Sig = strings.Repeat("0", 128)
	title := good
	title.Content = "a title changed after the signing"
	tag := good
	tag.Tags = append(tag.Tags[:0:0], good.Tags...)
	tag.Tags[0] = []string{"x", strings.Repeat("a", 64)}
	bad := []string{string(raw(t, sig)), string(raw(t, title)), string(raw(t, tag))}
	for _, b := range bad {
		r.relay.hold(r.signer.pk, []byte(b))
	}
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	if entries(out) != 0 {
		t.Fatalf("an event that does not verify is shown:\n%s", out)
	}
	has(t, out, "Left out: 3 events with a signature that does not hold, 0 of another form, 0 that were not asked for.")
	hasNot(t, out, "the title as signed", "changed after", strings.Repeat("a", 64))
	f := r.dir + "/events"
	os.WriteFile(f, []byte(strings.Join(bad, "\n")), 0o600)
	out, code = r.run("find", "-file", f)
	exitIs(t, code, 0, out)
	if entries(out) != 0 {
		t.Fatalf("an event that does not verify is shown:\n%s", out)
	}
	has(t, out, "Left out: 3 events with a signature that does not hold")
}

func TestAccept9AlternateHost(t *testing.T) {
	good := fixture(t)
	d := sum(good)
	for name, hook := range map[string]func(w http.ResponseWriter, q *http.Request) bool{
		"404":         func(w http.ResponseWriter, q *http.Request) bool { w.WriteHeader(404); return true },
		"nothing":     func(w http.ResponseWriter, q *http.Request) bool { <-q.Context().Done(); return true },
		"other bytes": func(w http.ResponseWriter, q *http.Request) bool { w.Write([]byte("other bytes")); return true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t)
			r.a.hook = hook
			r.b.put(good)
			out, code := r.run("fetch", d)
			exitIs(t, code, 0, out)
			has(t, out, "fetched from "+r.b.line())
			if b, _ := os.ReadFile(r.pack(d)); sum(b) != d {
				t.Fatal("the pack is not there")
			}
			// A second folder that lists only the second host gives the
			// same file.
			w := newWorld(t)
			w.choices("publisher "+r.signer.pk+" lab-a", "host "+r.b.line())
			out, code = w.run("fetch", d)
			exitIs(t, code, 0, out)
			b1, _ := os.ReadFile(r.pack(d))
			b2, _ := os.ReadFile(w.pack(d))
			if !bytes.Equal(b1, b2) {
				t.Fatal("the two folders hold other bytes")
			}
		})
	}
}
