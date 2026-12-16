package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip44"
)

// The three layers of a wrap, on nip44 (3.12). go-nostr's nip59 builds a
// seal with no tags, takes its jitter from math/rand, and checks no id on
// the way back, so the client does not use it.
//
//	rumor  kind 29945, five members, no tags, the notice as content
//	seal   kind 13, the rumor sealed by the sender's delivery key to the
//	       reader's, one expiration tag
//	wrap   kind 1059, the seal sealed by a key made for this wrap alone,
//	       one p tag and the same expiration tag
const (
	noticeKind = 29945
	keep       = 7 * 24 * time.Hour
	maxJitter  = 2 * 24 * 60 * 60 // seconds into the past, as run.sh
	maxBlob    = 64 << 20
	maxEvent   = 64 << 10 // one message on the socket, and one layer
)

// expiration is 7 days ahead, rounded up to a whole hour (S14), so that it
// does not give the time of the send.
func expiration(now time.Time) int64 {
	t := now.Add(keep).Unix()
	return (t + 3599) / 3600 * 3600
}

// past is a time up to two days back, from crypto/rand.
func past(now time.Time) (nostr.Timestamp, error) {
	j, err := rand.Int(rand.Reader, big.NewInt(maxJitter))
	if err != nil {
		return 0, err
	}
	return nostr.Timestamp(now.Unix() - j.Int64()), nil
}

// rumorJSON writes the rumor's five members in their order.
func rumorJSON(pk string, at int64, content []byte) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		PubKey    string     `json:"pubkey"`
		CreatedAt int64      `json:"created_at"`
		Kind      int        `json:"kind"`
		Tags      [][]string `json:"tags"`
		Content   string     `json:"content"`
	}{pk, at, noticeKind, [][]string{}, string(content)})
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), err
}

// buildWrap builds and signs the three layers. It fails before any upload
// when the reader's key is no point of the curve (S9).
func buildWrap(sk, pk, reader string, n notice, exp int64, now time.Time) (nostr.Event, error) {
	var w nostr.Event
	if !nostr.IsValidPublicKey(reader) || !n.valid() {
		return w, errors.New("the reader's delivery key is no key, or the notice is not of its form")
	}
	rumor, err := rumorJSON(pk, now.Unix(), n.bytes())
	if err != nil {
		return w, err
	}
	ck, err := nip44.GenerateConversationKey(reader, sk)
	if err != nil {
		return w, err
	}
	sealed, err := nip44.Encrypt(string(rumor), ck)
	if err != nil {
		return w, err
	}
	expTag := strconv.FormatInt(exp, 10)
	at, err := past(now)
	if err != nil {
		return w, err
	}
	s := nostr.Event{Kind: nostr.KindSeal, CreatedAt: at, Tags: nostr.Tags{{"expiration", expTag}}, Content: sealed}
	if err := s.Sign(sk); err != nil {
		return w, err
	}
	sealJSON, err := s.MarshalJSON()
	if err != nil {
		return w, err
	}
	one := nostr.GeneratePrivateKey() // made for this wrap, and dropped
	if len(one) != 64 {
		return w, errors.New("the random source failed")
	}
	ck, err = nip44.GenerateConversationKey(reader, one)
	if err != nil {
		return w, err
	}
	wrapped, err := nip44.Encrypt(string(sealJSON), ck)
	if err != nil {
		return w, err
	}
	if at, err = past(now); err != nil {
		return w, err
	}
	w = nostr.Event{Kind: nostr.KindGiftWrap, CreatedAt: at, Tags: nostr.Tags{{"p", reader}, {"expiration", expTag}}, Content: wrapped}
	return w, w.Sign(one)
}

// opened is what a wrap gives when each layer holds. id and exp are set
// as soon as the wrap's id and signature hold.
type opened struct {
	id     string // the wrap's
	exp    int64
	sender string // the seal's key, which is the rumor's
	n      notice
}

// refusal is the class of a notice that ended with no package (R30).
type refusal int

const (
	rForm        refusal = iota // not well formed
	rExpired                    // by this machine's clock
	rNotMine                    // the p tag is another key
	rNoOpen                     // a layer does not open with the delivery key
	rForged                     // the seal's key is not the rumor's
	rStranger                   // the seal's key is pinned by no contact
	rShareSeen                  // the contact and the share id are on seen-shares
	rStore                      // the store was not chosen for this run
	rStoreFailed                // the chosen store did not serve the stated bytes
	rSize                       // bytes matching the digest contradict the stated size
	rOversize                   // only the stated size plus one byte was read
	rGone                       // 404
	rNoAnswer                   // no answer to the fetch
	rHostRefused                // another code
	rOtherBytes                 // bytes of another size or hash
	rThereOther                 // a file of that name with other bytes
	rUnwritten                  // the write failed
)

func (r refusal) Error() string { return "refused" }

// checkWrap reads a wrap from the relay (R9 to R13). The wrap that it
// gives has an id that is its hash, and a signature that holds.
func checkWrap(raw []byte, me string, now int64) (nostr.Event, int64, error) {
	var w nostr.Event
	if len(raw) > maxEvent {
		return w, 0, rForm
	}
	w, err := readEvent(raw, true)
	if err != nil || w.Kind != nostr.KindGiftWrap {
		return w, 0, rForm
	}
	p, exp, ok := twoTags(w.Tags)
	if !ok {
		return w, 0, rForm
	}
	if p != me {
		return w, 0, rNotMine
	}
	if !w.CheckID() {
		return w, 0, rForm
	}
	if ok, _ := w.CheckSignature(); !ok {
		return w, 0, rForm
	}
	if exp <= now {
		return w, 0, rExpired
	}
	return w, exp, nil
}

// openLayers opens the seal and the rumor of a wrap that checkWrap gave
// (R15 to R21). The opened that it gives holds the wrap's id and
// expiration, also with a refusal.
func openLayers(w nostr.Event, exp int64, sk string) (opened, error) {
	o := opened{id: w.ID, exp: exp}
	sealJSON, err := open44(w.Content, sk, w.PubKey)
	if err != nil {
		return o, rNoOpen
	}
	s, err := readEvent([]byte(sealJSON), true)
	if err != nil || s.Kind != nostr.KindSeal || len(s.Tags) != 1 || len(s.Tags[0]) != 2 ||
		s.Tags[0][0] != "expiration" || s.Tags[0][1] != strconv.FormatInt(exp, 10) || !s.CheckID() {
		return o, rForm
	}
	if ok, _ := s.CheckSignature(); !ok {
		return o, rForm
	}
	rumorText, err := open44(s.Content, sk, s.PubKey)
	if err != nil {
		return o, rNoOpen
	}
	r, err := readEvent([]byte(rumorText), false)
	if err != nil || r.Kind != noticeKind || len(r.Tags) != 0 {
		return o, rForm
	}
	if r.PubKey != s.PubKey {
		return o, rForged
	}
	n, err := readNotice([]byte(r.Content))
	if err != nil {
		return o, rForm
	}
	o.sender, o.n = s.PubKey, n
	return o, nil
}

// twoTags reads exactly one p tag and one expiration tag of a wrap.
func twoTags(tags nostr.Tags) (p string, exp int64, ok bool) {
	if len(tags) != 2 {
		return "", 0, false
	}
	for _, t := range tags {
		switch {
		case len(t) != 2:
			return "", 0, false
		// A p of another form is not the reader's own key, which checkWrap
		// holds it to.
		case t[0] == "p":
			p = t[1]
		case t[0] == "expiration" && wholeForm.MatchString(t[1]):
			exp, _ = strconv.ParseInt(t[1], 10, 64)
		default:
			return "", 0, false
		}
	}
	// Two p tags leave no expiration, and two expirations no p: each is
	// a wrap of no form, and no wrap for another key or a past one.
	return p, exp, p != "" && exp > 0
}

func open44(content, sk, from string) (string, error) {
	ck, err := nip44.GenerateConversationKey(from, sk)
	if err != nil {
		return "", rNoOpen
	}
	// What opens is shorter than the wrap that held it, so no cap of its
	// own is needed: the wrap is 64 KiB at most.
	s, err := nip44.Decrypt(content, ck)
	if err != nil {
		return "", rNoOpen
	}
	return s, nil
}
