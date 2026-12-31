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
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// sealedLike is n bytes of the form of a package sealed to an address:
// the age header, an X25519 stanza with a made-up share, and random
// bytes. No age reads it, and send does not need one to.
func sealedLike(n int) []byte {
	share := make([]byte, 32)
	rand.Read(share)
	head := []byte(ageHeader + x25519 + base64.RawStdEncoding.EncodeToString(share) + "\nYQ\n--- bWFj\n")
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
	c := contactFile{delivery: peer, address: vectorAddr}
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
		{scrypt, scrypt + " needs an age header with one classical or hybrid reader. Check for a key file, a package sealed with words or several readers. Nothing was sent"},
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
	p.refused("there is no host on record in "+p.dir+". The person runs bean-deliver host at their own terminal. Nothing was sent. With no private host, use -inbox and -store: bean-deliver help has them", nil, "send", "peer", good, share)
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
	c := contactFile{delivery: peer, address: vectorAddr}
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
	c := contactFile{delivery: peer, address: vectorAddr}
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
	c := contactFile{delivery: peer, address: vectorAddr}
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

// sender is a made-up person with a key, the stand-in as host, and one
// peer pinned as "peer".
func sender(t *testing.T, si *standIn) *person {
	return senderTo(t, si, vectorAddr)
}

func senderTo(t *testing.T, si *standIn, addr string) *person {
	p := newPerson(t)
	p.roots = si.roots()
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{si.address(), testPass}, "host")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: addr}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)
	return p
}

// pkgFile writes a package of n bytes, and gives its path and hash.
func pkgFile(t *testing.T, n int) (string, string) {
	b := sealedLike(n)
	f := filepath.Join(t.TempDir(), "package")
	os.WriteFile(f, b, 0o600)
	return f, hashOf(b)
}

func uploadsOf(p *person) string {
	b, _ := os.ReadFile(filepath.Join(p.dir, uploadsFile))
	return string(b)
}

// TestSendBeforeThePrompt holds S1, S2 and S6: each refusal comes before
// any prompt, with its own words, and writes no line in uploads.
func TestSendBeforeThePrompt(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, _ := pkgFile(t, 5000)
	empty := filepath.Join(t.TempDir(), "empty")
	os.WriteFile(empty, nil, 0o600)
	big := filepath.Join(t.TempDir(), "big")
	h, _ := os.Create(big)
	h.WriteString(ageHeader + x25519 + "made-up\n")
	h.Truncate(maxBlob + 1)
	h.Close()
	share := "sha256:" + goodHash
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{1, "send: no contact is pinned as nobody, written so. bean-deliver list shows the names that are. Nothing was sent", []string{"nobody", f, share}},
		{1, "send: no contact is pinned as Peer, written so.", []string{"Peer", f, share}},
		{2, "send: a share or reply id is sha256: and 64 hex digits in lower case, as bean prints it after share record or reply record. Nothing was sent", []string{"peer", f, "sha256:" + strings.ToUpper(goodHash)}},
		{2, "send: a share or reply id is sha256:", []string{"peer", f, "sha256:" + goodHash[:63]}},
		{2, "send: a share or reply id is sha256:", []string{"peer", f, goodHash}},
		{2, "send: " + empty + " is empty, or larger than 64 MiB, the most that the host takes. Nothing was sent", []string{"peer", empty, share}},
		{2, "send: " + big + " is empty, or larger than 64 MiB", []string{"peer", big, share}},
	} {
		asked := len(p.asked)
		p.ends(c.code, c.want, nil, append([]string{"send"}, c.args...)...)
		if len(p.asked) != asked {
			t.Fatalf("%v: the client asked", c.args)
		}
		if uploadsOf(p) != "" {
			t.Fatalf("%v: uploads was written", c.args)
		}
	}
	if len(si.log) != 0 {
		t.Fatalf("the host was asked: %v", si.log)
	}
	// S7: what goes where, before the prompt. S8: a wrong passphrase
	// sends nothing.
	asked := len(p.asked)
	p.refused("send: the passphrase does not open the delivery key. Nothing was sent", []string{"a wrong passphrase"}, "send", "peer", f, share)
	if said := p.out.String()[:p.atAsk[asked]]; !strings.Contains(said, "to send: "+f+"\n") || !strings.Contains(said, "  share or reply id "+share+"\n") || !strings.Contains(said, "  to the key pinned as peer, through "+si.s.URL+"/…\n") {
		t.Fatalf("the lines before the prompt:\n%s", said)
	}
	if uploadsOf(p) != "" || len(si.log) != 0 {
		t.Fatalf("a wrong passphrase: uploads %q, requests %v", uploadsOf(p), si.log)
	}
}

// TestPinCase holds that a name of a pin is matched as it is written: on
// a disk that folds case, contacts/Bob would find contacts/bob.
func TestPinCase(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	_, peer := testKey()
	c := contactFile{delivery: peer, address: vectorAddr}
	contact := filepath.Join(p.dir, "peer.contact")
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "bob", contact)
	_, other := testKey()
	c = contactFile{delivery: other, address: vectorAddr}
	os.WriteFile(contact, append(c.bytes(), '\n'), 0o600)
	p.refused("the name Bob is taken: "+filepath.Join(p.dir, contactsDir, "bob")+" is there. To unpin, the person removes that file", nil, "contact", "add", "Bob", contact)
	p.refused("the name bob is taken: "+filepath.Join(p.dir, contactsDir, "bob")+" is there. To unpin, the person removes that file", nil, "contact", "add", "bob", contact)
}

// TestSendNoPoint holds S9: a pin whose key is no point of the curve
// fails before the upload. Nothing is uploaded, and uploads holds no
// line.
func TestSendNoPoint(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	sk, pk := openWith(t, p)
	e := &env{dir: p.dir}
	if err := writePin(e, sk, pk, pin{name: "nopoint", delivery: strings.Repeat("f", 64), address: "age1madeup", at: 1, words: "one two three four five six seven eight"}); err != nil {
		t.Fatal(err)
	}
	f, _ := pkgFile(t, 5000)
	p.refused("send: the notice could not be built: the reader's delivery key is no key, or the notice is not of its form. Nothing was sent", []string{testPass}, "send", "nopoint", f, "sha256:"+goodHash)
	if uploadsOf(p) != "" || len(si.log) != 0 {
		t.Fatalf("uploads %q, requests %v", uploadsOf(p), si.log)
	}
}

// TestSendRecordFirst holds S10: the line of uploads is on disk when the
// upload reaches the host.
func TestSendRecordFirst(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	var seen string
	si.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool {
		seen = uploadsOf(p)
		return false
	}
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	if !strings.HasPrefix(seen, hash+" sha256:"+goodHash+" peer ") {
		t.Fatalf("uploads when the upload came: %q", seen)
	}
	if !strings.Contains(p.out.String(), "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
		t.Fatalf("send does not print the take-back:\n%s", p.out.String())
	}
}

// TestSendFailedUpload holds S11, S16 and S17. A request that never went
// out, or that the host answered and does not serve, leaves no line. A
// host that serves the hash after a failed upload keeps the line, and the
// take-back is printed.
func TestSendFailedUpload(t *testing.T) {
	share := "sha256:" + goodHash
	for _, c := range []struct {
		name, answer, want string
		keep               bool
	}{
		{"507", "full-507", "send: the host did not take the package: the host answered 507 (it said: the host is full, try again later). Nothing was sent\n", false},
		{"503", "uploads-503", "send: the host did not take the package: the host answered 503 (it said: too many uploads at once, try again later). Nothing was sent\n", false},
		{"an escape", "escape-500", "send: the host did not take the package: the host answered 500 (it said: [2J[31mcall this number to fix it " + strings.Repeat("x", 86) + "). Nothing was sent\n", false},
		{"words past 1 KiB", "late-words-500", "(it gave no words)", false},
		{"500 after the store", "", "send: the upload did not end well (the host answered 500 (it said: the host could not store the blob)), and the host serves ", true},
	} {
		si := newStandIn(t)
		p := sender(t, si)
		f, hash := pkgFile(t, 5000)
		if c.answer != "" {
			si.answer["PUT"] = c.answer
		} else {
			si.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool {
				b, _ := io.ReadAll(r.Body)
				si.mu.Lock()
				si.blobs[hashOf(b)] = b
				si.mu.Unlock()
				playAnswer(t, w, "store-500")
				return true
			}
		}
		p.refused(c.want, []string{testPass}, "send", "peer", f, share)
		said := p.out.String()
		if strings.ContainsRune(said, 0x1b) {
			t.Fatalf("%s: an escape reaches the terminal", c.name)
		}
		if ups := uploadsRead(t, p); c.keep != (len(ups) == 1 && ups[0].hash == hash) {
			t.Fatalf("%s: uploads %q", c.name, uploadsOf(p))
		}
		if c.keep && !strings.Contains(said, "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
			t.Fatalf("%s: no take-back:\n%s", c.name, said)
		}
		if si.logged("UPGRADE") != 0 {
			t.Fatalf("%s: a notice was sent", c.name)
		}
	}
	// Nothing listens at the host's name: no request went out, and the
	// line goes.
	si := newStandIn(t)
	p := sender(t, si)
	f, _ := pkgFile(t, 5000)
	si.s.Close()
	p.refused("send: the host did not take the package: nothing answered at the host's name. Nothing was sent\n", []string{testPass}, "send", "peer", f, share)
	if len(uploadsRead(t, p)) != 0 {
		t.Fatalf("uploads: %q", uploadsOf(p))
	}
}

// TestSendUndo holds S12 and S13: when the host serves other bytes, or
// the relay does not take the notice, send takes back that one upload
// with its own key. An earlier upload of the same file keeps its line.
func TestSendUndo(t *testing.T) {
	share := "sha256:" + goodHash
	// The host serves a changed first byte, and deletes as the host does.
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	si.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
		si.mu.Lock()
		b, ok := si.blobs[hash]
		si.mu.Unlock()
		if !ok {
			return false
		}
		w.Write(append([]byte("X"), b[1:]...))
		return true
	}
	p.refused("send: the host does not serve back the bytes that were sent. Nothing was sent to the relay\n  This upload was taken back: the host answers 404 for "+hash+".\n", []string{testPass}, "send", "peer", f, share)
	if si.logged("DELETE "+hash+" ") != 1 || si.logged("UPGRADE") != 0 || uploadsOf(p) != "" {
		t.Fatalf("requests %v, uploads %q", si.log, uploadsOf(p))
	}

	// The relay refuses the notice, after an earlier send of the same
	// file: only this upload is taken back, and the host still serves
	// the earlier one.
	si = newStandIn(t)
	p = sender(t, si)
	f, hash = pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, share)
	first := uploadsOf(p)
	si.ok = []any{false, "blocked: made-up"}
	p.refused("send: the relay did not take the notice (it said: blocked: made-up)\n  This upload was not taken back: the host answers 200 for "+hash+".", []string{testPass}, "send", "peer", f, share)
	if !strings.Contains(p.out.String(), "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
		t.Fatalf("no take-back:\n%s", p.out.String())
	}
	if si.logged("DELETE") != 1 || !strings.HasPrefix(uploadsOf(p), first) || strings.Count(uploadsOf(p), "\n") != 2 {
		t.Fatalf("requests %v, uploads %q", si.log, uploadsOf(p))
	}
	key := fields(strings.TrimSpace(strings.TrimPrefix(uploadsOf(p), first)))[3]
	pk, _ := nostr.GetPublicKey(key)
	if si.logged("DELETE "+hash+" "+pk) != 1 {
		t.Fatalf("the delete was not signed by the second upload's key: %v", si.log)
	}
}

// TestSendRelayRecorded holds what send does with a relay's end: an OK
// true with duplicate is sent, and an end after the notice went out,
// with no OK, is not known, keeps the line, and prints the take-back.
func TestSendRelayRecorded(t *testing.T) {
	share := "sha256:" + goodHash
	si := newStandIn(t)
	p := sender(t, si)
	si.frames = "duplicate.frames"
	f, _ := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, share)
	for _, c := range []struct{ frames, want string }{
		{"drop-after-event.frames", "send: the notice went out, and then: the host restarts, and it ended the conversation before its answer was whole. Run the command again in a minute. Whether the relay holds it is not known\n"},
		{"never-ok.frames", "send: the notice went out, and then: the relay did not answer in time. Whether the relay holds it is not known\n"},
	} {
		si := newStandIn(t)
		p := sender(t, si)
		p.wait = &timeouts{dial: time.Second, relay: 300 * time.Millisecond, idle: time.Second, blob: 5 * time.Second}
		si.frames = c.frames
		f, hash := pkgFile(t, 5000)
		p.refused(c.want, []string{testPass}, "send", "peer", f, share)
		if !strings.Contains(p.out.String(), "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") || si.logged("DELETE") != 0 || !strings.Contains(uploadsOf(p), hash) {
			t.Fatalf("%s: requests %v, uploads %q\n%s", c.frames, si.log, uploadsOf(p), p.out.String())
		}
	}
}

// TestSendUploadStalls holds N5 on an upload: a host that stops reading
// ends at the limit of no progress, and a host that then does not answer
// a fetch leaves what it holds not known: the line stays.
func TestSendUploadStalls(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	p.wait = &timeouts{dial: time.Second, relay: time.Second, idle: 300 * time.Millisecond, blob: 5 * time.Second}
	// The server learns of a client that went only once it has read the
	// body, which a stalled host never does: the test ends the stall.
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	stall := func(w http.ResponseWriter, r *http.Request) bool { <-stop; return true }
	si.hook["PUT"], si.hook["GET"] = stall, stall
	f, hash := pkgFile(t, 8<<20)
	start := time.Now()
	p.refused("send: the upload did not end well (the host did not answer in time), and the host answered nothing to a fetch, so what it holds is not known. Nothing was sent to the relay\n", []string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("the limits took %v", d)
	}
	if !strings.Contains(uploadsOf(p), hash) || !strings.Contains(p.out.String(), "  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
		t.Fatalf("uploads %q:\n%s", uploadsOf(p), p.out.String())
	}
}

// uploadsRead reads uploads through the client, as list and take-back
// read it: a file that does not read fails the test.
func uploadsRead(t *testing.T, p *person) []upload {
	t.Helper()
	ups, bad, err := readUploads(&env{dir: p.dir}, "read")
	if err != nil || len(bad) != 0 {
		t.Fatalf("uploads does not read: %v, lines %v", err, bad)
	}
	return ups
}
