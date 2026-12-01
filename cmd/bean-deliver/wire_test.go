package main

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip44"
)

// hand is a wrap that a test builds layer by layer, so that one thing at
// a time can be wrong. Each layer holds unless the test changes it.
type hand struct {
	rumorKind  int
	rumorKey   string // the rumor's pubkey
	rumorTags  nostr.Tags
	sealKind   int
	sealTags   nostr.Tags
	sealSigner string             // the key that signs the seal
	seal       func(*nostr.Event) // after the seal is signed
	wrapKind   int
	wrapTags   nostr.Tags
	wrap       func(*nostr.Event) // after the wrap is signed
	raw        func([]byte) []byte
	sealTo     string // the key that the seal is sealed to, if not the reader's
}

// build seals a good notice from the sender to the reader through the
// three layers, as the hand says.
func (h hand) build(t *testing.T, sender, reader string) []byte {
	t.Helper()
	spk, _ := nostr.GetPublicKey(sender)
	rpk, _ := nostr.GetPublicKey(reader)
	n := notice{sha256: goodHash, size: 4000, share: "sha256:" + goodHash}
	rumor, err := json.Marshal(struct {
		PubKey    string     `json:"pubkey"`
		CreatedAt int64      `json:"created_at"`
		Kind      int        `json:"kind"`
		Tags      nostr.Tags `json:"tags"`
		Content   string     `json:"content"`
	}{h.rumorKey, time.Now().Unix(), h.rumorKind, h.rumorTags, string(n.bytes())})
	if err != nil {
		t.Fatal(err)
	}
	s := nostr.Event{Kind: h.sealKind, CreatedAt: nostr.Timestamp(time.Now().Unix() - 100), Tags: h.sealTags,
		Content: encrypt(t, string(rumor), rpk, sender)}
	if err := s.Sign(h.sealSigner); err != nil {
		t.Fatal(err)
	}
	// The seal names the sender, whose key the content is sealed with,
	// whoever signed it. Its id is then its hash again.
	s.PubKey = spk
	s.ID = s.GetID()
	if h.seal != nil {
		h.seal(&s)
	}
	sealJSON, err := s.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	one := nostr.GeneratePrivateKey()
	to := rpk
	if h.sealTo != "" {
		to = h.sealTo
	}
	w := nostr.Event{Kind: h.wrapKind, CreatedAt: nostr.Timestamp(time.Now().Unix() - 50), Tags: h.wrapTags,
		Content: encrypt(t, string(sealJSON), to, one)}
	if err := w.Sign(one); err != nil {
		t.Fatal(err)
	}
	if h.wrap != nil {
		h.wrap(&w)
	}
	raw, err := w.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if h.raw != nil {
		raw = h.raw(raw)
	}
	return raw
}

func encrypt(t *testing.T, plain, to, from string) string {
	t.Helper()
	ck, err := nip44.GenerateConversationKey(to, from)
	if err != nil {
		t.Fatal(err)
	}
	s, err := nip44.Encrypt(plain, ck)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// flip changes the last hex digit of an id or a signature.
func flip(s string) string {
	if strings.HasSuffix(s, "0") {
		return s[:len(s)-1] + "1"
	}
	return s[:len(s)-1] + "0"
}

// TestOpenWrap holds each check of the three layers (R9 to R21): a wrap
// that is wrong in one thing alone is refused.
func TestOpenWrap(t *testing.T) {
	sender, spk := testKey()
	reader, rpk := testKey()
	other, opk := testKey()
	now := time.Now()
	exp := expiration(now)
	e := strconv.FormatInt(exp, 10)
	good := func() hand {
		return hand{
			rumorKind: noticeKind, rumorKey: spk, rumorTags: nostr.Tags{},
			sealKind: nostr.KindSeal, sealTags: nostr.Tags{{"expiration", e}}, sealSigner: sender,
			wrapKind: nostr.KindGiftWrap, wrapTags: nostr.Tags{{"p", rpk}, {"expiration", e}},
		}
	}

	o, err := openWrap(good().build(t, sender, reader), reader, rpk, now.Unix())
	if err != nil || o.sender != spk || o.exp != exp || o.n.sha256 != goodHash {
		t.Fatalf("a good wrap is refused: %v %+v", err, o)
	}

	cases := map[string]func(*hand){
		"a wrap of another kind":            func(h *hand) { h.wrapKind = 1 },
		"a wrap with a wrong id":            func(h *hand) { h.wrap = func(w *nostr.Event) { w.ID = flip(w.ID) } },
		"a wrap with a wrong signature":     func(h *hand) { h.wrap = func(w *nostr.Event) { w.Sig = flip(w.Sig) } },
		"a seal with a wrong id":            func(h *hand) { h.seal = func(s *nostr.Event) { s.ID = flip(s.ID) } },
		"a seal with a wrong signature":     func(h *hand) { h.seal = func(s *nostr.Event) { s.Sig = flip(s.Sig) } },
		"a seal signed by another key":      func(h *hand) { h.sealSigner = other },
		"a rumor of another key":            func(h *hand) { h.rumorKey = opk },
		"a seal of another expiration":      func(h *hand) { h.sealTags = nostr.Tags{{"expiration", strconv.FormatInt(exp+3600, 10)}} },
		"a seal with no tag":                func(h *hand) { h.sealTags = nostr.Tags{} },
		"a seal with two tags":              func(h *hand) { h.sealTags = nostr.Tags{{"expiration", e}, {"expiration", e}} },
		"a seal whose tag is no expiration": func(h *hand) { h.sealTags = nostr.Tags{{"x", e}} },
		"a seal of another kind":            func(h *hand) { h.sealKind = nostr.KindSeal + 1 },
		"a rumor with a tag":                func(h *hand) { h.rumorTags = nostr.Tags{{"p", rpk}} },
		"a rumor of another kind":           func(h *hand) { h.rumorKind = noticeKind + 1 },
		"a wrap to another key":             func(h *hand) { h.wrapTags = nostr.Tags{{"p", opk}, {"expiration", e}} },
		"a wrap with a third tag":           func(h *hand) { h.wrapTags = append(h.wrapTags, nostr.Tag{"t", "x"}) },
		"a p tag of three members":          func(h *hand) { h.wrapTags = nostr.Tags{{"p", rpk, "x"}, {"expiration", e}} },
		"a third tag, a p of the reader":    func(h *hand) { h.wrapTags = nostr.Tags{{"p", opk}, {"expiration", e}, {"p", rpk}} },
		"an expiration with a zero first":   func(h *hand) { h.wrapTags = nostr.Tags{{"p", rpk}, {"expiration", "0" + e}} },
		"a seal tag of one member":          func(h *hand) { h.sealTags = nostr.Tags{{"expiration"}} },
		"two p tags":                        func(h *hand) { h.wrapTags = nostr.Tags{{"p", rpk}, {"p", rpk}} },
		"a wrap past 64 KiB":                func(h *hand) { h.raw = func(b []byte) []byte { return pad(b, maxEvent) } },
		"a wrap of 64 KiB and one again":    func(h *hand) { h.raw = func(b []byte) []byte { return pad(b, maxEvent+1-len(b)) } },
	}
	for name, change := range cases {
		h := good()
		change(&h)
		if _, err := openWrap(h.build(t, sender, reader), reader, rpk, now.Unix()); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	// Two p tags, or two expirations, are of no form: not expired, and
	// not for another key.
	for name, tags := range map[string]nostr.Tags{
		"two p tags":      {{"p", rpk}, {"p", rpk}},
		"two expirations": {{"expiration", e}, {"expiration", e}},
	} {
		h := good()
		h.wrapTags = tags
		if _, err := openWrap(h.build(t, sender, reader), reader, rpk, now.Unix()); err != rForm {
			t.Errorf("%s: %v, want not of its form", name, err)
		}
	}
	// A wrap at its expiration is refused.
	if _, err := openWrap(good().build(t, sender, reader), reader, rpk, exp); err == nil {
		t.Error("an expired wrap: taken")
	}
	// Spaces are no change to a wrap: one of 64 KiB is still read.
	b := good().build(t, sender, reader)
	if _, err := openWrap(pad(b, maxEvent-len(b)), reader, rpk, now.Unix()); err != nil {
		t.Errorf("a wrap of 64 KiB: refused: %v", err)
	}
}

// pad puts n spaces after the first brace of a JSON object.
func pad(b []byte, n int) []byte {
	return append([]byte("{"+strings.Repeat(" ", n)), bytes.TrimPrefix(b, []byte("{"))...)
}

// TestExpiration holds that a notice's expiration is a whole hour, at
// least 7 days ahead and less than 7 days and one hour ahead (S14).
func TestExpiration(t *testing.T) {
	const hour = 1700002800 // a whole hour
	for _, at := range []int64{hour, hour + 1, hour + 1800, hour + 3599} {
		now := time.Unix(at, 0)
		exp := expiration(now)
		week := at + int64(keep/time.Second)
		if exp%3600 != 0 || exp < week || exp >= week+3600 {
			t.Errorf("at %d: %d", at, exp)
		}
	}
	if exp := expiration(time.Unix(hour, 0)); exp != hour+int64(keep/time.Second) {
		t.Errorf("on the hour: %d", exp)
	}
}

// openWrap reads a wrap through its three layers, as receive does:
// checkWrap, then openLayers (R9 to R21).
func openWrap(raw []byte, sk, me string, now int64) (opened, error) {
	w, exp, err := checkWrap(raw, me, now)
	if err != nil {
		return opened{}, err
	}
	return openLayers(w, exp, sk)
}
