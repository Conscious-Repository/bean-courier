package main

import (
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

const goodHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// TestStrictReader holds the reader's own rules, apart from any form:
// a member twice would else reach a form that counts its members.
func TestStrictReader(t *testing.T) {
	if _, err := strictRead([]byte(`{"a":[["b","c"]],"d":"e","f":12}`)); err != nil {
		t.Fatalf("good JSON is refused: %v", err)
	}
	for name, bad := range map[string]string{
		"a member twice":   `{"a":1,"a":1}`,
		"bytes after it":   `{"a":1}{}`,
		"no UTF-8":         "{\"a\":\"\xff\"}",
		"a bool":           `{"a":true}`,
		"too deep":         `{"a":[[[[["b"]]]]]}`,
		"a broken object":  `{"a":1`,
		"a key that is no": `{1:1}`,
	} {
		if _, err := strictRead([]byte(bad)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestNoticeForm(t *testing.T) {
	good := `{"v":0,"sha256":"` + goodHash + `","size":4000,"share":"sha256:` + goodHash + `"}`
	n, err := readNotice([]byte(good))
	if err != nil || n.size != 4000 || n.sha256 != goodHash {
		t.Fatalf("a good notice is refused: %v", err)
	}
	if string(n.bytes()) != good {
		t.Fatalf("the notice is not written in its one form: %s", n.bytes())
	}
	for name, bad := range map[string]string{
		"a member twice":      strings.Replace(good, `"v":0,`, `"v":0,"v":0,`, 1),
		"a fifth member":      strings.Replace(good, `"v":0,`, `"v":0,"x":1,`, 1),
		"a member missing":    strings.Replace(good, `"v":0,`, ``, 1),
		"a name in capitals":  strings.Replace(good, `"sha256":`, `"SHA256":`, 1),
		"v is 1":              strings.Replace(good, `"v":0`, `"v":1`, 1),
		"v is minus zero":     strings.Replace(good, `"v":0`, `"v":-0`, 1),
		"a size of 0":         strings.Replace(good, `4000`, `0`, 1),
		"a size past 64 MiB":  strings.Replace(good, `4000`, `67108865`, 1),
		"a size as a float":   strings.Replace(good, `4000`, `4000.0`, 1),
		"a size with e":       strings.Replace(good, `4000`, `4e3`, 1),
		"a size with a zero":  strings.Replace(good, `4000`, `04000`, 1),
		"a size as a string":  strings.Replace(good, `4000`, `"4000"`, 1),
		"a hash in capitals":  strings.Replace(good, `"0123456789abcdef`, `"0123456789ABCDEF`, 1),
		"a share with no tag": strings.Replace(good, `sha256:0`, `0`, 1),
		"a tab":               strings.Replace(good, `,"size"`, ",\t\"size\"", 1),
		"a DEL":               strings.Replace(good, `,"size"`, ",\x7f\"size\"", 1),
		"bytes after it":      good + ` {}`,
		"no UTF-8":            good[:len(good)-1] + "\xff}",
		"a list":              `[` + good + `]`,
	} {
		if _, err := readNotice([]byte(bad)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestNoticeStaysAt512(t *testing.T) {
	good := string(notice{sha256: goodHash, size: 4000, share: "sha256:" + goodHash}.bytes())
	if _, err := readNotice([]byte(good + strings.Repeat(" ", 513-len(good)))); err == nil {
		t.Error("513 characters: taken")
	}
	if _, err := readNotice([]byte(strings.Replace(good, `{`, `{`+strings.Repeat(" ", 512-len(good)), 1))); err != nil {
		t.Errorf("512 characters: refused")
	}
}

func TestContactForm(t *testing.T) {
	_, pk := testKey()
	good := contactFile{delivery: pk, address: vectorAddr}
	if c, err := readContact(good.bytes()); err != nil || c != good {
		t.Fatalf("a good contact file is refused: %v", err)
	}
	g := string(good.bytes())
	for name, bad := range map[string]string{
		"a key of all zeros":  strings.Replace(g, pk, strings.Repeat("0", 64), 1),
		"a key of all ones":   strings.Replace(g, pk, strings.Repeat("f", 64), 1),
		"a member twice":      strings.Replace(g, `"v":0,`, `"v":0,"v":0,`, 1),
		"a name":              strings.Replace(g, `"v":0,`, `"v":0,"name":"x",`, 1),
		"no age1 address":     strings.Replace(g, `"age1`, `"npub1`, 1),
		"an address with tab": strings.Replace(g, `"age1`, "\"age1\t", 1),
	} {
		if _, err := readContact([]byte(bad)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestEventForm(t *testing.T) {
	sk, _ := testKey()
	e := nostr.Event{Kind: 1059, CreatedAt: 1700000000, Tags: nostr.Tags{{"p", goodHash}, {"expiration", "1700003600"}}, Content: "x"}
	e.Sign(sk)
	b, _ := e.MarshalJSON()
	good := string(b)
	got, err := readEvent(b, true)
	if err != nil || got.ID != e.ID || !got.CheckID() {
		t.Fatalf("a good event is refused or changed: %v", err)
	}
	for name, bad := range map[string]string{
		"an eighth member":    strings.Replace(good, `{`, `{"x":1,`, 1),
		"a member twice":      strings.Replace(good, `{`, `{"kind":1059,`, 1),
		"a kind as a float":   strings.Replace(good, `"kind":1059`, `"kind":1059.0`, 1),
		"a tag of a number":   strings.Replace(good, `["p",`, `["p",1,`, 1),
		"a time below zero":   strings.Replace(good, `"created_at":1700000000`, `"created_at":-1`, 1),
		"a time past 2^32":    strings.Replace(good, `"created_at":1700000000`, `"created_at":4294967297`, 1),
		"a name in capitals":  strings.Replace(good, `"content"`, `"Content"`, 1),
		"an id in capitals":   strings.Replace(good, `"id":"`+e.ID, `"id":"`+strings.ToUpper(e.ID), 1),
		"tags that is a list": strings.Replace(good, `"tags":[`, `"tags":[[[]],`, 1),
	} {
		if _, err := readEvent([]byte(bad), true); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	// A rumor has five members: an id is a sixth.
	r, _ := rumorJSON(e.PubKey, 1700000000, []byte("x"))
	if _, err := readEvent(r, false); err != nil {
		t.Fatalf("a rumor is refused: %v", err)
	}
	if _, err := readEvent([]byte(strings.Replace(string(r), `{`, `{"id":"`+goodHash+`",`, 1)), false); err == nil {
		t.Error("a rumor with an id: taken")
	}
}

func testKey() (sk, pk string) {
	sk = nostr.GeneratePrivateKey()
	pk, _ = nostr.GetPublicKey(sk)
	return sk, pk
}
