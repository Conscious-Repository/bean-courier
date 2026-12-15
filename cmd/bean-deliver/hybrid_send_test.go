package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The first part is an age v1.3.2 header over made-up text. Bytes after
// the header are opaque to the courier, even if they look like a stanza.
func hybridPackage(t *testing.T) []byte {
	t.Helper()
	header, err := os.ReadFile("testdata/hybrid.header")
	if err != nil {
		t.Fatal(err)
	}
	return append(header, []byte("test body\n-> X25519 not a reader\n")...)
}

func packagePath(t *testing.T, b []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "out.bean")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSendTakesEitherStanza(t *testing.T) {
	for _, tc := range []struct {
		kind, address string
		body          []byte
	}{
		{"hybrid", hybridAddress(t), hybridPackage(t)},
		{"classical", vectorAddr, sealedLike(5000)},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			si := newStandIn(t)
			p := senderTo(t, si, tc.address)
			file := packagePath(t, tc.body)
			_, kind, err := readPackage(file)
			if err != nil || kind != tc.kind {
				t.Fatalf("read %q: %v", kind, err)
			}
			p.must([]string{testPass}, "send", "peer", file, "sha256:"+goodHash)
			if si.logged("PUT") != 1 || si.logged("UPGRADE") != 1 || !strings.Contains(uploadsOf(p), hashOf(tc.body)) {
				t.Fatal("the package and notice did not reach the host as written")
			}
		})
	}
}

func TestSendRefusesTwoStanzas(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	hybrid := hybridPackage(t)
	end := bytes.Index(hybrid, []byte("\n--- "))
	for _, other := range []string{"-> X25519 x", "-> mlkem768x25519 y", "-> scrypt z 18", "-> other", "->"} {
		b := string(hybrid[:end]) + "\n" + other + "\nYQ" + string(hybrid[end:])
		p.ends(2, "one classical or hybrid reader", nil, "send", "peer", packagePath(t, []byte(b)), "sha256:"+goodHash)
	}
	if si.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("a refused package reached the host or uploads")
	}
}

func TestSendBoundsTheHeader(t *testing.T) {
	start, end := ageHeader+"-> X25519 x\n", "\n--- mac\n"
	atLimit := start + strings.Repeat("a", 4096-len(start)-len(end)) + end
	if _, kind, err := readPackage(packagePath(t, []byte(atLimit+"payload"))); err != nil || kind != "classical" {
		t.Fatalf("a header of 4096 bytes: %v", err)
	}
	for name, s := range map[string]string{
		"bad footer before another": start + "YQ\n---\n--- mac\n",
		"past the limit":            start + "a" + atLimit[len(start):],
		"no end":                    start + "YQ\n",
		"carriage return":           start + "YQ\r" + end,
		"no reader":                 ageHeader + "--- mac\n",
		"unknown":                   ageHeader + "-> other key\nYQ" + end,
		"words":                     ageHeader + "-> scrypt salt 18\nYQ" + end,
		"empty argument":            ageHeader + "-> mlkem768x25519 \nYQ" + end,
		"cut footer":                start + "YQ\n--- \n",
	} {
		if _, _, err := readPackage(packagePath(t, []byte(s))); err == nil {
			t.Errorf("took %s", name)
		}
	}
}

func TestSendRefusesAClassicalPackageForAHybridPin(t *testing.T) {
	si := newStandIn(t)
	a := hybridAddress(t)
	p := senderTo(t, si, a)
	file, _ := pkgFile(t, 5000)
	want := "nothing was sent: your pin for peer holds a new address, and this package is sealed the old way. Seal it again to the new address. If peer truly went back to an old address, remove the pin, and pin again with the words by voice."
	p.refused(want, []string{testPass}, "send", "peer", file, "sha256:"+goodHash)

	// The clear line cannot overrule the sealed one.
	p.edit(contactsDir+"/peer", func(s string) string { return strings.Replace(s, a, vectorAddr, 1) })
	p.refused("its sealed line does not open, or its clear line says another thing", []string{testPass}, "send", "peer", file, "sha256:"+goodHash)
	if _, err := os.Stat(filepath.Join(p.dir, uploadsFile)); !os.IsNotExist(err) || si.logged("") != 0 {
		t.Fatal("a refused send wrote uploads or contacted the host")
	}
}

func TestSendToAClassicalPinIsAsBefore(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	// A peer can upgrade their reader before we move their pin.
	for _, body := range [][]byte{sealedLike(5000), hybridPackage(t)} {
		p.must([]string{testPass}, "send", "peer", packagePath(t, body), "sha256:"+goodHash)
		if !strings.Contains(uploadsOf(p), hashOf(body)) {
			t.Fatal("the upload was not recorded")
		}
	}
	if si.logged("PUT") != 2 || si.logged("UPGRADE") != 2 {
		t.Fatal("a classical pin stopped a delivery")
	}
}
