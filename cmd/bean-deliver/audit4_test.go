package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestListKeyFaults holds that list counts a public half with no key as a
// fault, with the repair that keyString names, and, with a key of init
// -plain, a public half that is not the key's own.
func TestListKeyFaults(t *testing.T) {
	q := newPerson(t)
	os.MkdirAll(q.dir, 0o700)
	os.WriteFile(q.dir+"/"+pubFile, []byte(strings.Repeat("a", 64)+"\n"), 0o600)
	q.refused("  key: there is a delivery.pub in "+q.dir+" with no key: a stop of an earlier init may have left it. The person moves it away, then runs bean-deliver init", nil, "list")

	p := newPerson(t)
	p.must([]string{"plain"}, "init", "-plain")
	_, other := testKey()
	os.WriteFile(p.dir+"/"+pubFile, []byte(other+"\n"), 0o600)
	p.refused("  its public half: "+p.dir+"/"+pubFile+" is not the public half of the key. The person writes it again from the key", nil, "list")
}

// TestListLatestUpload holds that each line of uploads counts the host's
// time from the latest upload of its hash: the host keeps a blob until
// its last upload ends.
func TestListLatestUpload(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	t0 := time.Now()
	p.clock = func() time.Time { return t0 }
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	p.clock = func() time.Time { return t0.Add(10 * time.Hour) }
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	before := p.out.Len()
	p.must(nil, "list")
	said := p.out.String()[before:]
	if strings.Count(said, "it deletes it in about 168 hours") != 2 || !strings.Contains(said, ", counted from the latest upload of this hash at this host, at "+stamp(t0.Add(10*time.Hour))+"\n") {
		t.Fatalf("list of two uploads of %s:\n%s", hash, said)
	}
}

// TestWhatWaits holds R23: a package is counted once by its hash, and
// only when it will be fetched. A file there with other bytes is not.
func TestWhatWaits(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	b := recording(t, "b")
	os.WriteFile(filepath.Join(out, b.hash+".bean"), []byte("other"), 0o600)
	p.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "receive: 1 package waits, 600 bytes in all, as the notices name them\n") {
		t.Fatalf("what waits:\n%s", p.out.String())
	}
}

// TestDamagedPinStops holds the words of a damaged pin at contact add: it
// stops contact add for every contact, and its repair needs the eight
// words from a new call.
func TestDamagedPinStops(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	os.WriteFile(p.dir+"/"+contactsDir+"/peer", []byte("x\n"), 0o600)
	_, other := testKey()
	os.WriteFile(p.dir+"/other.contact", append(contactFile{delivery: other, address: "age1madeup"}.bytes(), '\n'), 0o600)
	p.refused("adds the contact again at their own terminal, with the eight words from a new call. Until then, this command stops at that pin, whoever it is for. Nothing was pinned\n", nil, "contact", "add", "other", p.dir+"/other.contact")
}
