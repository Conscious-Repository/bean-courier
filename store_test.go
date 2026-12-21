package main

import (
	"github.com/nbd-wtf/go-nostr"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenReadErrors(t *testing.T) {
	f := openFixture(t)
	s := f.h.store
	k1, p1 := newKey()
	k2, _ := newKey()
	body := random(100)
	hash := hashOf(body)
	path := "/" + hash
	tag := func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"server", "open.example"}) }
	for _, sk := range []string{k1, k2} {
		up := authorization(t, sk, "upload", hash, f.clk.unix()+60, tag)
		if got := f.do("PUT", "/upload", up, body, "Bean-Write", testSecret); got.StatusCode != 200 {
			t.Fatal(got.StatusCode)
		}
	}
	// A self-link gives a real directory read failure, including as root.
	// No code may mistake the error for a complete empty list.
	dir := s.path("uploads", hash)
	if err := os.Rename(dir, dir+".held"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, dir); err != nil {
		t.Fatal(err)
	}
	del := authorization(t, k1, "delete", hash, f.clk.unix()+60, tag)
	refused(t, f.do("GET", path, "", nil), 500)
	refused(t, f.do("DELETE", path, del, nil), 500)
	if err := s.Sweep(false); err == nil || s.records != 2 {
		t.Fatal("sweep treated unreadable records as absent")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+".held", dir); err != nil {
		t.Fatal(err)
	}
	if resp := f.do("DELETE", path, del, nil); resp.StatusCode != 200 {
		t.Fatal("first deletion failed")
	}
	resp := f.do("GET", path, "", nil)
	if b, err := io.ReadAll(resp.Body); err != nil || hashOf(b) != hash || s.records != 1 {
		t.Fatal("lost the other upload")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("record count")
	}
	record := filepath.Join(dir, files[0].Name())
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(record, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(record, "busy"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	refused(t, f.do("DELETE", path, authorization(t, k2, "delete", hash, f.clk.unix()+60, tag), nil), 500)
	if s.records != 1 {
		t.Fatal("count changed on failed removal")
	}
	c := f.dial()
	if ok, _ := c.authAs(k1, openURL); !ok {
		t.Fatal("auth")
	}
	wrap := wrap(t, p1, f.clk.unix()+60, f.clk.unix())
	if ok, _ := c.publish(wrap); !ok {
		t.Fatal("wrap")
	}
	files, err = os.ReadDir(s.path("wraps", p1))
	if err != nil || len(files) != 1 {
		t.Fatal("missing wrap")
	}
	if err := os.WriteFile(s.path("wraps", p1, files[0].Name()), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if ms := c.ask("q", filterFor(p1)); ms[len(ms)-1][0] != "CLOSED" {
		t.Fatal("incomplete inbox reported as empty")
	}
}

// Two bodies start while the last record slot is still free. Commit
// must check again after receiving the body, under the store lock.
func TestRecordLimitAtCommit(t *testing.T) {
	lim := testLimits()
	lim.Records = 1
	f := start(t, lim, "")
	a, _ := newKey()
	b, _ := newKey()
	body := random(40)
	c := f.stall(a, body, 4)
	if resp := f.put(b, random(40)); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	c.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := c.Write(body[4:]); err != nil {
		t.Fatal(err)
	}
	if resp := answer(t, c); resp.StatusCode < 500 {
		t.Fatal("accepted a record past the cap")
	}
	if f.h.store.records != 1 || f.h.store.bytes != 40 {
		t.Fatal("late upload left a file or an extra record")
	}
	if _, err := os.Stat(f.h.store.path("blobs", hashOf(body))); !os.IsNotExist(err) {
		t.Fatal("orphan blob")
	}
}

// A nonempty directory in place of a file produces a real removal
// error, including when this test runs as root. Never recurse into it.
func TestIncompleteSweep(t *testing.T) {
	for _, parts := range [][]string{{"tmp", "child"}, {"wraps", hashOf(nil), "expired"}, {"uploads", hashOf(nil), "broken"}, {"blobs", "bad"}} {
		f := openFixture(t)
		s := f.h.store
		dir := s.path(parts...)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		canary := filepath.Join(dir, "keep")
		if err := os.WriteFile(canary, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.Sweep(true); err == nil {
			t.Fatalf("reported success with an unexpected directory in %s", parts[0])
		}
		if _, err := os.Stat(canary); err != nil {
			t.Fatalf("removed contents of an unexpected directory in %s", parts[0])
		}
	}
}

func TestVanishedTemp(t *testing.T) {
	f := openFixture(t)
	s := f.h.store
	path := s.path("tmp", "gone")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.path("tmp"))
	if err != nil || len(entries) != 1 {
		t.Fatal("temporary entry missing")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	now := s.now().Add(2 * s.lim.TempAge)
	if err := s.pruneTemp(entries[0], false, now); err != nil {
		t.Fatal("an upload removed its own temp and stopped a live sweep")
	}
	if err := s.pruneTemp(entries[0], true, now); err == nil {
		t.Fatal("ignored an unexpected change at startup")
	}
}
