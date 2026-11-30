package main

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// sealedLike is n bytes of the form of a package sealed to an address:
// the age header, an X25519 stanza with a made-up share, and random
// bytes. No age reads it, and send does not need one to.
func sealedLike(n int) []byte {
	share := make([]byte, 32)
	rand.Read(share)
	head := []byte(ageHeader + x25519 + base64.RawStdEncoding.EncodeToString(share) + "\n")
	b := make([]byte, n)
	copy(b, head)
	rand.Read(b[len(head):])
	return b
}

// TestSendRefusesWhatIsNotSealed holds S3, S4 and S5: each refusal comes
// before the prompt, and before uploads is written.
func TestSendRefusesWhatIsNotSealed(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)

	dir := t.TempDir()
	good := filepath.Join(dir, "good.bean")
	os.WriteFile(good, sealedLike(5000), 0o600)
	link := filepath.Join(dir, "link.bean")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(dir, "readings.txt")
	os.WriteFile(text, []byte("made-up readings: 5.4, 5.6, 5.1\n"), 0o600)
	scrypt := filepath.Join(dir, "words.bean")
	os.WriteFile(scrypt, []byte(ageHeader+"-> scrypt bWFkZS11cCBzYWx0 18\nmade-up body\n"), 0o600)

	share := "sha256:" + goodHash
	for _, c := range []struct{ file, want string }{
		{link, link + " is not a file: a folder, a link or a device is refused. Nothing was sent"},
		{dir, dir + " is not a file: a folder, a link or a device is refused. Nothing was sent"},
		{text, text + " is not a sealed package: it does not start as an age file does. Nothing was sent"},
		{scrypt, scrypt + " is not sealed to an address: it may be a key file with a passphrase, or a package sealed with words. Nothing was sent"},
	} {
		asked := len(p.asked)
		p.ends(2, c.want, nil, "send", "peer", c.file, share)
		if len(p.asked) != asked {
			t.Fatalf("%s: the client asked for the passphrase", c.file)
		}
		if _, err := os.Stat(filepath.Join(p.dir, uploadsFile)); !os.IsNotExist(err) {
			t.Fatalf("%s: uploads was written", c.file)
		}
	}
}
