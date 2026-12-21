//go:build cross

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"testing"
)

// TestOpenPeer signs every event with a separate tool. Only the test's
// keys and public inputs reach nak. It signs locally, without a relay.
func TestOpenPeer(t *testing.T) {
	reader, pub := newKey()
	outer, _ := newKey()
	uploader, _ := newKey()
	f := openFixture(t, pub)
	exp := fmt.Sprint(f.clk.unix() + 300)
	home := t.TempDir()
	sign := func(sk, kind, content string, tags ...string) json.RawMessage {
		t.Helper()
		args := []string{"event", "-k", kind, "-c", content}
		for _, tag := range tags {
			args = append(args, "-t", tag)
		}
		cmd := exec.Command("nak", args...)
		cmd.Env = []string{"HOME=" + home, "NOSTR_SECRET_KEY=" + sk}
		raw, err := cmd.Output()
		if err != nil || !json.Valid(raw) {
			t.Fatalf("nak event kind %s: %v", kind, err)
		}
		return bytes.TrimSpace(raw)
	}

	body := []byte("synthetic package")
	hash := hashOf(body)
	authorization := func(verb string) string {
		raw := sign(uploader, "24242", verb, "t="+verb, "x="+hash, "expiration="+exp, "server=open.example")
		return "Nostr " + base64.StdEncoding.EncodeToString(raw)
	}
	put := authorization("upload")
	refused(t, f.do("PUT", "/upload", put, body), 403)
	if r := f.do("PUT", "/upload", put, body, "Bean-Write", testSecret); r.StatusCode != 200 {
		t.Fatalf("upload: %d", r.StatusCode)
	}
	wrap := sign(outer, "1059", "synthetic notice", "p="+pub, "expiration="+exp)
	sender := f.dial()
	sender.send("EVENT", wrap)
	ack := sender.read()
	if len(ack) != 4 || ack[0] != "OK" || ack[2] != true {
		t.Fatalf("publish: %v", ack)
	}
	c := f.dial()
	if events(c.ask("before", filterFor(pub))) != 0 {
		t.Fatal("received a notice before AUTH")
	}
	c.send("AUTH", sign(reader, "22242", "", "relay="+openURL, "challenge="+c.challenge))
	if m := c.read(); len(m) != 4 || m[0] != "OK" || m[2] != true {
		t.Fatalf("AUTH: %v", m)
	}
	got := c.ask("after", filterFor(pub))
	if len(got) != 2 || events(got) != 1 || got[1][0] != "EOSE" || got[0][2].(map[string]any)["id"] != ack[1] {
		t.Fatalf("read: %v", got)
	}
	r := f.do("GET", "/"+hash, "", nil)
	if b, err := io.ReadAll(r.Body); r.StatusCode != 200 || err != nil || hashOf(b) != hash {
		t.Fatal("could not verify fetched bytes")
	}
	if r := f.do("DELETE", "/"+hash, authorization("delete"), nil); r.StatusCode != 200 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	refused(t, f.do("GET", "/"+hash, "", nil), 404)
}
