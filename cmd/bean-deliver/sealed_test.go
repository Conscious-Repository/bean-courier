package main

import (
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
