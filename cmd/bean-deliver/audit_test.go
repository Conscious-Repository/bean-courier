package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestEmptyLists holds that a list whose last line went is an empty list,
// and no torn file: after the last upload is taken back, list and
// take-back read uploads; after the one line of seen-wraps goes, receive
// runs twice.
func TestEmptyLists(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	p.must([]string{testPass}, "take-back", hash)
	if b, err := os.ReadFile(filepath.Join(p.dir, uploadsFile)); err != nil || len(b) != 0 {
		t.Fatalf("uploads after the last take-back: %q %v", b, err)
	}
	p.must(nil, "list")
	if !strings.Contains(p.out.String(), "  uploads: none on record\n") {
		t.Fatalf("list:\n%s", p.out.String())
	}
	p.refused("take-back: no upload of "+hash+" is on record", nil, "take-back", hash)

	q, _, out := inbox(t, "")
	exp := strconv.FormatInt(recordedAt, 10)
	os.WriteFile(filepath.Join(q.dir, seenWraps), []byte(goodHash+" "+exp+" "+exp+"\n"), 0o600)
	q.must([]string{testPass}, "receive", "-out", out)
	q.must([]string{testPass}, "receive", "-out", out)
	if b, err := os.ReadFile(filepath.Join(q.dir, seenWraps)); err != nil || len(b) != 0 {
		t.Fatalf("seen-wraps after its one line went: %q %v", b, err)
	}
}

// TestFetchAfterFailedUpload holds S11: after a failed upload, only a 404
// to the fetch takes the line out. Any other answer keeps the only key
// that deletes, with the take-back.
func TestFetchAfterFailedUpload(t *testing.T) {
	for _, code := range []string{"gate-403", "store-500", "busy-503"} {
		si := newStandIn(t)
		p := sender(t, si)
		f, hash := pkgFile(t, 5000)
		si.answer["PUT"] = "store-500"
		si.answer["GET"] = code
		p.refused("so what it holds is not known. Nothing was sent to the relay\n", []string{testPass}, "send", "peer", f, "sha256:"+goodHash)
		if ups := uploadsRead(t, p); len(ups) != 1 || ups[0].hash != hash || !strings.Contains(p.out.String(), "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
			t.Fatalf("%s: uploads %q:\n%s", code, uploadsOf(p), p.out.String())
		}
	}
}

// TestTornUploads holds that send reads uploads whole before any prompt,
// and refuses a torn file, whose last line a new one would join. list
// and take-back say which lines do not read, since one may hold a key.
func TestTornUploads(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	path := filepath.Join(p.dir, uploadsFile)
	os.WriteFile(path, []byte("abc def"), 0o600)
	asked := len(p.asked)
	p.refused("send: "+path+" does not read as whole lines: its last line has no end. The person looks at that line. If it has its five or six fields, they add a line end. They remove it only if it is cut short, and its key is then lost. Nothing was sent", nil, "send", "peer", f, "sha256:"+goodHash)
	if len(p.asked) != asked || len(si.log) != 0 {
		t.Fatal("send asked, or reached the host")
	}
	if b, _ := os.ReadFile(path); string(b) != "abc def" {
		t.Fatalf("uploads changed: %q", b)
	}
	// Lines of another form: each field, and the count of five or six.
	key := strings.Repeat("ab", 32)
	good := hash + " sha256:" + goodHash + " peer " + key + " 1700000000"
	bad := []string{
		"x" + good[1:],
		hash + " sha256:" + goodHash[:63] + " peer " + key + " 1700000000",
		hash + " sha256:" + goodHash + " p.er " + key + " 1700000000",
		hash + " sha256:" + goodHash + " peer " + key[:63] + " 1700000000",
		hash + " sha256:" + goodHash + " peer " + key + " 17e8",
		good + " sixth",
		hash + " sha256:" + goodHash + " peer " + key,
		good + " https://host.example seventh",
	}
	os.WriteFile(path, []byte(good+"\n"+strings.Join(bad, "\n")+"\n"), 0o600)
	before := p.out.Len()
	p.refused("list: 8 things on record do not read, as the lines above say", nil, "list")
	said := p.out.String()[before:]
	for i := range bad {
		if !strings.Contains(said, "  upload, line "+strconv.Itoa(i+2)+": does not read. It may hold a key: the person looks at it\n") {
			t.Fatalf("list does not name line %d:\n%s", i+2, said)
		}
	}
	if strings.Contains(said, key) || !strings.Contains(said, "  upload "+hash+": ") {
		t.Fatalf("list:\n%s", said)
	}
	p.refused("  Lines 2, 3, 4, 5, 6, 7, 8, 9 of "+path+" do not read. One may hold the key of an upload", nil, "take-back", goodHash)
}

// TestPlainWords holds the words before a key with no passphrase.
func TestPlainWords(t *testing.T) {
	p := newPerson(t)
	p.refused("no key was made", []string{"no"}, "init", "-plain")
	for _, want := range []string{"the host's address, each contact with its delivery key, address and identity words, and the keys of your uploads", "There is no way back to a passphrase but a new init in a new folder, and a new contact file to each peer.", "Type it yourself. An assistant does not type it for you."} {
		if !strings.Contains(p.asked[0], want) {
			t.Fatalf("the prompt does not say %q:\n%s", want, p.asked[0])
		}
	}
}

// TestThereOther holds R28's words: a file of the name with other bytes
// is named on its own line. A file there with the package's bytes, of a
// share not seen before, gets the check as a package received.
func TestThereOther(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	a, b := recording(t, "a"), recording(t, "b")
	os.WriteFile(filepath.Join(out, a.hash+".bean"), a.body, 0o600)
	os.WriteFile(filepath.Join(out, b.hash+".bean"), []byte("other"), 0o600)
	p.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	said := p.out.String()
	if !strings.Contains(said, "  "+filepath.Join(out, b.hash+".bean")+" is there with other bytes, or is no file. The person moves it away, and runs receive again.\n") {
		t.Fatalf("the path of a file of other bytes:\n%s", said)
	}
	if !strings.Contains(said, `-share <the share id from the sender> "`+filepath.Join(out, a.hash+".bean")+`"`) {
		t.Fatalf("no check for a file there already:\n%s", said)
	}
	// A link of the package's bytes is no file, whatever its length.
	os.Remove(filepath.Join(out, a.hash+".bean"))
	q, _, out2 := inbox(t, "two.frames")
	target := linkOfLength(t, len(a.body))
	os.WriteFile(target, a.body, 0o600)
	if err := os.Symlink(target, filepath.Join(out2, a.hash+".bean")); err != nil {
		t.Fatal(err)
	}
	q.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out2)
	if !strings.Contains(q.out.String(), " is there with other bytes, or is no file.") {
		t.Fatalf("a link:\n%s", q.out.String())
	}
}

// linkOfLength is a path of n bytes in a new folder, so that a link to
// it has the size of a package.
func linkOfLength(t *testing.T, n int) string {
	dir := t.TempDir()
	for len(dir)+1+200 < n-10 {
		dir = filepath.Join(dir, strings.Repeat("d", 200))
	}
	os.MkdirAll(dir, 0o700)
	name := strings.Repeat("f", n-len(dir)-1)
	return filepath.Join(dir, name)
}

// TestWrongPassphraseWords holds that each command says what it did not
// do.
func TestWrongPassphraseWords(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	_, peer := testKey()
	os.WriteFile(p.dir+"/other.contact", append(contactFile{delivery: peer, address: vectorAddr}.bytes(), '\n'), 0o600)
	p.refused("contact: the passphrase does not open the delivery key. Nothing was pinned\n", []string{"one two three four five six seven eight", "wrong"}, "contact", "add", "other", p.dir+"/other.contact")
	os.Rename(p.dir+"/"+hostFile, p.dir+"/host.old")
	p.refused("host: the passphrase does not open the delivery key. Nothing was stored\n", []string{si.address(), "wrong"}, "host")
}

// TestListFaults holds that list exits 1 when a thing on record does not
// read, and 0 when it is not there. A file in contacts of another name is
// no contact.
func TestListFaults(t *testing.T) {
	p := newPerson(t)
	p.must(nil, "list")
	p.must([]string{testPass, testPass}, "init")
	os.MkdirAll(p.dir+"/"+contactsDir, 0o700)
	os.WriteFile(p.dir+"/"+contactsDir+"/.DS_Store", []byte("made-up\n"), 0o600)
	p.must(nil, "list")
	if strings.Contains(p.out.String(), "DS_Store") {
		t.Fatalf("list names a file of another name:\n%s", p.out.String())
	}
	_, peer := testKey()
	for name, body := range map[string]string{
		"an address past 1959":       peer + " age1" + strings.Repeat("a", 1956) + "\nx\n",
		"an address of another form": peer + " npub1madeup\nx\n",
		"one line":                   peer + " age1madeup\n",
	} {
		os.WriteFile(p.dir+"/"+contactsDir+"/peer", []byte(body), 0o600)
		p.refused("list: 1 thing on record does not read", nil, "list")
		if !strings.Contains(p.out.String(), "  contact peer: the file does not read\n") {
			t.Fatalf("%s:\n%s", name, p.out.String())
		}
	}
	for name, set := range map[string]func(dir string){
		"a host file":   func(d string) { os.WriteFile(d+"/"+hostFile, []byte("https://\x1bx\nx\n"), 0o600) },
		"seen-shares":   func(d string) { os.WriteFile(d+"/"+seenShares, []byte("torn"), 0o600) },
		"a line of it":  func(d string) { os.WriteFile(d+"/"+seenShares, []byte("x\n"), 0o600) },
		"delivery.pub":  func(d string) { os.WriteFile(d+"/"+pubFile, []byte("x\n"), 0o600) },
		"two keys":      func(d string) { os.WriteFile(d+"/"+plainFile, []byte("x\n"), 0o600) },
		"contacts file": func(d string) { os.WriteFile(d+"/"+contactsDir, nil, 0o600) },
	} {
		q := newPerson(t)
		q.must([]string{testPass, testPass}, "init")
		set(q.dir)
		before := q.out.Len()
		if code := q.run(nil, "list"); code != 1 || !strings.Contains(q.out.String()[before:], "thing on record does not read") {
			t.Errorf("%s: exit %d\n%s", name, code, q.out.String()[before:])
		}
	}
}

// TestTakeBackLine holds the printed take-back: with the folder named by
// -dir in a form safe to copy, the command holds it. With a name that is
// not safe, the command leaves it out, and a line says to put it first.
// With no -dir, the command is bare.
func TestTakeBackLine(t *testing.T) {
	for dir, want := range map[string][]string{
		"/made-up/client": {"bean-deliver -dir /made-up/client take-back " + goodHash},
		"/made up/client": {"bean-deliver take-back " + goodHash, "The person puts -dir and the client's folder before take-back, as they named it for this command."},
	} {
		e := &env{dir: dir, named: true}
		if got := e.takeBackLine(address{secret: madeUpSecret}, goodHash); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s: %q", dir, got)
		}
	}
	si := newStandIn(t)
	p := sender(t, si)
	home := t.TempDir()
	os.Rename(p.dir, home+"/.bean-deliver")
	p.dir, p.noDir = home+"/.bean-deliver", true
	t.Setenv("HOME", home)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	if !strings.Contains(p.out.String(), "\n  bean-deliver take-back "+hash+"\n") {
		t.Fatalf("send with no -dir:\n%s", p.out.String())
	}
}

// TestInitNoTerminal holds that init with no terminal makes nothing.
func TestInitNoTerminal(t *testing.T) {
	p := newPerson(t)
	p.noTerm = true
	p.refused("init: nothing was done: this command asks at a terminal", nil, "init")
	if _, err := os.Lstat(p.dir); !os.IsNotExist(err) {
		t.Fatal("init made the folder")
	}
}

// TestOtherOK holds that an OK is read for its own id: an OK of another
// event, on the way, is not the answer, to an EVENT or to the AUTH.
func TestOtherOK(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	si.frames = "ok-other.frames"
	f, _ := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	q, _, out := inbox(t, "auth-other.frames")
	q.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(q.out.String(), "Packages received: 1.") {
		t.Fatalf("receive:\n%s", q.out.String())
	}
}

// TestHostFileLines holds that a host file of three lines does not read.
func TestHostFileLines(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	p.edit(hostFile, func(s string) string { return s + "a third line\n" })
	// Before any prompt, with what was not done.
	p.refused("receive: the host file "+filepath.Join(p.dir, hostFile)+" does not read as two lines, the first the host's name. The person moves it away under another name, then runs bean-deliver host again, at their own terminal. Nothing was fetched\n", nil, "receive", "-out", out)
	// Two lines past 4 KiB do not read either.
	p.edit(hostFile, func(s string) string {
		ls := strings.SplitN(s, "\n", 3)
		return ls[0] + "\n" + ls[1] + strings.Repeat(" ", 5000) + "\n"
	})
	p.refused("receive: the host file "+filepath.Join(p.dir, hostFile)+" does not read as two lines", nil, "receive", "-out", out)
}

// TestOutcomeWords holds that each outcome starts with its fixed word,
// as help and the README say.
func TestOutcomeWords(t *testing.T) {
	si := newStandIn(t)
	p := newPerson(t)
	p.roots = si.roots()
	starts := func(word string, answers []string, args ...string) {
		t.Helper()
		before := p.out.Len()
		p.must(answers, args...)
		if !strings.HasPrefix(p.out.String()[before:], word+": ") {
			t.Fatalf("%v does not start with %s:\n%s", args, word, p.out.String()[before:])
		}
	}
	starts("made", []string{testPass, testPass}, "init")
	starts("host", []string{si.address(), testPass}, "host")
	starts("wrote", nil, "me", "-address", vectorAddr, "-out", p.dir+"/me.contact")
	_, peer := testKey()
	os.WriteFile(p.dir+"/peer.contact", append(contactFile{delivery: peer, address: vectorAddr}.bytes(), '\n'), 0o600)
	before := p.out.Len()
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", p.dir+"/peer.contact")
	if !strings.Contains(p.out.String()[before:], "\npinned: ") {
		t.Fatal("contact add says no pinned")
	}
	starts("list", nil, "list")
}
