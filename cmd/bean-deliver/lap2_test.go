package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/nbd-wtf/go-nostr"
)

// TestClasses holds R30: each class of refusal has its count, nothing of
// a refused notice is printed, and receive exits 1. A wrap whose id holds
// goes on seen-wraps when its class is an end, and stays off when the
// next run could end it otherwise.
func TestClasses(t *testing.T) {
	si := newStandIn(t)
	p := recordedReader(t, si)
	rpk, _ := nostr.GetPublicKey(readerSK)
	spk, _ := nostr.GetPublicKey(senderSK)
	_, other := testKey()
	stranger, _ := testKey()
	clock := recordedAt + 3600
	e := strconv.FormatInt(expiration(time.Unix(recordedAt, 0)), 10)
	good := func() hand {
		return hand{
			rumorKind: noticeKind, rumorKey: spk, rumorTags: nostr.Tags{},
			sealKind: nostr.KindSeal, sealTags: nostr.Tags{{"expiration", e}}, sealSigner: senderSK,
			wrapKind: nostr.KindGiftWrap, wrapTags: nostr.Tags{{"p", rpk}, {"expiration", e}},
		}
	}
	past := strconv.Itoa(clock - 1)
	ends := map[string]bool{}
	for _, c := range []struct {
		name string
		h    func(*hand)
		from string
		end  bool
	}{
		{"wrap of kind 1", func(h *hand) { h.wrapKind = 1 }, senderSK, false},
		{"seal with no tag", func(h *hand) { h.sealTags = nostr.Tags{} }, senderSK, true},
		{"to another key", func(h *hand) { h.wrapTags = nostr.Tags{{"p", other}, {"expiration", e}} }, senderSK, false},
		{"sealed to another key", func(h *hand) { h.sealTo = other }, senderSK, true},
		{"forged", func(h *hand) { h.rumorKey = other }, senderSK, true},
		{"a stranger", func(h *hand) { h.rumorKey, _ = nostr.GetPublicKey(stranger) }, stranger, false},
		{"expired", func(h *hand) {
			h.wrapTags = nostr.Tags{{"p", rpk}, {"expiration", past}}
			h.sealTags = nostr.Tags{{"expiration", past}}
		}, senderSK, false},
	} {
		h := good()
		c.h(&h)
		if c.from == stranger {
			h.sealSigner = stranger
		}
		raw := h.build(t, c.from, readerSK)
		si.wraps = append(si.wraps, raw)
		var w struct {
			ID string `json:"id"`
		}
		json.Unmarshal(raw, &w)
		ends[w.ID] = c.end
	}
	out := t.TempDir()
	p.refused("receive: 7 of 7 notices were refused or not fetched\n", []string{testPass}, "receive", "-out", out)
	said := p.out.String()
	for _, want := range []string{
		"  2 not well formed\n", "  1 expired, by this machine's clock\n", "  1 not for this delivery key\n",
		"  1 do not open with this delivery key\n", "  1 forged: the seal's signer is not the key that the notice names\n",
		"  1 from a key that is not pinned, and the next run looks again\n",
	} {
		if !strings.Contains(said, want) {
			t.Fatalf("receive does not say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, goodHash) || si.logged("GET") != 0 {
		t.Fatalf("a refused notice was shown or fetched:\n%s", said)
	}
	seen, _ := os.ReadFile(filepath.Join(p.dir, seenWraps))
	if strings.Count(string(seen), "\n") != 3 {
		t.Fatalf("seen-wraps: %q", seen)
	}
	for id, end := range ends {
		if strings.Contains(string(seen), id) != end {
			t.Errorf("the wrap %s on seen-wraps: %v, want %v", id[:8], !end, end)
		}
	}
}

// TestSeenWrapsEnd holds 3.2: a line of seen-wraps goes at its
// expiration, or 8 days after it was added. A line of another form goes
// too. A file past 16 MiB stops receive before the prompt.
func TestSeenWrapsEnd(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	now := time.Now().Unix()
	day := int64(24 * 3600)
	id := func(c byte) string { return strings.Repeat(string(c), 64) }
	lines := []string{
		id('a') + " " + strconv.FormatInt(now+day, 10) + " " + strconv.FormatInt(now-day, 10),   // stays
		id('b') + " " + strconv.FormatInt(now-1, 10) + " " + strconv.FormatInt(now-day, 10),     // expired
		id('c') + " " + strconv.FormatInt(now+day, 10) + " " + strconv.FormatInt(now-8*day, 10), // 8 days
		"a line of another form",
	}
	os.WriteFile(filepath.Join(p.dir, seenWraps), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	e := &env{dir: p.dir}
	m, err := e.seenWraps(lines, time.Unix(now, 0), true)
	if err != nil || len(m) != 1 || !m[id('a')] {
		t.Fatalf("seen-wraps: %v %v", m, err)
	}
	if b, _ := os.ReadFile(filepath.Join(p.dir, seenWraps)); string(b) != lines[0]+"\n" {
		t.Fatalf("seen-wraps after the prune: %q", b)
	}
	big, _ := os.Create(filepath.Join(p.dir, seenWraps))
	big.Truncate(maxList + 1)
	big.Close()
	asked := len(p.asked)
	p.refused("receive: "+filepath.Join(p.dir, seenWraps)+" is past 16 MiB, which no run of this client writes. The person moves it away, and runs the command again. Nothing was fetched", nil, "receive", "-out", t.TempDir())
	if len(p.asked) != asked {
		t.Fatal("receive asked")
	}
}

// TestNoWrite holds R29: a folder with no write leaves the notice off
// the list, and a later run writes it.
func TestNoWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any folder")
	}
	p, _, out := inbox(t, "two.frames")
	os.Chmod(out, 0o500)
	p.refused("receive: 2 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "  2 could not be written in the out folder, and the next run tries again\n") {
		t.Fatalf("a folder with no write:\n%s", p.out.String())
	}
	if _, err := os.Stat(filepath.Join(p.dir, seenWraps)); !os.IsNotExist(err) {
		t.Fatal("a notice was used up")
	}
	os.Chmod(out, 0o700)
	p.must([]string{testPass}, "receive", "-out", out)
}

// TestNoHardLinks holds the write in a folder that takes no hard link: a
// new file of that name, over no file.
func TestNoHardLinks(t *testing.T) {
	hardLink = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EPERM} }
	defer func() { hardLink = os.Link }()
	p, _, out := inbox(t, "two.frames")
	p.must([]string{testPass}, "receive", "-out", out)
	a := recording(t, "a")
	if b, _ := os.ReadFile(filepath.Join(out, a.hash+".bean")); string(b) != string(a.body) {
		t.Fatal("no file was written")
	}
	if ls, _ := os.ReadDir(out); len(ls) != 2 {
		t.Fatalf("the folder holds %d files", len(ls))
	}
	// Over no file: a name that is taken stays as it was.
	f := filepath.Join(t.TempDir(), goodHash+".bean")
	os.WriteFile(f, []byte("there"), 0o600)
	if err := writeLinked(f, []byte("other")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("a name that is taken: %v", err)
	}
	if b, _ := os.ReadFile(f); string(b) != "there" {
		t.Fatal("a file was written over")
	}
}

// TestKeyChecks holds the guards of the key file: the version byte, the
// public half against delivery.pub, two keys in one folder, and a public
// half that a stop of init left.
func TestKeyChecks(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	good := p.key()
	p.writeKey(withByte(t, good, 0, 1))
	p.refused("not an ncryptsec of NIP-49 version 2", nil, "host")
	p.writeKey(good)
	pub, _ := os.ReadFile(p.dir + "/" + pubFile)
	_, other := testKey()
	os.WriteFile(p.dir+"/"+pubFile, []byte(other+"\n"), 0o600)
	p.refused("the delivery key does not match delivery.pub. The person writes delivery.pub again from the key, as the client's README says under delivery.pub. Nothing was stored", []string{"wss://127.0.0.1:1/" + madeUpSecret, testPass}, "host")
	os.WriteFile(p.dir+"/"+pubFile, pub, 0o600)
	os.WriteFile(p.dir+"/"+plainFile, []byte("nsec1made-up\n"), 0o600)
	p.refused("there are two delivery keys in "+p.dir, nil, "host")

	// A stop between the two files of init: a public half and no key.
	q := newPerson(t)
	os.MkdirAll(q.dir, 0o700)
	os.WriteFile(q.dir+"/"+pubFile, pub, 0o600)
	q.refused("init: there is a delivery.pub in "+q.dir+" with no key: a stop of an earlier init may have left it. The person moves it away, then runs bean-deliver init again, at their own terminal", nil, "init")

	// A key file that is not written: the public half goes again, and the
	// next init runs.
	writeKey = func(string, []byte) error { return errors.New("made-up") }
	r := newPerson(t)
	r.refused("init: no key was made: "+r.dir+"/"+keyFile+" could not be written", []string{testPass, testPass}, "init")
	writeKey = writeNew
	if _, err := os.Lstat(r.dir + "/" + pubFile); !os.IsNotExist(err) {
		t.Fatal("a public half with no key stays")
	}
	r.must([]string{testPass, testPass}, "init")
}

// withByte gives the same string with one byte of its data changed.
func withByte(t *testing.T, s string, i int, v byte) string {
	_, five, err := bech32.DecodeNoLimit(s)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := bech32.ConvertBits(five, 5, 8, false)
	data[i] = v
	five, _ = bech32.ConvertBits(data, 8, 5, true)
	out, err := bech32.Encode("ncryptsec", five)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestPinFields holds the five fields of a sealed pin: a pin of four is
// refused, and does not stop the program.
func TestPinFields(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	sk, pk := openWith(t, p)
	_, peer := testKey()
	s, _ := seal(sk, pk, "peer "+peer+" age1madeup 1700000000")
	os.MkdirAll(p.dir+"/"+contactsDir, 0o700)
	os.WriteFile(p.dir+"/"+contactsDir+"/peer", []byte(peer+" age1madeup\n"+s+"\n"), 0o600)
	if _, err := openPin(&env{dir: p.dir}, sk, pk, "peer"); err == nil {
		t.Fatal("a pin of four fields is taken")
	}
}

// TestPlain holds init -plain (3.8): the person types the word plain at
// a terminal. Then send, receive and take-back ask nothing, the host and
// each pin are plain lines, and list says which key the folder holds.
func TestPlain(t *testing.T) {
	q := newPerson(t)
	q.refused("init: no key was made: the word typed was not plain", []string{"yes"}, "init", "-plain")
	if _, err := os.Lstat(q.dir + "/" + plainFile); !os.IsNotExist(err) {
		t.Fatal("a key was made")
	}

	si := newStandIn(t)
	p := newPerson(t)
	p.roots = si.roots()
	p.must([]string{"plain"}, "init", "-plain")
	b, _ := os.ReadFile(p.dir + "/" + plainFile)
	if _, err := plainKey(strings.TrimSpace(string(b))); err != nil {
		t.Fatalf("the plain key: %q %v", b, err)
	}
	p.must([]string{si.address()}, "host")
	if h, _ := os.ReadFile(p.dir + "/" + hostFile); string(h) != si.s.URL+"\n"+si.address()+"\n" {
		t.Fatalf("the plain host file: %q", h)
	}
	_, peer := testKey()
	c := contactFile{delivery: peer, address: vectorAddr}
	os.WriteFile(p.dir+"/peer.contact", append(c.bytes(), '\n'), 0o600)
	p.must([]string{"one two three four five six seven eight"}, "contact", "add", "peer", p.dir+"/peer.contact")
	f, hash := pkgFile(t, 5000)
	p.must(nil, "send", "peer", f, "sha256:"+goodHash)
	p.must(nil, "take-back", hash)
	p.must(nil, "list")
	if !strings.Contains(p.out.String(), "  key: with no passphrase, in delivery.nsec. An assistant may run send, receive and take-back, when the person asked for that act and named the file and the contact.\n") {
		t.Fatalf("list:\n%s", p.out.String())
	}
	// A sealed host file does not open as a plain one.
	sk, pk := testKey()
	sealed, _ := seal(sk, pk, si.address())
	os.WriteFile(p.dir+"/"+hostFile, []byte(si.s.URL+"\n"+sealed+"\n"), 0o600)
	p.refused("the clear line of the host file says another thing than its sealed line", nil, "receive", "-out", t.TempDir())
}

// TestList holds that list asks nothing, shows the names, the uploads
// and their time left, and no key of an upload, and the build.
func TestList(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	key := fields(strings.TrimSpace(uploadsOf(p)))[3]
	before, asked := p.out.Len(), len(p.asked)
	p.must(nil, "list")
	said := p.out.String()[before:]
	for _, want := range []string{
		"  key: with a passphrase, in delivery.ncryptsec.",
		"  host: " + si.s.URL + "/…\n",
		"  contact peer: delivery key ",
		"  upload " + hash + ": share or reply sha256:" + goodHash + ", to peer, through " + si.s.URL + "/…, at ",
		"If the host holds it, by its stated rule of 7 days it deletes it in about 168 hours. The host was not asked\n",
		"  build: ",
	} {
		if !strings.Contains(said, want) {
			t.Fatalf("list does not say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, key) || len(p.asked) != asked {
		t.Fatalf("list shows a key of an upload, or asks:\n%s", said)
	}
}

// TestUse holds the words of use: -dir after the command, and help.
func TestUse(t *testing.T) {
	p := newPerson(t)
	p.ends(2, "list: -dir goes before the command: bean-deliver -dir <folder> list ...", nil, "list", "-dir", "x")
	p.must(nil, "help")
	for _, want := range []string{"Never ask for, type or keep a passphrase", "With a key with no passphrase, you may also run send, receive and take-back.", "Run one only when the person asked for that act, and named the file and the contact.", "never pass -key to bean"} {
		if !strings.Contains(p.out.String(), want) {
			t.Fatalf("help does not say %q", want)
		}
	}
	p.ends(2, "-dir names the client's folder, and goes before the command.", nil, "nothing")
}
