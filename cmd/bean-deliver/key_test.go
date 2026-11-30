package main

import (
	"os"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/bech32"
)

// key reads the person's ncryptsec.
func (p *person) key() string {
	b, err := os.ReadFile(p.dir + "/" + keyFile)
	if err != nil {
		p.t.Fatal(err)
	}
	return strings.TrimSuffix(string(b), "\n")
}

func (p *person) writeKey(s string) {
	if err := os.WriteFile(p.dir+"/"+keyFile, []byte(s+"\n"), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// withFactor gives the same string with another work-factor byte.
func withFactor(t *testing.T, s string, n byte) string {
	_, five, err := bech32.DecodeNoLimit(s)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := bech32.ConvertBits(five, 5, 8, false)
	data[1] = n
	five, _ = bech32.ConvertBits(data, 8, 5, true)
	out, err := bech32.Encode("ncryptsec", five)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// cut gives the first n bytes of the string's data, with a good checksum.
func cut(t *testing.T, s string, n int) string {
	_, five, err := bech32.DecodeNoLimit(s)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := bech32.ConvertBits(five, 5, 8, false)
	five, _ = bech32.ConvertBits(data[:n], 8, 5, true)
	out, err := bech32.Encode("ncryptsec", five)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKeyFile(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	good := p.key()
	if f, err := keyForm(good); err != nil || f != cheap {
		t.Fatalf("the key file's form: %d %v", f, err)
	}
	// A cut string is refused before any prompt, and does not panic. The
	// library panics on 1, 2 or 40 bytes with a good checksum.
	for _, n := range []int{1, 2, 11, 40, 80, len(good) - 1} {
		p.writeKey(good[:n])
		p.refused("not an ncryptsec of NIP-49 version 2", nil, "host")
	}
	for _, n := range []int{1, 2, 40, 90} {
		p.writeKey(cut(t, good, n))
		p.refused("not an ncryptsec of NIP-49 version 2", nil, "host")
	}
	// A factor over 20 is refused before any prompt, with the memory it
	// would take. 20 itself passes the form.
	p.writeKey(withFactor(t, good, 21))
	p.refused("work factor 21, which takes 2 GiB", nil, "host")
	if _, err := keyForm(withFactor(t, good, 20)); err != nil {
		t.Fatalf("factor 20 is refused: %v", err)
	}
	// A wrong passphrase opens nothing.
	p.writeKey(good)
	p.refused("the passphrase does not open the delivery key", []string{"wss://127.0.0.1:1/abcdefghijklmnopqrstuvwxyz", "another passphrase"}, "host")
	if _, err := os.Stat(p.dir + "/" + hostFile); err == nil {
		t.Fatal("a wrong passphrase wrote the host file")
	}
	// The right one opens it.
	p.must([]string{"wss://127.0.0.1:1/abcdefghijklmnopqrstuvwxyz", testPass}, "host")
}

func TestInitAsksTwice(t *testing.T) {
	p := newPerson(t)
	p.refused("the two passphrases are not the same", []string{testPass, testPass + "x"}, "init")
	p.refused("the passphrase is empty", []string{""}, "init")
	if _, err := os.Stat(p.dir + "/" + keyFile); err == nil {
		t.Fatal("a refused init wrote a key")
	}
	p.must([]string{testPass, testPass}, "init")
	p.refused("there is a delivery key", nil, "init")
}

func TestWriteFactor(t *testing.T) {
	// The factor that a person's init writes, and the ceiling (3.8).
	if writeFactor != 18 || maxFactor != 20 {
		t.Fatalf("write %d, ceiling %d", writeFactor, maxFactor)
	}
}
