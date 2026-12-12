package main

import (
	"net"
	"os"
	"strings"
	"testing"
)

const madeUpSecret = "abcdefghijklmnopqrstuvwxyz"

// edit changes one file of the folder.
func (p *person) edit(name string, f func(string) string) {
	p.t.Helper()
	path := p.dir + "/" + name
	b, err := os.ReadFile(path)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(f(string(b))), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func TestSealedHost(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{"https://delivery.example.org/" + madeUpSecret, testPass}, "host")
	b, _ := os.ReadFile(p.dir + "/" + hostFile)
	if strings.Contains(string(b), madeUpSecret) || !strings.HasPrefix(string(b), "https://delivery.example.org\n") {
		t.Fatalf("the host file holds the secret in clear, or no clear name: %q", b)
	}
	if strings.Contains(p.out.String(), madeUpSecret) {
		t.Fatalf("the output holds the secret:\n%s", p.out.String())
	}
	sk, pk := openWith(t, p)
	if a, err := openHost(&env{dir: p.dir}, sk, pk); err != nil || a.blob() != "https://delivery.example.org/"+madeUpSecret || a.relay() != "wss://delivery.example.org/"+madeUpSecret {
		t.Fatalf("the sealed address: %v %v", a, err)
	}
	// A changed clear line is refused: the client dials the sealed name.
	p.edit(hostFile, func(s string) string { return strings.Replace(s, "delivery.example.org", "other.example.org", 1) })
	if _, err := openHost(&env{dir: p.dir}, sk, pk); err == nil || !strings.Contains(err.Error(), "clear line") {
		t.Fatalf("a changed clear line is taken: %v", err)
	}
	// A sealed line of another key does not open.
	osk, opk := testKey()
	s, _ := seal(osk, opk, "https://other.example.org/"+madeUpSecret)
	os.WriteFile(p.dir+"/"+hostFile, []byte("https://other.example.org\n"+s+"\n"), 0o600)
	if _, err := openHost(&env{dir: p.dir}, sk, pk); err == nil {
		t.Fatal("a sealed line of another key is taken")
	}
}

func TestSealedPin(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), '\n'), 0o600)
	words := "one two three four five six seven eight"
	p.must([]string{words, testPass}, "contact", "add", "peer", p.dir+"/peer.contact")
	sk, pk := openWith(t, p)
	e := &env{dir: p.dir}
	got, err := openPin(e, sk, pk, "peer")
	if err != nil || got.delivery != peer || got.words != words {
		t.Fatalf("the pin: %v %v", got, err)
	}
	// A changed clear line is refused.
	_, other := testKey()
	p.edit(contactsDir+"/peer", func(s string) string { return strings.Replace(s, peer, other, 1) })
	if _, err := openPin(e, sk, pk, "peer"); err == nil {
		t.Fatal("a changed clear line of a pin is taken")
	}
	p.edit(contactsDir+"/peer", func(s string) string { return strings.Replace(s, other, peer, 1) })
	if _, err := openPin(e, sk, pk, "peer"); err != nil {
		t.Fatalf("the pin put back: %v", err)
	}
	// A pin moved to another name is refused: the name is sealed.
	os.Rename(p.dir+"/"+contactsDir+"/peer", p.dir+"/"+contactsDir+"/friend")
	if _, err := openPin(e, sk, pk, "friend"); err == nil {
		t.Fatal("a pin under another name is taken")
	}
}

// openWith opens the person's key with the test's passphrase.
func openWith(t *testing.T, p *person) (string, string) {
	e := &env{dir: p.dir, ask: func(string, bool) (string, error) { return testPass, nil }, p: &printer{w: &p.out}}
	sk, pk, err := e.openKey("")
	if err != nil {
		t.Fatal(err)
	}
	return sk, pk
}

// TestHostNameEscape holds that the clear line of the host file, which
// anyone who can write the folder can write, puts no escape into the
// prompt or the output.
func TestHostNameEscape(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	os.WriteFile(p.dir+"/"+hostFile, []byte("https://evil\x1b]0;made-up title\x07\x1b[2J\nx\n"), 0o600)
	p.refused("the host file "+p.dir+"/"+hostFile+" does not read as two lines, the first the host's name.", nil, "receive", "-out", t.TempDir())
	// contact add asks with it there: the prompt says it does not read.
	_, peer := testKey()
	os.WriteFile(p.dir+"/peer.contact", append(contactFile{delivery: peer, address: "age1madeup"}.bytes(), '\n'), 0o600)
	p.refused("the passphrase does not open", []string{"one two three four five six seven eight", "wrong"}, "contact", "add", "peer", p.dir+"/peer.contact")
	for _, s := range append(p.asked, p.out.String()) {
		for _, c := range []byte(s) {
			if c < 0x20 && c != '\n' {
				t.Fatalf("a byte 0x%02x reaches the terminal: %q", c, s)
			}
		}
	}
	if !strings.Contains(p.asked[len(p.asked)-1], "Host unknown, since the host file does not read.") {
		t.Fatalf("the prompt: %q", p.asked[len(p.asked)-1])
	}
	// The base form is still shown.
	os.WriteFile(p.dir+"/"+hostFile, []byte("https://127.0.0.1:8443\nx\n"), 0o600)
	if got := hostName(&env{dir: p.dir}); got != "https://127.0.0.1:8443/…" {
		t.Fatalf("hostName of a base form: %q", got)
	}
}

// TestPinTwice holds that one delivery key has one pin, and that a person
// does not pin their own.
func TestPinTwice(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), '\n'), 0o600)
	words := "one two three four five six seven eight"
	p.must([]string{words, testPass}, "contact", "add", "peer", p.dir+"/peer.contact")
	p.refused("nothing was pinned: that delivery key is pinned already, as peer. To pin it under a new name, the person removes "+p.dir+"/"+contactsDir+"/peer first",
		[]string{words, testPass}, "contact", "add", "friend", p.dir+"/peer.contact")
	p.must(nil, "me", "-address", "age1madeupown", "-out", p.dir+"/own.contact")
	// The person's own key is refused before any prompt.
	asked := len(p.asked)
	p.refused("nothing was pinned: that is your own delivery key", nil, "contact", "add", "self", p.dir+"/own.contact")
	if len(p.asked) != asked {
		t.Fatal("the client asked before it refused the person's own key")
	}
	for _, name := range []string{"friend", "self"} {
		if _, err := os.Lstat(p.dir + "/" + contactsDir + "/" + name); !os.IsNotExist(err) {
			t.Errorf("%s was pinned", name)
		}
	}
}

// TestHostOnce holds that host writes over no host on record: a second
// run asks nothing, and leaves the file as it was.
func TestHostOnce(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{"https://delivery.example.org/" + madeUpSecret, testPass}, "host")
	file := p.dir + "/" + hostFile
	was, _ := os.ReadFile(file)
	asked := len(p.asked)
	p.refused("there is a host on record in "+file+". To replace it, the person moves that file away under another name, then runs bean-deliver host again, at their own terminal. Nothing was changed", nil, "host")
	if len(p.asked) != asked {
		t.Fatal("a second host asked")
	}
	if now, _ := os.ReadFile(file); string(now) != string(was) {
		t.Fatal("a second host changed the file")
	}
}

// TestContactWords holds the form of the identity words, and a contacts
// that is not a folder.
func TestContactWords(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), '\n'), 0o600)
	for _, w := range []string{"one two three four five six seven", "one two three Four five six seven eight"} {
		p.refused("nothing was pinned: the identity words are eight words in lower case", []string{w}, "contact", "add", "peer", p.dir+"/peer.contact")
		if _, err := os.Lstat(p.dir + "/" + contactsDir + "/peer"); !os.IsNotExist(err) {
			t.Fatalf("%q: a pin was written", w)
		}
	}
	os.WriteFile(p.dir+"/"+contactsDir, []byte("made-up\n"), 0o600)
	p.refused("the folder "+p.dir+"/"+contactsDir+" could not be read as a folder of pins", nil, "contact", "add", "peer", p.dir+"/peer.contact")
}

// TestContactLineEnds holds that a contact file saved with CRLF, or with
// blank lines after it, is still a contact file.
func TestContactLineEnds(t *testing.T) {
	for name, end := range map[string]string{"CRLF": "\r\n", "blank lines": "\n\n\r\n\n"} {
		p := newPerson(t)
		p.must([]string{testPass, testPass}, "init")
		_, peer := testKey()
		c := contactFile{delivery: peer, address: "age1madeup"}
		os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), end...), 0o600)
		if code := p.run([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", p.dir+"/peer.contact"); code != 0 {
			t.Fatalf("%s: exit %d\n%s", name, code, p.out.String())
		}
	}
}

// TestPinsSkipOtherNames holds that a file in contacts whose name is not
// of the form of a name is skipped, and receive goes on past the pins.
func TestPinsSkipOtherNames(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", p.dir+"/peer.contact")
	os.WriteFile(p.dir+"/"+contactsDir+"/.DS_Store", []byte("made-up\n"), 0o600)
	// A host on loopback where nothing listens: receive ends at the dial,
	// which comes after the pins.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	p.must([]string{"https://" + addr + "/" + madeUpSecret, testPass}, "host")
	p.refused("nothing answered at the host's name. Nothing was fetched", []string{testPass}, "receive", "-out", t.TempDir())
}

// TestMeAddress holds that an address with a quote is refused, and no
// file is written.
func TestMeAddress(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	out := p.dir + "/me.contact"
	p.ends(2, "the address is not an age1 address of bean", nil, "me", "-address", `age1madeup","x":"y`, "-out", out)
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("a contact file was written")
	}
}

// TestClean holds that the secret never shows: a line and a prompt that
// hold it show … in its place.
func TestClean(t *testing.T) {
	var out strings.Builder
	var prompt string
	e := &env{p: &printer{w: &out, secret: madeUpSecret}, ask: func(s string, _ bool) (string, error) { prompt = s; return "", nil }}
	e.p.line("the address %s", "https://delivery.example.org/"+madeUpSecret)
	e.askFor("Host https://delivery.example.org/"+madeUpSecret+". Type it:", true)
	if strings.Contains(out.String()+prompt, madeUpSecret) || !strings.Contains(out.String(), "example.org/…") || !strings.Contains(prompt, "example.org/…") {
		t.Fatalf("the line %q, the prompt %q", out.String(), prompt)
	}
}
