package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenConfiguration(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	grant := config(t, testLine)
	_, key := newKey()
	list := config(t, key+"\n")
	reject := func(url, path, write, file string, all bool) {
		t.Helper()
		h, err := openHost(url, path, write, file, all, testLimits(), time.Now, lg)
		if err == nil {
			h.Unlock()
			t.Fatal("unexpected open service")
		}
		if strings.Contains(err.Error(), testSecret) {
			t.Fatal("write code in error")
		}
		if path != "" {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("changed state before checking config")
			}
		}
	}
	reject(openURL, "", grant, list, false)
	reject(openURL, stateDir(t), grant, "", false)
	reject(openURL, stateDir(t), grant, list, true)
	reject(openURL, stateDir(t), "", list, false)
	for _, url := range []string{"ws://open.example", "wss://open.example/", "wss://open.example/secret", openURL + "?q", openURL + "#x", "wss://me@open.example", openURL + ":443", openURL + ":0", openURL + ":65536", openURL + ":08443", "wss://nsec1test.example", "wss://OPEN.example", "wss://" + strings.Repeat("abc.", 64) + "a"} {
		reject(url, stateDir(t), config(t, "https://"+strings.TrimPrefix(url, "wss://")+" "+testSecret), list, false)
	}
	for _, bad := range []string{testSecret, testLine + "\n\n", testLine + "\n" + testLine, "https://other.example " + testSecret, testLine + "1", testLine[:len(testLine)-1] + "9", strings.Repeat("a", 513)} {
		reject(openURL, stateDir(t), config(t, bad), list, false)
	}
	for _, bad := range []string{key, key + "\n" + key + "\n", strings.ToUpper(key) + "\n", "\n", strings.Repeat("f", 64) + "\n"} {
		reject(openURL, stateDir(t), grant, config(t, bad), false)
	}
	if err := os.Chmod(grant, 0644); err != nil {
		t.Fatal(err)
	}
	reject(openURL, stateDir(t), grant, list, false)
	h, err := openHost(openURL+":8043", stateDir(t), config(t, "https://open.example:8043 "+testSecret), list, false, testLimits(), time.Now, lg)
	if err != nil {
		t.Fatal(err)
	}
	h.Unlock()
}

func TestOpenState(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	check := func(root string, open, ok bool) {
		t.Helper()
		s, err := openStore(root, testLimits(), time.Now, lg, open)
		if s != nil {
			s.lock.Close()
		}
		if (err == nil) != ok {
			t.Fatalf("open=%t want success=%t, err %v", open, ok, err)
		}
	}
	fresh := stateDir(t)
	if err := os.Mkdir(fresh, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fresh, "unrelated"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(fresh, false, false)
	if _, err := os.Stat(filepath.Join(fresh, "lock")); !os.IsNotExist(err) {
		t.Fatal("wrote into an unrelated directory")
	}
	priv, pub := stateDir(t), stateDir(t)
	check(priv, false, true)
	// Even the startup sweep must not run on a mismatched mode.
	canary := filepath.Join(priv, "tmp", "keep")
	if err := os.WriteFile(canary, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	check(priv, true, false)
	check(filepath.Join(priv, "tmp", "child"), true, false)
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(priv, link); err != nil {
		t.Fatal(err)
	}
	check(filepath.Join(link, "tmp", "child"), true, false)
	if b, _ := os.ReadFile(canary); string(b) != "private" {
		t.Fatal("private state was swept")
	}
	check(priv, false, true)
	check(pub, true, true)
	check(pub, true, true)
	check(pub, false, false)
	inside := filepath.Join(pub, publicState)
	check(inside, false, false)
	check(filepath.Join(inside, "tmp", "private"), false, false)
	// An earlier private binary would have written a sibling at the root.
	if err := os.Mkdir(filepath.Join(pub, "blobs"), 0700); err != nil {
		t.Fatal(err)
	}
	check(pub, true, false)
	for _, d := range []string{"wraps", "tmp", "uploads"} {
		if err := os.Mkdir(filepath.Join(pub, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	check(pub, false, false)
	for _, target := range []string{publicState, filepath.Join(publicState, "blobs")} {
		root := stateDir(t)
		check(root, true, true)
		path := filepath.Join(root, target)
		other := filepath.Join(t.TempDir(), "real")
		if err := os.Rename(path, other); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, path); err != nil {
			t.Fatal(err)
		}
		check(root, true, false)
	}
	// Starting the parent second must not erase an existing store.
	parent := stateDir(t)
	child := filepath.Join(parent, "tmp", "child")
	check(child, true, true)
	check(parent, false, false)
	check(parent, false, false)
	if _, err := os.Stat(filepath.Join(child, "lock")); err != nil {
		t.Fatal("parent swept the existing child")
	}
	root := stateDir(t)
	check(root, true, true)
	data := filepath.Join(root, publicState)
	if err := os.Chmod(data, 0755); err != nil {
		t.Fatal(err)
	}
	check(root, true, false)
	if err := os.Chmod(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(root, true, false)
	root = stateDir(t)
	check(root, true, true)
	if err := os.WriteFile(filepath.Join(root, "lock"), []byte(publicState+"\nextra"), 0600); err != nil {
		t.Fatal(err)
	}
	check(root, true, false)
	if err := os.WriteFile(filepath.Join(root, "lock"), []byte("invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(root, true, false)
	check(root, false, false)
}

func TestOpenRootDeadline(t *testing.T) {
	f := openFixture(t)
	c, err := net.Dial("tcp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: x\r\nContent-Length: 100000\r\n\r\n")
	resp := answer(t, c)
	if resp.StatusCode != 404 {
		t.Fatal("body-bearing relay request was routed")
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatalf("connection still held: %v", err)
	}
}

// An interrupted first start can leave just a lock. A later start at
// that root will sweep tmp, so the child must be refused before mkdir.
func TestInterruptedParent(t *testing.T) {
	dir := stateDir(t)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	lg := log.New(io.Discard, "", 0)
	for _, open := range []bool{false, true} {
		if s, err := openStore(filepath.Join(dir, "tmp", "child"), testLimits(), time.Now, lg, open); err == nil {
			s.lock.Close()
			t.Fatal("accepted a child under an unfinished root")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tmp")); !os.IsNotExist(err) {
		t.Fatal("created a directory under an unfinished root")
	}
	// Simulate a child winning the race after the parent's initial check.
	nested := filepath.Join(dir, "tmp", "child")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Create(filepath.Join(nested, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := statePath(nested, lock, true); err == nil {
		t.Fatal("failed to notice a new parent lock after the first check")
	}
	if s, err := openStore(dir, testLimits(), time.Now, lg, false); err == nil {
		s.lock.Close()
		t.Fatal("accepted partial state")
	}
	if _, err := os.Stat(filepath.Join(dir, "wraps")); !os.IsNotExist(err) {
		t.Fatal("created missing directories in partial state")
	}
	if _, err := os.Stat(nested); err != nil {
		t.Fatal("swept an existing child")
	}
}

func TestStateRace(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	for range 20 {
		root := stateDir(t)
		start := make(chan struct{})
		got := make(chan *Store, 2)
		for _, open := range []bool{false, true} {
			go func() {
				path := root
				if open {
					path = filepath.Join(root, "tmp", "child")
				}
				<-start
				s, _ := openStore(path, testLimits(), time.Now, lg, open)
				got <- s
			}()
		}
		close(start)
		s, other := <-got, <-got
		if s == nil {
			s, other = other, s
		}
		if s != nil {
			s.lock.Close()
			if _, err := os.Stat(s.lock.Name()); err != nil {
				t.Fatal("lost a live lock")
			}
		}
		if other != nil {
			other.lock.Close()
			t.Fatal("opened both parent and child")
		}
	}
}

func TestModeFlags(t *testing.T) {
	credentials := t.TempDir()
	if err := os.WriteFile(filepath.Join(credentials, "secret"), []byte(testSecret), 0600); err != nil {
		t.Fatal(err)
	}
	dir := stateDir(t)
	t.Setenv("STATE_DIRECTORY", dir)
	t.Setenv("CREDENTIALS_DIRECTORY", credentials)
	// An invalid port stops a successful configuration after the sweep.
	base := []string{"-listen", "127.0.0.1:99999", "-public", openURL}
	for _, args := range [][]string{
		{"-state", ""}, {"-secret-file", ""}, {"-write-file", ""}, {"-all-readers=false"},
		{"-open", "-all-readers", "-write-file", config(t, testLine)},
		{"-open", "-all-readers", "-write-file", config(t, testLine), "-state", dir, "-secret-file", ""},
	} {
		if err := command(append(base, args...)); err == nil {
			t.Fatal("accepted incompatible or incomplete flags")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("changed service state for flags %v", args)
		}
	}
	command(base)
	if _, err := os.Stat(filepath.Join(dir, "wraps")); err != nil {
		t.Fatal("omitted flags did not use the private service paths")
	}
}

// Exercise the real restart path, with an upload whose file or claims
// are temporarily offline. No missing directory can mean "zero records".
func TestIncompleteState(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	for _, open := range []bool{false, true} {
		root := stateDir(t)
		start := func() (*Store, error) { return openStore(root, testLimits(), time.Now, lg, open) }
		s, err := start()
		if err != nil {
			t.Fatal(err)
		}
		body := []byte("synthetic upload")
		hash := hashOf(body)
		_, key := newKey()
		temp := s.path("tmp", "test")
		if err := os.WriteFile(temp, body, 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(temp, hash, key, int64(len(body))); err != nil {
			t.Fatal(err)
		}
		s.lock.Close()
		for _, name := range []string{"uploads", "blobs", "wraps", "tmp"} {
			path, away := s.path(name), filepath.Join(t.TempDir(), name)
			if err := os.Rename(path, away); err != nil {
				t.Fatal(err)
			}
			if bad, err := start(); err == nil {
				bad.lock.Close()
				t.Fatalf("started with missing %s (open=%t)", name, open)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("replaced the missing directory")
			}
			if err := os.Rename(away, path); err != nil {
				t.Fatal(err)
			}
		}
		s, err = start()
		if err != nil {
			t.Fatal(err)
		}
		f, err := s.Open(hash)
		if err != nil || f == nil {
			t.Fatal("lost a surviving upload or claim")
		}
		b, err := io.ReadAll(f)
		f.Close()
		s.lock.Close()
		if err != nil || string(b) != string(body) {
			t.Fatal("changed live bytes")
		}
	}
}

func TestNestedLegacy(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	for _, top := range []string{"wraps", "uploads", "blobs", "tmp"} {
		for _, sub := range []string{"child", "child/deeper"} {
			root := stateDir(t)
			s, err := openStore(root, testLimits(), time.Now, lg, false)
			if err != nil {
				t.Fatal(err)
			}
			s.lock.Close()
			dir := s.path(top, sub)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			name := "lock"
			if sub != "child" {
				name = "keep"
			}
			for _, path := range []string{filepath.Join(dir, name), s.path("tmp", "before")} {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if bad, err := openStore(root, testLimits(), time.Now, lg, false); err == nil {
				bad.lock.Close()
				t.Fatalf("accepted a nested state under %s", top)
			}
			if _, err := os.Stat(s.path("tmp", "before")); err != nil {
				t.Fatal("swept before checking the entire layout")
			}
		}
	}
}
