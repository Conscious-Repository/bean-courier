package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An empty -dir, as from a shell variable that is not set, never means the
// person's own folder.
func TestEmptyDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	p := newPerson(t)
	p.noDir = true
	for _, args := range [][]string{{"-dir", "", "list"}, {"-dir=", "init", "-plain"}} {
		p.ends(2, "-dir names no folder", nil, args...)
	}
	if _, err := os.Lstat(filepath.Join(home, ".bean-deliver")); !os.IsNotExist(err) {
		t.Fatal("touched the default folder")
	}
}

// The next step after a card names the folder of this run, and holds only
// a path that is safe to copy.
func TestCardOutNextStep(t *testing.T) {
	sc := newStandCards(t)
	p, peer := carder(t, sc), carder(t, sc)
	peer.must([]string{"publish", testPass}, "card", "publish", "-address", vectorAddr)
	for name, want := range map[string]string{"bob.contact": "", "my bob.contact": "<that file>"} {
		out := filepath.Join(t.TempDir(), name)
		if want == "" {
			want = out
		}
		mark := p.len()
		p.must([]string{peer.pub()[:16]}, "card", "find", "-out", out)
		if !strings.Contains(since(p, mark), "The next step: bean-deliver -dir "+p.dir+" contact add <name> "+want+", with") {
			t.Fatalf("wrong next step:\n%s", lineOf(since(p, mark), "next step"))
		}
	}
}

// The client's own words are never given as words of a store.
func TestTakeBackWhoSaid(t *testing.T) {
	sc, box, s := newStandCards(t), publicInbox(t), publicStore(t)
	p, reader := carder(t, sc), carder(t, sc)
	reader.must([]string{"publish", testPass}, "card", "publish", "-address", vectorAddr, "-inbox", inboxURL(box))
	storePin(t, p, reader, "reader")
	file, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "-inbox", inboxURL(box), "-store", s.s.URL, "reader", file, madeUpShare())
	s.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool {
		http.Error(w, "a store's words", http.StatusForbidden)
		return true
	}
	mark := p.len()
	p.refused("the store did not confirm deletion", []string{testPass}, "take-back", "-store", s.s.URL, hash)
	if said := since(p, mark); strings.Contains(said, "it said") || strings.Contains(said, "a store's words") {
		t.Fatal("the store was given words, or its words were shown")
	}
}

// The delivery key signs only a challenge that came whole and short.
func TestReaderChallengeForm(t *testing.T) {
	for _, bad := range []string{"a\xffb", strings.Repeat("a", maxWords+1)} {
		box := publicInbox(t)
		box.challenge = []any{"AUTH", bad}
		p := newPerson(t)
		p.roots = rootsOf(box)
		quick := standard
		quick.relay = 5 * time.Second
		p.wait = &quick
		p.must([]string{testPass, testPass}, "init")
		p.refused("not of its form", []string{testPass}, "receive", "-inbox", inboxURL(box), "-out", t.TempDir())
		if box.logged("AUTH ") != 0 {
			t.Fatal("signed a challenge that is not of its form")
		}
	}
}
