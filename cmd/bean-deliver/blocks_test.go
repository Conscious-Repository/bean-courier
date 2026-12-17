package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBlockCommands(t *testing.T) {
	p := newPerson(t)
	p.must([]string{"plain"}, "init", "-plain")
	_, a := testKey()
	_, b := testKey()
	if a > b {
		a, b = b, a
	}
	path := filepath.Join(p.dir, blocksFile)
	for _, args := range [][]string{{"block"}, {"block", "bad"}, {"block", "add", a}, {"block", "remove", a}, {"block", "list", a}} {
		p.ends(2, "", nil, args...)
	}
	for _, bad := range []string{"", a[:16], strings.ToUpper(a), " " + a, strings.Repeat("f", 64), "peer"} {
		p.ends(2, "full delivery public key", []string{bad}, "block", "add")
	}
	p.noTerm = true
	p.refused("terminal", nil, "block", "add")
	p.noTerm = false
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("invalid command created a block list")
	}
	p.must([]string{b}, "block", "add")
	p.must([]string{a}, "block", "add")
	mark := p.len()
	p.must(nil, "block", "list")
	if since(p, mark) != a+"\n"+b+"\n" {
		t.Fatal("expected full keys alone, in order")
	}
	mark = p.len()
	p.must(nil, "list")
	if strings.Contains(since(p, mark), a) {
		t.Fatal("inventory revealed a block")
	}
	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte(a)) {
		t.Fatal("missing seal in plain mode")
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal("block list mode")
	}
	p.refused("already blocked", []string{a}, "block", "add")
	p.noTerm = true
	p.refused("terminal", nil, "block", "remove")
	p.noTerm = false
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("rewrote blocks without a choice")
	}
	p.must([]string{a}, "block", "remove")
	if !strings.Contains(p.asked[len(p.asked)-1], "pending packages") {
		t.Fatal("missing unblock warning at the terminal")
	}
	p.refused("not blocked", []string{a}, "block", "remove")
	mark = p.len()
	p.must(nil, "block", "list")
	if since(p, mark) != b+"\n" {
		t.Fatal("removed another key")
	}
	p.must([]string{b}, "block", "remove")
	mark = p.len()
	p.must(nil, "block", "list")
	if since(p, mark) != "" {
		t.Fatal("empty set did not reopen")
	}
}

func TestBlockFile(t *testing.T) {
	host := newStandIn(t)
	p := storePeer(t, host)
	sk, pk := openWith(t, p)
	_, a := testKey()
	_, b := testKey()
	if a > b {
		a, b = b, a
	}
	path := filepath.Join(p.dir, blocksFile)
	old := filepath.Join(p.dir, seenWraps)
	if err := os.WriteFile(old, []byte("old line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sealed := func(s string) string {
		line, err := seal(sk, pk, s)
		if err != nil {
			t.Fatal(err)
		}
		return line + "\n"
	}
	good := sealed("blocks-v1 " + a)
	// Damage or an unreadable policy must stop both paths. Even a
	// malformed old receipt must stay in place on failure.
	bad := []string{"", "\n", strings.TrimSuffix(good, "\n"), good + good, good[:4] + "\r" + good[4:],
		good[:32] + flip(good[:33])[32:] + good[33:],
		sealed("blocks-v2 " + a), sealed("blocks-v1 "), sealed("blocks-v1 " + a + " " + a),
		sealed("blocks-v1 " + b + " " + a), sealed("blocks-v1 " + strings.Repeat("f", 64)),
		sealed("blocks-v1 " + strings.ToUpper(a)), sealed("blocks-v1 " + a[:32]),
		"blocks-v1 " + a + "\n", strings.Repeat("0", maxBlocksFile) + "\n"}
	pass := []string{testPass}
	check := func() {
		t.Helper()
		p.refused("cannot read the block list", pass, "requests")
		p.refused("cannot read the block list", pass, "receive", "-out", t.TempDir())
		p.refused("cannot read the block list", pass, "block", "add")
	}
	for i, s := range bad {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		check()
		if data, _ := os.ReadFile(path); string(data) != s {
			t.Fatalf("replaced damaged list %d", i)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.WriteFile(target, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	check()
	if data, _ := os.ReadFile(old); string(data) != "old line\n" || host.logged("") != 0 {
		t.Fatal("block check came after relay or prune")
	}
}

func TestBlockCapacity(t *testing.T) {
	keys := make([]string, maxBlocks)
	for i := range keys {
		_, keys[i] = testKey()
	}
	slices.Sort(keys)
	_, extra := testKey()
	for _, plain := range []bool{true, false} {
		p := newPerson(t)
		var pass []string
		if plain {
			p.must([]string{"plain"}, "init", "-plain")
		} else {
			p.must([]string{testPass, testPass}, "init")
			pass = []string{testPass}
		}
		sk, pk := openWith(t, p)
		d, err := os.Open(p.dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := saveBlocks(d, sk, pk, keys[:len(keys)-1]); err != nil {
			t.Fatal(err)
		}
		d.Close()
		p.must(append(pass, keys[len(keys)-1]), "block", "add")
		path := filepath.Join(p.dir, blocksFile)
		before, err := os.ReadFile(path)
		if err != nil || len(before) <= 64<<10 {
			t.Fatal("expected a padded block list")
		}
		mark := p.len()
		p.must(pass, "block", "list")
		if since(p, mark) != strings.Join(keys, "\n")+"\n" {
			t.Fatal("failed to reopen at capacity")
		}
		p.refused("1000 blocks", append(pass, extra), "block", "add")
		after, _ := os.ReadFile(path)
		if !bytes.Equal(before, after) {
			t.Fatal("overflow changed the list")
		}
		p.must(append(pass, keys[0]), "block", "remove")
		p.must(append(pass, extra), "block", "add")
		tooMany := append(slices.Clone(keys), extra)
		slices.Sort(tooMany)
		line, err := seal(sk, pk, "blocks-v1 "+strings.Join(tooMany, " "))
		if err != nil || writeLines(path, []string{line}) != nil {
			t.Fatal("could not set up oversized set")
		}
		p.refused("cannot read the block list", pass, "block", "list")
	}
}

func TestBlockSync(t *testing.T) {
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir.Close() // rename by path works, sync through this descriptor cannot
	sk, pk := testKey()
	if err := saveBlocks(dir, sk, pk, nil); err == nil || !strings.Contains(err.Error(), "did not sync") {
		t.Fatal("reported success without a folder sync")
	}
}
