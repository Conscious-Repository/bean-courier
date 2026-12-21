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
