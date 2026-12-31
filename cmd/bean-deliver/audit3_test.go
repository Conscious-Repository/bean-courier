package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPinWordsForm holds the form of the words in a pin: after init
// -plain the pin is a plain file, which a program can edit, and its words
// go into the printed check. Words of another form are refused.
func TestPinWordsForm(t *testing.T) {
	si := newStandIn(t)
	p := newPerson(t)
	p.roots = si.roots()
	p.must([]string{"plain"}, "init", "-plain")
	p.must([]string{si.address()}, "host")
	_, peer := testKey()
	os.WriteFile(p.dir+"/peer.contact", append(contactFile{delivery: peer, address: vectorAddr}.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight"}, "contact", "add", "peer", p.dir+"/peer.contact")
	p.edit(contactsDir+"/peer", func(s string) string {
		return strings.Replace(s, "seven eight", `seven eight" -key x "`, 1)
	})
	f, _ := pkgFile(t, 5000)
	p.refused("send: the pin "+filepath.Join(p.dir, contactsDir, "peer")+" does not hold", nil, "send", "peer", f, "sha256:"+goodHash)
	p.refused("receive: the pin "+filepath.Join(p.dir, contactsDir, "peer")+" does not hold", nil, "receive", "-out", t.TempDir())
}

// TestFileModes holds the modes: 0700 for the folder and for contacts,
// 0600 for each file that the client writes.
func TestFileModes(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, _ := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	for name, want := range map[string]os.FileMode{
		"": 0o700, contactsDir: 0o700,
		keyFile: 0o600, pubFile: 0o600, hostFile: 0o600, contactsDir + "/peer": 0o600, uploadsFile: 0o600, lockFile: 0o600,
	} {
		fi, err := os.Stat(filepath.Join(p.dir, name))
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v (%v)", name, fi.Mode().Perm(), want, err)
		}
	}
}

// TestBeforeThePrompt holds that a cut pin, a cut delivery.pub and a cut
// host file are each refused before any prompt, with what was not done.
func TestBeforeThePrompt(t *testing.T) {
	si := newStandIn(t)
	f, hash := pkgFile(t, 5000)
	setup := func() *person {
		p := sender(t, si)
		p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
		return p
	}
	cases := []struct {
		name string
		cut  func(p *person)
		want map[string]string // a command: its refusal
	}{
		{"a pin of one line", func(p *person) { os.WriteFile(p.dir+"/"+contactsDir+"/peer", []byte("x\n"), 0o600) }, map[string]string{
			"send":    "send: the pin " + "%s/contacts/peer does not read as two lines, the first a delivery key and an address. The person removes that file, and adds the contact again at their own terminal, with the eight words from a new call. Nothing was sent\n",
			"receive": "receive: the pin %s/contacts/peer does not read as two lines",
			"contact": "contact: the pin %s/contacts/peer does not read as two lines",
		}},
		{"no delivery.pub", func(p *person) { os.Remove(p.dir + "/" + pubFile) }, map[string]string{
			"send":      "send: %s/delivery.pub could not be read. The person writes it again from the delivery key, as the client's README says under delivery.pub. Nothing was sent\n",
			"receive":   "Nothing was fetched\n",
			"take-back": "Nothing was taken back\n",
			"contact":   "Nothing was pinned\n",
			"host":      "Nothing was stored\n",
		}},
		{"a pin whose first line holds no key", func(p *person) {
			p.edit(contactsDir+"/peer", func(s string) string { _, rest, _ := strings.Cut(s, " "); return "nothex " + rest })
		}, map[string]string{"send": "send: the pin %s/contacts/peer does not read as two lines"}},
		{"a pin whose first line holds no address", func(p *person) {
			p.edit(contactsDir+"/peer", func(s string) string { return strings.Replace(s, " "+vectorAddr+"\n", " npub1madeup\n", 1) })
		}, map[string]string{"send": "send: the pin %s/contacts/peer does not read as two lines"}},
		{"no host", func(p *person) { os.Remove(p.dir + "/" + hostFile) }, map[string]string{
			"take-back": "take-back: there is no host on record in %s. The person runs bean-deliver host at their own terminal. Nothing was taken back. With no private host, use -inbox and -store: bean-deliver help has them\n",
		}},
	}
	for _, c := range cases {
		for cmd, want := range c.want {
			p := setup()
			c.cut(p)
			if strings.Contains(want, "%s") {
				want = strings.ReplaceAll(want, "%s", p.dir)
			}
			_, other := testKey()
			os.WriteFile(p.dir+"/other.contact", append(contactFile{delivery: other, address: vectorAddr}.bytes(), '\n'), 0o600)
			args := map[string][]string{
				"send":      {"send", "peer", f, "sha256:" + goodHash},
				"receive":   {"receive", "-out", t.TempDir()},
				"take-back": {"take-back", hash},
				"contact":   {"contact", "add", "other", p.dir + "/other.contact"},
				"host":      {"host"},
			}[cmd]
			if cmd == "host" {
				os.Rename(p.dir+"/"+hostFile, p.dir+"/host.old")
			}
			asked := len(p.asked)
			p.refused(want, nil, args...)
			if len(p.asked) != asked {
				t.Fatalf("%s, %s: the client asked", c.name, cmd)
			}
		}
	}
}

// TestMore holds smaller checks: the limit of the REQ, an out name that
// is a file, a public half with no key, the words of host with a key of
// init -plain, a seen-wraps that does not read in list, and what waits.
func TestMore(t *testing.T) {
	p, si, out := inbox(t, "")
	p.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(string(si.req), `"limit":1000`) {
		t.Fatalf("the REQ: %s", si.req)
	}
	file := filepath.Join(t.TempDir(), "a-file")
	os.WriteFile(file, []byte("x"), 0o600)
	p.ends(2, "receive: "+file+" is not a folder. Nothing was fetched", nil, "receive", "-out", file)
	os.WriteFile(p.dir+"/"+seenWraps, []byte("torn"), 0o600)
	p.refused("  seen-wraps: "+p.dir+"/"+seenWraps+" does not read as whole lines", nil, "list")

	q := newPerson(t)
	os.MkdirAll(q.dir, 0o700)
	os.WriteFile(q.dir+"/"+pubFile, []byte(strings.Repeat("a", 64)+"\n"), 0o600)
	q.refused("me: there is a delivery.pub in "+q.dir+" with no key: a stop of an earlier init may have left it. The person moves it away, then runs bean-deliver init", nil, "me", "-address", "age1madeup", "-out", q.dir+"/me.contact")

	r := newPerson(t)
	r.must([]string{"plain"}, "init", "-plain")
	r.must([]string{si.address()}, "host")
	if !strings.Contains(r.out.String(), "host: "+si.s.URL+"/…, in clear in "+r.dir+"/host, since the delivery key has no passphrase\n") {
		t.Fatalf("host:\n%s", r.out.String())
	}

	// What waits counts no package in the folder with its bytes.
	w, _, out2 := inbox(t, "two.frames")
	a := recording(t, "a")
	os.WriteFile(filepath.Join(out2, a.hash+".bean"), a.body, 0o600)
	w.must([]string{testPass}, "receive", "-out", out2)
	if !strings.Contains(w.out.String(), "receive: 1 package waits, 700 bytes in all, as the notices name them\n") {
		t.Fatalf("what waits:\n%s", w.out.String())
	}
}
