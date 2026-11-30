package main

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// The disk keeps no time of a fetch: a GET of a blob and a request for a
// wrap leave the time of access of each file, and of each folder that they
// list, as it was. The time of access is
// set before its time of change, so relatime would move it on a read.
func TestNoAtimeLinux(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	b := random(100)
	f.put(sk, b)
	f.dial().publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix()))
	old := time.Unix(1_000_000_000, 0)
	w := filepath.Join(f.dir, f.files("wraps")[0])
	paths := []string{
		filepath.Join(f.dir, "blobs", hashOf(b)), w,
		filepath.Join(f.dir, "uploads", hashOf(b)), filepath.Dir(w),
	}
	for _, p := range paths {
		if err := os.Chtimes(p, old, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	resp := f.do("GET", "/"+hashOf(b), "", nil)
	if got, _ := io.ReadAll(resp.Body); string(got) != string(b) {
		t.Fatal("the blob was not served")
	}
	c := f.dial()
	c.authAs(sk, f.relay)
	if events(c.ask("a", filterFor(pk))) != 1 {
		t.Fatal("the wrap was not served")
	}
	for _, p := range paths {
		var st syscall.Stat_t
		if err := syscall.Stat(p, &st); err != nil {
			t.Fatal(err)
		}
		if st.Atim.Sec != old.Unix() {
			t.Errorf("a read moved the time of access of %s", filepath.Base(p))
		}
	}
}
