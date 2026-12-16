package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/bech32"
)

// Only the form matters here. These bytes are no reader key.
func testAddress(t *testing.T, prefix string, size int) string {
	t.Helper()
	five, err := bech32.ConvertBits(bytes.Repeat([]byte{0x5a}, size), 8, 5, true)
	if err != nil {
		t.Fatal(err)
	}
	a, err := bech32.Encode(prefix, five)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func hybridAddress(t *testing.T) string {
	return testAddress(t, "age1pq", 1216)
}

func TestAddressKindTakesTwoForms(t *testing.T) {
	if len(vectorAddr) != 62 || addressKind(vectorAddr) != "classical" {
		t.Fatal("the card vector is classical")
	}
	a := hybridAddress(t)
	if len(a) != 1959 || addressKind(a) != "hybrid" || !recipient(a) {
		t.Fatal("the long address is hybrid")
	}
	if recipient(a[:len(a)-1] + flipLast(a)) {
		t.Fatal("took a hybrid address with a wrong checksum")
	}
}

func TestAddressKindRefusesBech32m(t *testing.T) {
	for _, a := range []string{vectorAddr, hybridAddress(t)} {
		hrp, five, err := bech32.DecodeNoLimit(a)
		if err != nil {
			t.Fatal(err)
		}
		m, err := bech32.EncodeM(hrp, five)
		if err != nil || addressKind(m) != "" {
			t.Fatalf("%s in bech32m: %v", hrp, err)
		}
	}
}

func TestAddressKindRefusesUpperCase(t *testing.T) {
	for _, a := range []string{vectorAddr, hybridAddress(t)} {
		if addressKind(strings.ToUpper(a)) != "" {
			t.Fatal("took an upper case address")
		}
	}
}

func TestAddressKindRefusesOtherLengths(t *testing.T) {
	for prefix, sizes := range map[string][]int{
		"age": {31, 33, 1216}, "age1pq": {32, 1215, 1217}, "age1xx": {1216},
	} {
		for _, n := range sizes {
			if addressKind(testAddress(t, prefix, n)) != "" {
				t.Errorf("took %s with %d bytes", prefix, n)
			}
		}
	}
}

func TestContactFileHoldsAHybridAddress(t *testing.T) {
	p := carder(t)
	a := hybridAddress(t)
	_, b := contactOf(t, p, a)
	want := contactFile{delivery: p.pub(), address: a}
	if !bytes.Equal(b, append(want.bytes(), '\n')) {
		t.Fatal("me changed the contact file")
	}
	padded := append(want.bytes(), bytes.Repeat([]byte(" "), 2300-len(want.bytes()))...)
	if c, err := readContact(padded); err != nil || c != want {
		t.Fatalf("2300 characters: %v", err)
	}
	if _, err := readContact(append(padded, ' ')); err == nil {
		t.Fatal("took a contact of 2301 characters")
	}
	bad := a[:len(a)-1] + flipLast(a)
	p.ends(2, "not an age1 address", nil, "me", "-address", bad, "-out", p.dir+"/bad")
	want.address = bad
	if _, err := readContact(want.bytes()); err == nil {
		t.Fatal("took a contact with a wrong checksum")
	}
}

func TestMeRequiresTheWholePublicKey(t *testing.T) {
	p := carder(t)
	p.edit(pubFile, func(s string) string { return strings.TrimSuffix(s, "\n") + "a\n" })
	out := filepath.Join(p.dir, "bad.contact")
	p.refused("is not a public key", nil, "me", "-address", hybridAddress(t), "-out", out)
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("wrote a contact the reader cannot take")
	}
}

func TestPinHoldsAHybridAddress(t *testing.T) {
	a := hybridAddress(t)
	alice, bob := carder(t), carder(t)
	file, _ := contactOf(t, alice, a)
	bob.pinOf("alice", file, aliceWords)
	sk, pk := openWith(t, bob)
	e := &env{dir: bob.dir}
	p, err := openPin(e, sk, pk, "alice")
	if err != nil || p.address != a || p.delivery != alice.pub() || p.words != aliceWords {
		t.Fatalf("the pin did not open as written: %v", err)
	}
	bob.edit(contactsDir+"/alice", func(s string) string { return s[:len(s)-1] + strings.Repeat(" ", 8193-len(s)) + "\n" })
	if err := e.needPin("alice"); err == nil {
		t.Fatal("took a pin past 8 KiB")
	}
}

func TestListShowsTheKind(t *testing.T) {
	bob := carder(t)
	for kind, addr := range map[string]string{"classical": vectorAddr, "hybrid": hybridAddress(t)} {
		file, _ := contactOf(t, carder(t), addr)
		mark := bob.len()
		bob.pinOf(kind, file, aliceWords)
		want := kind + " address " + addr
		if !strings.Contains(since(bob, mark), "and the "+want) {
			t.Errorf("contact add did not show the %s address", kind)
		}
		mark = bob.len()
		bob.must(nil, "list")
		if !strings.Contains(since(bob, mark), ", "+want) {
			t.Errorf("list did not show the %s address", kind)
		}
	}
}

func TestDamagedLongPin(t *testing.T) {
	p := carder(t)
	e := &env{dir: p.dir}
	if err := os.MkdirAll(e.path(contactsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	a := hybridAddress(t)
	for _, bad := range []string{"age1" + strings.Repeat("q", 201), a[:len(a)-1] + flipLast(a)} {
		if err := os.WriteFile(e.path(contactsDir, "peer"), []byte(vectorKey+" "+bad+"\nx\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := e.needPin("peer"); err == nil {
			t.Fatal("a damaged long address passed the check before the prompt")
		}
		p.refused("contact peer: the file does not read", nil, "list")
	}
}

func TestOldPinHasNoInventedKind(t *testing.T) {
	p := carder(t)
	sk, pk := openWith(t, p)
	old := pin{name: "old", delivery: vectorKey, address: "age1" + strings.Repeat("q", 200), at: 1, words: aliceWords}
	e := &env{dir: p.dir}
	if err := writePin(e, sk, pk, old); err != nil {
		t.Fatal(err)
	}
	if got, err := openPin(e, sk, pk, old.name); err != nil || got != old {
		t.Fatal("the old pin no longer opens")
	}
	p.must(nil, "list")
	if !strings.Contains(p.out.String(), "unrecognized address "+old.address) {
		t.Fatal("list must not guess the kind of an old pin")
	}
}

func TestCardCarriesAHybridAddress(t *testing.T) {
	sc := newStandCards(t)
	alice, bob := carder(t, sc), carder(t, sc)
	a := hybridAddress(t)
	alice.must([]string{"publish", testPass}, "card", "publish", "-address", a)
	held := sc.held()
	if len(held) != 1 {
		t.Fatalf("the relay holds %d events", len(held))
	}
	ev, err := readEvent(held[0], true)
	if err != nil || ev.Content != "{\"v\":0,\"address\":\""+a+"\"}" || len(ev.Tags) != 0 {
		t.Fatal("the card changed form")
	}
	_, want := contactOf(t, alice, a)
	out := filepath.Join(t.TempDir(), "found.contact")
	bob.must([]string{alice.pub()[:16]}, "card", "find", "-out", out)
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("card find and me disagree: %v", err)
	}
}

func TestFindNeverMovesAHybridPin(t *testing.T) {
	sc := newStandCards(t)
	alice, bob := carder(t, sc), carder(t, sc)
	file, _ := contactOf(t, alice, hybridAddress(t))
	bob.pinOf("alice", file, aliceWords)
	pin := filepath.Join(bob.dir, contactsDir, "alice")
	before, err := os.ReadFile(pin)
	if err != nil {
		t.Fatal(err)
	}
	alice.must([]string{"publish", testPass}, "card", "publish", "-address", vectorAddr)
	bob.must(nil, "card", "find")
	if !strings.Contains(bob.out.String(), "ANOTHER address than your pin") {
		t.Fatal("find did not flag the change")
	}
	for _, point := range []string{
		"Hybrid bean refuses to seal under a classical permission.",
		"It stays in force until you stop it.",
		"Older builds can still seal to the old address.",
		"Move the old pin to a private folder outside contacts/.",
		"A hybrid permission can still seal to its own address.",
	} {
		if !strings.Contains(bob.out.String(), point) {
			t.Errorf("card find omitted %q", point)
		}
	}
	if after, err := os.ReadFile(pin); err != nil || !bytes.Equal(before, after) {
		t.Fatal("find changed a hybrid pin")
	}
}
