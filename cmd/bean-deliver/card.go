package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/nbd-wtf/go-nostr"
)

// A card (the scope of peer cards, 3.2 and 3.3): an event of kind 19944
// with no tag, signed by the delivery key. Its content is held to its
// bytes: a card states one reader address, and an empty card states
// none. The form locks with nothing (bean's DECISIONS 366).
const (
	cardKind    = 19944
	cardHead    = `{"v":0,"address":"`
	routeHead   = `{"v":1,"address":"`
	routeMiddle = `","inbox":"`
	cardTail    = `"}`
	emptyCard   = `{"v":0}`
	skew        = 300 // seconds: the host's own allowance for a wrap ahead
)

// cardContent is the content of a card for an address, or of an empty
// card for "".
func cardContent(address string) string {
	if address == "" {
		return emptyCard
	}
	return cardHead + address + cardTail
}

func routeContent(address, inbox string) string {
	return routeHead + address + routeMiddle + inbox + cardTail
}

const maxAddress = 1959

// addressKind checks the spelling and length. Only the sealer checks
// the key inside. Encoding back as bech32 rules out bech32m and upper case.
func addressKind(s string) string {
	if len(s) > maxAddress {
		return ""
	}
	hrp, five, err := bech32.DecodeNoLimit(s)
	if err != nil {
		return ""
	}
	canonical, err := bech32.Encode(hrp, five)
	if err != nil || canonical != s {
		return ""
	}
	raw, err := bech32.ConvertBits(five, 5, 8, false)
	if err != nil {
		return ""
	}
	switch {
	case hrp == "age" && len(raw) == 32:
		return "classical"
	case hrp == "age1pq" && len(raw) == 1216:
		return "hybrid"
	}
	return ""
}

func recipient(s string) bool { return addressKind(s) != "" }

// signable says whether a time fits a card: whole seconds from 0 to
// 2^32, as the client's reader takes created_at (strict.go). The tool
// signs no card that it would not read back.
func signable(t time.Time) bool {
	u := t.Unix()
	return u >= 0 && u <= 1<<32
}

// signCard signs a card, or an empty card, at a time in whole seconds.
func signCard(sk string, at int64, content string) (nostr.Event, error) {
	ev := nostr.Event{Kind: cardKind, CreatedAt: nostr.Timestamp(at), Tags: nostr.Tags{}, Content: content}
	err := ev.Sign(sk)
	return ev, err
}

// What the event that decides for a key says (3.6, step four).
const (
	isCard  = iota // a card, with its address
	isEmpty        // an empty card
	isOther        // a form that this tool does not read
)

// readCard reads the form of one event that verified: no tag, and the
// content to its bytes.
func readCard(ev nostr.Event) (what int, address, inbox string) {
	if len(ev.Tags) != 0 {
		return isOther, "", ""
	}
	if ev.Content == emptyCard {
		return isEmpty, "", ""
	}
	body, ok := strings.CutSuffix(ev.Content, cardTail)
	if !ok {
		return isOther, "", ""
	}
	a, v0 := strings.CutPrefix(body, cardHead)
	if !v0 {
		body, ok = strings.CutPrefix(body, routeHead)
		if !ok {
			return isOther, "", ""
		}
		a, inbox, _ = strings.Cut(body, routeMiddle)
		if _, ok := parseInbox(inbox); !ok {
			return isOther, "", ""
		}
	}
	if !recipient(a) {
		return isOther, "", ""
	}
	return isCard, a, inbox
}

// One source of the deciding event. Number the configured relays in
// query order, since two of them may have the same redacted name.
type source struct {
	number int
	relay  string
	at     time.Time
}

// heard is what the tool kept of the relays' answers: the event that
// decides for each key, and the count of what it left out.
type heard struct {
	latest map[string]nostr.Event
	from   map[string]source
	seen   map[string]bool
	left   int
	ahead  map[string]bool // keys with an event left out as dated ahead
}

// keepCards takes the events of every relay that answered whole, by the four
// steps of 3.6. One: the event reads, is of the kind, and its id and its
// signature hold. Two: it is not dated ahead of now by more than skew.
// Three: the latest by created_at decides for its key, and with a tie
// the lowest id. Step four is readCard, on the one event that decides.
func (h *heard) keepCards(raws []json.RawMessage, now int64, from source) {
	if h.latest == nil {
		h.latest = map[string]nostr.Event{}
		h.from = map[string]source{}
		h.ahead = map[string]bool{}
		h.seen = map[string]bool{}
	}
	for _, raw := range raws {
		ev, err := readEvent(raw, true)
		if err != nil || ev.Kind != cardKind || !ev.CheckID() {
			h.left++
			continue
		}
		if ok, err := ev.CheckSignature(); !ok || err != nil {
			h.left++
			continue
		}
		if h.seen[ev.ID] {
			continue // one event from two relays is one event
		}
		h.seen[ev.ID] = true
		if int64(ev.CreatedAt) > now+skew {
			h.left++
			h.ahead[ev.PubKey] = true
			continue
		}
		if old, ok := h.latest[ev.PubKey]; ok && (old.CreatedAt > ev.CreatedAt || old.CreatedAt == ev.CreatedAt && old.ID < ev.ID) {
			continue
		}
		h.latest[ev.PubKey] = ev
		h.from[ev.PubKey] = from
	}
}

// cards gives the keys whose deciding event is a card, in order.
func (h heard) cards() []string {
	var ks []string
	for k, ev := range h.latest {
		if w, _, _ := readCard(ev); w == isCard {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	return ks
}
