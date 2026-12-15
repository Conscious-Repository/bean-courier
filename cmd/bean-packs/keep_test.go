package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFindKeep(t *testing.T) {
	r := newReader(t)
	e := r.signer.announce(t, exampleDigest, "quote \" 雪\n☃")
	other := newSigner(t).announce(t, exampleDigest, e.Content)
	r.choices("publisher "+r.signer.pk+" a", "publisher "+other.PubKey+" b", "relay "+r.relay.url())
	pretty, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	r.relay.hold(r.signer.pk, pretty)
	r.relay.hold(other.PubKey, raw(t, other))
	dir := r.dir + "/announcements"
	path := dir + "/" + e.ID
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	has(t, out, "  event id "+e.ID, "  event id "+other.ID)
	noFile(t, dir)

	out, code = r.run("find", "-keep", e.ID)
	exitIs(t, code, 0, out)
	noFile(t, dir+"/"+other.ID)
	for _, p := range []string{dir, path} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm()&0077 != 0 {
			t.Fatalf("not private: %s, %v", p, err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.Count(b, []byte("\n")) != 1 {
		t.Fatalf("want a single line: %v", err)
	}
	r.choices("publisher " + r.signer.pk + " a")
	out, code = r.run("find", "-file", path)
	exitIs(t, code, 0, out)
	has(t, out, "  event id "+e.ID, "pack "+exampleDigest)
	hasNot(t, out, other.ID)

	file := r.dir + "/events"
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	out, code = r.run("find", "-file", file, "-keep", e.ID)
	exitIs(t, code, 1, out)
	if before, _ := os.ReadFile(path); string(before) != "mine" {
		t.Fatal("overwrote an existing file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	out, code = r.run("find", "-file", file, "-keep", e.ID)
	exitIs(t, code, 0, out)
	if saved, _ := os.ReadFile(path); !bytes.Equal(saved, b) {
		t.Fatal("changed the file event")
	}
	if len(r.a.requests())+len(r.b.requests()) != 0 {
		t.Fatal("asked a host")
	}
}

func TestFindKeepRefusal(t *testing.T) {
	r := newReader(t)
	dir := r.dir + "/announcements"
	for _, id := range []string{"", "a", strings.Repeat("A", 64), strings.Repeat("a", 63) + "/"} {
		out, code := r.run("find", "-keep", id)
		exitIs(t, code, 2, out)
	}
	out, code := r.run("find", "-keep", exampleDigest, "-keep", exampleDigest)
	exitIs(t, code, 2, out)
	if len(r.relay.requests()) != 0 {
		t.Fatal("dialed before checking the event id")
	}
	good := r.signer.announce(t, exampleDigest, "other")
	other := newSigner(t).announce(t, exampleDigest, good.Content)
	bad := r.signer.announce(t, exampleDigest, "bad")
	bad.Sig = strings.Repeat("0", 128)
	r.relay.hold(r.signer.pk, raw(t, other), raw(t, bad), raw(t, good))
	for _, id := range []string{other.ID, bad.ID, strings.Repeat("0", 64)} {
		out, code := r.run("find", "-keep", id)
		exitIs(t, code, 1, out)
		has(t, out, "no announcement of a recorded key verified")
		noFile(t, dir)
	}
	down := newRelay(t)
	address := down.url()
	down.s.Close()
	r.choices("publisher "+r.signer.pk+" a", "relay "+r.relay.url(), "relay "+address)
	out, code = r.run("find", "-keep", good.ID)
	exitIs(t, code, 1, out)
	has(t, out, good.ID)
	noFile(t, dir)
	r.choices("publisher "+r.signer.pk+" a", "relay "+r.relay.url())
	target := t.TempDir()
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	out, code = r.run("find", "-keep", good.ID)
	exitIs(t, code, 1, out)
	noFile(t, target+"/"+good.ID)
}
