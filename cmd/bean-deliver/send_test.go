package main

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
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
		{link, link + " is not a file: a folder, a link or a device is refused. Name the file itself. Nothing was sent"},
		{dir, dir + " is not a file: a folder, a link or a device is refused. Name the file itself. Nothing was sent"},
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
	// A good package with no host on record: the words, before any prompt.
	asked := len(p.asked)
	p.refused("there is no host on record in "+p.dir+". Run bean-deliver host. Nothing was sent", nil, "send", "peer", good, share)
	if len(p.asked) != asked {
		t.Fatal("the client asked for the passphrase with no host on record")
	}
}

// TestNameEscape holds that a name of a file brings no escape, no new
// line and no format rune to the terminal: the printer shows each with ?.
func TestNameEscape(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"https://delivery.example.org/" + madeUpSecret, testPass}, "host")
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)
	file := filepath.Join(t.TempDir(), "x\x1b[2J\nFAKE LINE‮x")
	if err := os.WriteFile(file, []byte("made-up readings\n"), 0o600); err != nil {
		t.Skip("this system takes no such name:", err)
	}
	before := p.out.Len()
	p.ends(2, "?[2J?FAKE LINE?x is not a sealed package", nil, "send", "peer", file, "sha256:"+goodHash)
	got := p.out.String()[before:]
	if strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") || strings.ContainsRune(got, '‮') {
		t.Fatalf("the output: %q", got)
	}
	for _, b := range []byte(got[:len(got)-1]) {
		if b < 0x20 {
			t.Fatalf("a byte 0x%02x reaches the terminal: %q", b, got)
		}
	}
	// A sealed file of that name reaches the line before the prompt. A
	// passphrase that does not open the key ends it.
	os.WriteFile(file, sealedLike(5000), 0o600)
	before = p.out.Len()
	p.refused("to send: "+filepath.Dir(file)+"/x?[2J?FAKE LINE?x\n", []string{"a wrong passphrase"}, "send", "peer", file, "sha256:"+goodHash)
	// A folder of that name reaches each prompt.
	q := newPerson(t)
	q.dir = t.TempDir() + "/c\x1b[2J\nd"
	q.must([]string{testPass, testPass}, "init")
	for _, s := range append(q.asked, p.out.String()[before:], q.out.String()) {
		for _, b := range []byte(strings.ReplaceAll(s, "\n", "")) {
			if b < 0x20 {
				t.Fatalf("a byte 0x%02x reaches the terminal: %q", b, s)
			}
		}
	}
	if !strings.Contains(q.asked[0], "/c?[2J?d.") || !strings.Contains(q.out.String(), "/c?[2J?d, sealed") {
		t.Fatalf("the prompt or the output: %q\n%s", q.asked[0], q.out.String())
	}
	// safe, for each kind of rune.
	if s := safe("a\tb\x7fc‮d\xffe é"); s != "a?b?c?d?e é" {
		t.Fatalf("safe: %q", s)
	}
}

// TestReadBack holds that send compares the bytes that the host serves
// back, and sends no notice when they differ. The line of uploads is
// written before the upload, so it is there although the send failed.
func TestReadBack(t *testing.T) {
	var upgrades atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Upgrade") != "":
			upgrades.Add(1)
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodPut:
			io.Copy(io.Discard, r.Body)
		default:
			w.Write(sealedLike(5000))
		}
	}))
	defer s.Close()
	p := newPerson(t)
	p.roots = x509.NewCertPool()
	p.roots.AddCert(s.Certificate())
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{s.URL + "/" + madeUpSecret, testPass}, "host")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)

	pkg := sealedLike(5000)
	file := filepath.Join(t.TempDir(), "package")
	os.WriteFile(file, pkg, 0o600)
	share := "sha256:" + goodHash
	p.refused("the host does not serve back the bytes that were sent. Nothing was sent to the relay", []string{testPass}, "send", "peer", file, share)
	if upgrades.Load() != 0 {
		t.Fatalf("send dialed the relay: %d requests", upgrades.Load())
	}
	ups, _ := os.ReadFile(filepath.Join(p.dir, uploadsFile))
	if !strings.HasPrefix(string(ups), hashOf(pkg)+" "+share+" peer ") {
		t.Fatalf("uploads: %q", ups)
	}
}

// TestRelayRefuses holds that an OK false from the relay is a failure:
// send ends with exit 1, and says no sent line. One made-up host takes
// the upload, serves it back, and answers the notice as a relay.
func TestRelayRefuses(t *testing.T) {
	var mu sync.Mutex
	var stored []byte
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Upgrade") != "":
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer ws.CloseNow()
			_, b, err := ws.Read(r.Context())
			if err != nil {
				return
			}
			var m []json.RawMessage
			var ev struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(b, &m) != nil || len(m) != 2 || json.Unmarshal(m[1], &ev) != nil {
				return
			}
			ok, _ := json.Marshal([]any{"OK", ev.ID, false, "blocked"})
			ws.Write(r.Context(), websocket.MessageText, ok)
			ws.Read(r.Context()) // until the client closes
		case r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			stored = b
			mu.Unlock()
		default:
			mu.Lock()
			w.Write(stored)
			mu.Unlock()
		}
	}))
	defer s.Close()
	p := newPerson(t)
	p.roots = x509.NewCertPool()
	p.roots.AddCert(s.Certificate())
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{s.URL + "/" + madeUpSecret, testPass}, "host")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: "age1madeup"}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)
	file := filepath.Join(t.TempDir(), "package")
	os.WriteFile(file, sealedLike(5000), 0o600)
	p.refused("the relay did not take the notice (it said: blocked)", []string{testPass}, "send", "peer", file, "sha256:"+goodHash)
	if strings.Contains(p.out.String(), "sent:") {
		t.Fatalf("send says sent:\n%s", p.out.String())
	}
}
