package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/nbd-wtf/go-nostr"
)

// The two vectors of the scope of peer cards (3.3). nak 0.22.3 signed
// them, and not the library that checks them. The key is made up, and
// its secret is the SHA-256 of a stated text: it guards nothing.
const (
	vectorCard  = `{"kind":19944,"id":"af28988149487858d28c694edc78bdbaa820178d385b44e0c4154e45b56e1785","pubkey":"a540ada131c7777d2162ed545e2f744ea4efee19e357e60eb3f69afd4d182185","created_at":1796400000,"tags":[],"content":"{\"v\":0,\"address\":\"age15mhk44k6jxyf575ccsqlw37wyu6xu70g9y45v95t0akf6tsfn38qnnvpje\"}","sig":"46068bbfe0e1e3f64d9481a313492e8633c04969fb1c048609d457f36e4f606f72925f6dc892c116cc85ba68391c9a383df9b0f9c3b13549cff163c827959509"}`
	vectorEmpty = `{"kind":19944,"id":"b7831a1f6955dcdf94aeaa0181459466217884020a8573f04758eb4d217e3f64","pubkey":"a540ada131c7777d2162ed545e2f744ea4efee19e357e60eb3f69afd4d182185","created_at":1796400600,"tags":[],"content":"{\"v\":0}","sig":"c80fa8ef73d1a13e80c5b42fb9cbe58366e75a7eca9f8e6051778bc1837c8cb922a8f61693b5b7695332992516380562088b71cc9bc217c7aa150dd4014539e1"}`
	vectorKey   = "a540ada131c7777d2162ed545e2f744ea4efee19e357e60eb3f69afd4d182185"
	vectorAddr  = "age15mhk44k6jxyf575ccsqlw37wyu6xu70g9y45v95t0akf6tsfn38qnnvpje"
)

func vectorSecret() string {
	s := sha256.Sum256([]byte("bean-card scope example key, made up"))
	return hex.EncodeToString(s[:])
}

func keepCards(raws []json.RawMessage, now int64) heard {
	var h heard
	h.keepCards(raws, now, source{})
	return h
}

// TestCardVectors reads the two events of 3.3, and signs them again: the
// ids are the same, so the form of the event is the same to the byte.
func TestCardVectors(t *testing.T) {
	if sk := vectorSecret(); sk != "b6964d29125ca31b98e695597f2b7af153fa24c82cabc6ce1f3b84334fafc961" {
		t.Fatalf("the stated secret: %s", sk)
	}
	h := keepCards([]json.RawMessage{json.RawMessage(vectorCard)}, 1796400000)
	ev, ok := h.latest[vectorKey]
	if !ok || h.left != 0 {
		t.Fatalf("the card was not kept: %+v", h)
	}
	if w, a, _ := readCard(ev); w != isCard || a != vectorAddr {
		t.Fatalf("the card reads as %d %q", w, a)
	}
	h = keepCards([]json.RawMessage{json.RawMessage(vectorCard), json.RawMessage(vectorEmpty)}, 1796400600)
	if w, _, _ := readCard(h.latest[vectorKey]); w != isEmpty || h.left != 0 {
		t.Fatalf("the empty card does not decide: %d %+v", w, h)
	}
	for _, c := range []struct {
		at      int64
		content string
		id      string
	}{{1796400000, cardContent(vectorAddr), "af28988149487858d28c694edc78bdbaa820178d385b44e0c4154e45b56e1785"},
		{1796400600, cardContent(""), "b7831a1f6955dcdf94aeaa0181459466217884020a8573f04758eb4d217e3f64"}} {
		ev, err := signCard(vectorSecret(), c.at, c.content)
		if err != nil || ev.ID != c.id || ev.PubKey != vectorKey {
			t.Fatalf("signed again: %v %s", err, ev.ID)
		}
		b, _ := json.Marshal(ev)
		if !strings.Contains(string(b), `"tags":[]`) {
			t.Fatalf("the event has no empty list of tags: %s", b)
		}
	}
}

// TestCardReadmeVectors: the README states both vectors, byte for byte,
// so that another tool can check its own signer.
func TestCardReadmeVectors(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{vectorCard, vectorRoute, vectorEmpty, vectorSecret()} {
		if !strings.Contains(string(b), v) {
			t.Errorf("the README does not state %.60s", v)
		}
	}
}

// TestRecipient holds an address to a real age recipient (3.2).
func TestRecipient(t *testing.T) {
	if !recipient(vectorAddr) {
		t.Fatal("the vector's address is refused")
	}
	raw := make([]byte, 32)
	five, _ := bech32.ConvertBits(raw, 8, 5, true)
	m, _ := bech32.EncodeM("age", five)
	long, _ := bech32.ConvertBits(make([]byte, 33), 8, 5, true)
	l, _ := bech32.Encode("age", long)
	other, _ := bech32.Encode("agf", five)
	// The separator is the last 1: this one starts with age1, and its
	// prefix is age1x.
	longer, _ := bech32.Encode("age1x", five)
	// The last symbol with a bit left over: the same 32 bytes, another
	// spelling, and a checksum that holds.
	spare := append([]byte(nil), five...)
	spare[len(spare)-1] |= 1
	s, _ := bech32.Encode("age", spare)
	for name, a := range map[string]string{
		"bech32m":        m,
		"33 bytes":       l,
		"another prefix": other,
		"a longer one":   longer,
		"upper case":     strings.ToUpper(vectorAddr),
		"a false sum":    vectorAddr[:len(vectorAddr)-1] + "q",
		"a bit left":     s,
		"the form alone": "age1madeup",
		"empty":          "",
	} {
		if recipient(a) {
			t.Errorf("%s: %q is taken", name, a)
		}
	}
}

// signed signs an event of the card's kind with any tags and content.
func signed(t *testing.T, sk string, at int64, kind int, tags nostr.Tags, content string) json.RawMessage {
	t.Helper()
	if tags == nil {
		tags = nostr.Tags{}
	}
	ev := nostr.Event{Kind: kind, CreatedAt: nostr.Timestamp(at), Tags: tags, Content: content}
	if err := ev.Sign(sk); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestKeepSteps holds the four steps of 3.6 apart.
func TestKeepSteps(t *testing.T) {
	sk, pk := testKey()
	now := int64(1796400000)
	card := signed(t, sk, now-60, cardKind, nil, cardContent(vectorAddr))
	later := signed(t, sk, now-30, cardKind, nil, cardContent(""))

	// Step three: the later counts, in either order.
	for _, rs := range [][]json.RawMessage{{card, later}, {later, card}} {
		if w, _, _ := readCard(keepCards(rs, now).latest[pk]); w != isEmpty {
			t.Fatal("the later event does not decide")
		}
	}
	// A tie: the lowest id counts, in either order.
	a := signed(t, sk, now, cardKind, nil, cardContent(vectorAddr))
	b := signed(t, sk, now, cardKind, nil, cardContent(""))
	low := a
	var ea, eb nostr.Event
	json.Unmarshal(a, &ea)
	json.Unmarshal(b, &eb)
	if eb.ID < ea.ID {
		low = b
	}
	var el nostr.Event
	json.Unmarshal(low, &el)
	for _, rs := range [][]json.RawMessage{{a, b}, {b, a}} {
		if got := keepCards(rs, now).latest[pk].ID; got != el.ID {
			t.Fatalf("a tie: %s, want the lowest %s", got, el.ID)
		}
	}
	// Step two: an event dated ahead is left out, and counted. 5 minutes
	// ahead is kept.
	ahead := signed(t, sk, now+skew+1, cardKind, nil, cardContent(""))
	h := keepCards([]json.RawMessage{card, ahead}, now)
	if w, _, _ := readCard(h.latest[pk]); w != isCard || h.left != 1 {
		t.Fatalf("an event ahead: %d, left %d", w, h.left)
	}
	edge := signed(t, sk, now+skew, cardKind, nil, cardContent(""))
	if w, _, _ := readCard(keepCards([]json.RawMessage{card, edge}, now).latest[pk]); w != isEmpty {
		t.Fatal("an event 5 minutes ahead is left out")
	}
	// An id that is not the hash, with a signature of the event: left out.
	var wrongID nostr.Event
	json.Unmarshal(later, &wrongID)
	wrongID.ID = strings.Repeat("0", 64)
	w, _ := json.Marshal(wrongID)
	h = keepCards([]json.RawMessage{card, w}, now)
	if got, _, _ := readCard(h.latest[pk]); got != isCard || h.left != 1 {
		t.Fatalf("a false id: %d, left %d", got, h.left)
	}
	// One event ahead from two relays is counted once.
	if h := keepCards([]json.RawMessage{ahead, ahead}, now); h.left != 1 {
		t.Fatalf("one event ahead from two relays: left %d", h.left)
	}
	// Step one: another kind, a false signature, a changed content and a
	// message that is no event are left out, and counted.
	other := signed(t, sk, now, 1, nil, cardContent(""))
	var forged nostr.Event
	json.Unmarshal(later, &forged)
	forged.Sig = strings.Repeat("0", 128)
	f, _ := json.Marshal(forged)
	var changed nostr.Event
	json.Unmarshal(later, &changed)
	changed.Content = cardContent(vectorAddr)
	c, _ := json.Marshal(changed)
	h = keepCards([]json.RawMessage{card, other, f, c, json.RawMessage(`"no event"`)}, now)
	if w, _, _ := readCard(h.latest[pk]); w != isCard || h.left != 4 {
		t.Fatalf("step one: %d, left %d", w, h.left)
	}
	// One event from two relays counts once. A copy with a false
	// signature does not stand for the true one.
	h = keepCards([]json.RawMessage{f, later, later}, now)
	if w, _, _ := readCard(h.latest[pk]); w != isEmpty || h.left != 1 {
		t.Fatalf("copies: %d, left %d", w, h.left)
	}
}

// TestCardForm holds the content to its bytes, and a card to no tag
// (3.3, step four).
func TestCardForm(t *testing.T) {
	sk, pk := testKey()
	for name, ev := range map[string]struct {
		tags    nostr.Tags
		content string
	}{
		"a tag":            {nostr.Tags{{"d", "bean-card"}}, cardContent(vectorAddr)},
		"a member twice":   {nil, `{"v":0,"v":0,"address":"` + vectorAddr + `"}`},
		"an unknown one":   {nil, `{"v":0,"address":"` + vectorAddr + `","name":"x"}`},
		"another order":    {nil, `{"address":"` + vectorAddr + `","v":0}`},
		"a space":          {nil, `{"v":0, "address":"` + vectorAddr + `"}`},
		"a false checksum": {nil, cardContent(vectorAddr[:len(vectorAddr)-1] + "q")},
		"upper case":       {nil, cardContent(strings.ToUpper(vectorAddr))},
		"version 1":        {nil, `{"v":1}`},
		"a line end":       {nil, emptyCard + "\n"},
	} {
		raw := signed(t, sk, 100, cardKind, ev.tags, ev.content)
		h := keepCards([]json.RawMessage{raw}, 100)
		if w, _, _ := readCard(h.latest[pk]); w != isOther || h.left != 0 {
			t.Errorf("%s: reads as %d, left %d", name, w, h.left)
		}
	}
}
