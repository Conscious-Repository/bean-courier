//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestFolderLock holds that two mutating runs in the same folder do not
// race on uploads, seen-wraps or seen-shares, while list still reads.
func TestFolderLock(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)

	lk, err := os.OpenFile(filepath.Join(p.dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Close()
	if err := syscall.Flock(int(lk.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	p.refused("another bean-deliver holds "+p.dir+". Wait for it to finish, then run the command again. Nothing was sent", nil, "send", "peer", f, "sha256:"+goodHash)
	p.refused("another bean-deliver holds "+p.dir+". Wait for it to finish, then run the command again. Nothing was fetched", nil, "receive", "-out", out)
	p.refused("another bean-deliver holds "+p.dir+". Wait for it to finish, then run the command again. Nothing was taken back", nil, "take-back", hash)
	p.refused("another bean-deliver holds "+p.dir+". Wait for it to finish, then run the command again. Nothing was stored", nil, "host")
	p.refused("another bean-deliver holds "+p.dir+". Wait for it to finish, then run the command again. Nothing was pinned", nil, "contact", "add", "other", p.dir+"/peer.contact")
	for _, args := range [][]string{{"requests"}, {"block", "add"}, {"block", "remove"}, {"block", "list"}} {
		p.refused("another bean-deliver holds", nil, args...)
	}
	// list is read-only and still runs while the lock is held.
	p.must(nil, "list")
	lk.Close()
	p.must([]string{testPass}, "take-back", hash)
}

// TestReplyGuidance holds that receive prints the bean accept line for a
// reply, and help names bean reply and bean accept.
func TestReplyGuidance(t *testing.T) {
	p := newPerson(t)
	p.must(nil, "help")
	got := p.out.String()
	if !strings.Contains(got, "bean reply") || !strings.Contains(got, "bean accept") {
		t.Fatalf("help does not name bean reply and bean accept:\n%s", got)
	}
	r, _, out := inbox(t, "two.frames")
	before := r.out.Len()
	r.must([]string{testPass}, "receive", "-out", out)
	got = r.out.String()[before:]
	want := `bean accept -key <your key file> -signer "one two three four five six seven eight" -reply <the reply id from the sender> -label=sender "` + filepath.Join(out, recording(t, "a").hash+".bean") + `"`
	if !strings.Contains(got, want) {
		t.Fatalf("receive did not print reply guidance %q:\n%s", want, got)
	}
}
