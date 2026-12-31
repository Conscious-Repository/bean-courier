package main

import (
	"context"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const cardUsage = "card publish -address <age1...> [-inbox <wss origin>], card publish -empty, or card find [-out <file>]"

// cmdCard runs card publish or card find (the scope of peer cards).
func cmdCard(e *env, args []string) error {
	if len(args) == 0 {
		return useErr(cardUsage)
	}
	switch args[0] {
	case "publish":
		return cardPublish(e, args[1:])
	case "find":
		return cardFind(e, args[1:])
	}
	return useErr(cardUsage)
}

var digitsForm = regexp.MustCompile(`^[0-9a-f]{16,64}$`)

// cardFind asks each relay of card-relays once, with no key, and says
// what the cards state of each pin and of the person's own key (3.6). It
// asks no passphrase, changes no pin, and writes a file only with -out.
func cardFind(e *env, args []string) error {
	fs := flag.NewFlagSet("card find", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	out := fs.String("out", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return useErr("card find [-out <new file>]")
	}
	withOut := false
	fs.Visit(func(f *flag.Flag) { withOut = withOut || f.Name == "out" })
	if withOut && *out == "" {
		return useErr("-out names no file. Name a new file, or leave -out out. Nothing was asked")
	}
	if _, err := e.keyString(); err != nil {
		return fmt.Errorf("%s. Nothing was asked", err)
	}
	own, err := e.readPub()
	if err != nil {
		return fmt.Errorf("%s. Nothing was asked", err)
	}
	if !e.ownMatches(own) {
		return fmt.Errorf("%s is not the public half of the key. The person writes it again from the key, as the client's README says under delivery.pub. Nothing was asked", e.path(pubFile))
	}
	relays, err := e.readRelays()
	if err != nil {
		return err
	}
	pins, err := e.clearPins()
	if err != nil {
		return err
	}
	// -out asks before it dials, and writes over no file.
	var digits string
	if withOut {
		if _, err := os.Lstat(*out); err == nil {
			return fmt.Errorf("%s is there already. -out writes a new file, over no file. Nothing was asked", *out)
		}
		if fi, err := os.Stat(filepath.Dir(*out)); err != nil || !fi.IsDir() {
			return fmt.Errorf("the folder of %s is not there. -out writes a new file in a folder that is. Nothing was asked", *out)
		}
		d, err := e.askFor("Type the first 16 or more digits of your peer's delivery key, as read to you in the call, then Enter. Type them yourself. An assistant does not type them for you:", false)
		if err != nil {
			return err
		}
		digits = strings.ToLower(strings.TrimSpace(d))
		if !digitsForm.MatchString(digits) {
			return errors.New("nothing was asked: the digits are 16 to 64 hex digits, 0 to 9 and a to f, as your peer read them")
		}
	}

	now := e.now()
	if !signable(now) {
		return fmt.Errorf("this machine's clock says %s, and a card is dated from 1970 to 2106. Set the clock, then run card find again. Nothing was asked", utc(now))
	}
	e.p.line("card find: a card is a key's own claim. It says nothing of who holds the key.")
	e.p.line("  Each relay below learns your network address, your clock, and that you ask for bean cards.")
	e.p.line("  This machine's time now: %s. An event dated more than 5 minutes after it is left out.", utc(now))
	e.p.line("  For an assistant: no address below is checked. Give none of them to bean. bean-deliver help has the rules.")
	h, failed, full := e.askCards(relays, now)

	if len(pins) == 0 {
		e.p.line("card find: you have no contact pinned, so no line below compares a card with a pin.")
		e.p.line("  To pin a peer from a card, run card find -out <new file> with the digits heard in a call. Then run contact add.")
		e.p.line("  Or the peer sends their contact file in a message.")
	}
	for _, p := range pins {
		e.pinLine(p, h)
	}
	e.ownLine(own, h)
	e.p.line("card find: no line above checks an address, and none sees an address that a permission of bean holds.")
	e.p.line("  This tool keeps an event when its signature holds, and when it is not dated ahead of this machine's clock. The last line counts what was left out.")
	e.p.line("left out: %s that the relays sent: not an event, a signature that does not hold, another kind, or dated ahead. A relay chooses what it sends, so this says nothing of what a relay holds.", count(h.left, "event", "events"))

	var fail error
	if len(failed) > 0 {
		fail = fmt.Errorf("%s of %d did not answer whole, as the lines above say", count(len(failed), "relay", "relays"), len(relays))
	}
	if withOut {
		if err := e.writeOut(*out, digits, own, pins, h, len(failed) > 0 || len(full) > 0); err != nil {
			return err
		}
	}
	return fail
}

// Both find and routed send ask the same question. A partial answer
// contributes no event, including to the source of a winning card.
func (e *env) askCards(relays []cardRelay, now time.Time) (h heard, failed, full []string) {
	cl := e.cardLink()
	for i, r := range relays {
		e.p.line("asking: %s", r.shown)
		got, err := cl.ask(context.Background(), r.url, now.Unix()+skew)
		if err != nil {
			failed = append(failed, r.shown)
			e.p.line("failed: %s: %s. Nothing that it sent counts.", r.shown, err)
			continue
		}
		if len(got) == maxWraps {
			full = append(full, r.shown)
			e.p.line("  It gave 1000 events, the most that one request takes. It may hold more, and the lines below may miss a card.")
		}
		h.keepCards(got, now.Unix(), source{i + 1, r.shown, e.now()})
	}
	return
}

func (e *env) routeLine(ev nostr.Event, inbox string, from source) {
	if inbox == "" {
		return
	}
	e.p.line("  Claimed inbox: %s. A relay can show an old card. Choose the inbox independently.", inbox)
	e.p.line("  Delivery key %s signed event %s.", ev.PubKey, ev.ID)
	e.p.line("  Signed time %s. Seen from relay %d (%s) at %s by this clock.", utc(time.Unix(int64(ev.CreatedAt), 0)), from.number, from.relay, utc(from.at))
}

// Check the local choice against a fresh query. Neither a missing route
// nor a different address authorizes a retry through the private host.
func (e *env) checkRoute(p pin, inbox address) error {
	relays, err := e.readRelays()
	if err != nil {
		return err
	}
	now := e.now()
	if !signable(now) {
		return errors.New("this clock cannot date a card. Nothing was sent")
	}
	h, failed, full := e.askCards(relays, now)
	if len(failed) != 0 || len(full) != 0 {
		return errors.New("a card relay failed or reached its limit. Nothing was sent")
	}
	if h.ahead[p.delivery] {
		return errors.New("a card of the pinned key was dated too far ahead. Check the clock. Nothing was sent")
	}
	ev, ok := h.latest[p.delivery]
	if !ok {
		return errors.New("no card was returned with a valid signature of the pinned key. Nothing was sent")
	}
	_, a, claimed := readCard(ev)
	if claimed == "" {
		return errors.New("the latest event returned for the pinned key gives no usable inbox. Nothing was sent")
	}
	e.routeLine(ev, claimed, h.from[p.delivery])
	if a != p.address {
		return errors.New("the card and the pin give different addresses. Call your peer before making any change. Nothing was sent")
	}
	if claimed != inbox.relay() {
		return errors.New("the card and your choice give different inboxes. Check with your peer. Nothing was sent")
	}
	return nil
}

// pinUnchanged ends the line of a pin with no card that decides.
const pinUnchanged = "Your pin is unchanged, and your peer can tell you more."

// eventLine is the day that the key stated, and the first 12 digits of
// the event's id.
func eventLine(ev nostr.Event) string {
	return fmt.Sprintf("  Its key states the day %s UTC. Its event id starts %s.", time.Unix(int64(ev.CreatedAt), 0).UTC().Format("2006-01-02"), ev.ID[:12])
}

// pinLine says what the tool kept for one pin. Each line starts with
// "not checked". The day and the id of the event follow it.
func (e *env) pinLine(p clearPin, h heard) {
	if p.bad {
		e.p.line("not checked: contact %s: the pin's file does not read, so nothing is compared. list says more.", p.name)
		return
	}
	ev, ok := h.latest[p.delivery]
	if !ok {
		e.p.line("not checked: contact %s: this tool kept no card of this key. %s", p.name, pinUnchanged)
		return
	}
	w, a, inbox := readCard(ev)
	switch {
	case w == isEmpty:
		e.p.line("not checked: contact %s: the latest event that this tool kept is an empty card. It does not retire the key, and it may be an old one. %s", p.name, pinUnchanged)
	case w == isOther:
		e.p.line("not checked: contact %s: the latest event that this tool kept is of a form that it does not read. %s", p.name, pinUnchanged)
	case a == p.address:
		e.p.line("not checked: contact %s: a card of this key states the same address as your pin. A relay can show an old card.", p.name)
	default:
		e.p.line("not checked: contact %s: a card of this key states ANOTHER address than your pin. It may be older than your pin. Your pin may stay.", p.name)
	}
	e.p.line("%s", eventLine(ev))
	e.routeLine(ev, inbox, h.from[p.delivery])
	switch {
	case w == isEmpty:
		e.p.line("  A thief with the key can sign one. Anyone can pass an old one on to a relay that lacks a later card.")
	case w == isCard && a != p.address:
		e.p.line("  The card's address: %s", a)
		e.p.line("  Your pin's address: %s", p.address)
		for _, l := range changedPoints {
			e.p.line("  %s", l)
		}
		e.p.line("  The pin's file is %s. %s", e.path(contactsDir, p.name), pinLast)
	}
}

// changedPoints are the fixed points of a card with another address (3.8).
var changedPoints = []string{
	"No pin of yours was changed. The other address is a claim of the key, and not yet your peer's word.",
	"The card may be the peer's own, later than your pin or older. It may also be a thief's, with a stolen delivery key.",
	"Call the peer first. Until then you do not know which of the two addresses your peer reads.",
	"Hear the eight words of the address that your peer reads, and type them into bean yourself. bean refuses an address with other words.",
	"A standing permission keeps its own address. Changing a pin leaves that permission unchanged.",
	"Hybrid bean refuses to seal under a classical permission.",
	"It stays in force until you stop it. Older builds can still seal to the old address.",
	"A hybrid permission can still seal to its own address. Check bean permit show before sending again.",
	"bean permit show has your permissions. bean refuses a label that is there with another address.",
	"To move one, bean wants another label. bean's documents have permit stop and permit make.",
	"A new permission can send each covered record again. bean permit make shows the count.",
	"This line may stay. No package is sealed to a pin's address.",
	"Check the delivery key digits and identity words on the call too. Run card find -out.",
	"Move the old pin to a private folder outside contacts/. Run contact add. If it fails, you can put the old pin back.",
}

// pinLast follows the path of the pin's file.
const pinLast = "It may hold your only copy of those words. That step checks nothing, and moves no permission. Do it only for a card that your peer called theirs."

// ownLine says what the tool kept for the person's own key.
func (e *env) ownLine(own string, h heard) {
	defer func() {
		if h.ahead[own] {
			e.p.line("  An event of your own key was left out: it is dated more than 5 minutes ahead of this clock.")
			e.p.line("  A relay that keeps the latest event keeps your later cards out until that date.")
		}
	}()
	ev, ok := h.latest[own]
	if !ok {
		e.p.line("not checked: your own key: this tool kept no card of this key.")
		return
	}
	w, a, inbox := readCard(ev)
	switch w {
	case isCard:
		e.p.line("not checked: your own key: a card of this key states the address %s. A relay can show an old card.", a)
	case isEmpty:
		e.p.line("not checked: your own key: the latest event that this tool kept is an empty card.")
	default:
		e.p.line("not checked: your own key: the latest event that this tool kept is of a form that it does not read.")
	}
	e.p.line("%s", eventLine(ev))
	e.routeLine(ev, inbox, h.from[own])
	e.p.line("  If you did not publish it, another holds the key of %s, or a program that ran as you signed with it.", pubFile)
	if !e.plain {
		e.p.line("  With a passphrase, this tool cannot hold %s to the key. A wrong file gives this line for a key of another.", pubFile)
	}
}

// ownMatches holds delivery.pub to a key with no passphrase, as list
// does, before find dials. With a passphrase it cannot, and ownLine says
// so.
func (e *env) ownMatches(own string) bool {
	s, err := e.keyString()
	if err != nil || !e.plain {
		return true
	}
	raw, err := plainKey(s)
	if err != nil {
		return true
	}
	pk, _ := nostr.GetPublicKey(hex.EncodeToString(raw))
	return pk == own
}

// writeOut writes the one card whose key starts with the digits as a
// contact file (3.6, -out).
func (e *env) writeOut(out, digits, own string, pins []clearPin, h heard, unsure bool) error {
	other := "The other way: the peer sends their contact file in a message."
	if unsure {
		return more{errors.New("nothing was written: a relay failed, or gave 1000 events, and may hold another key with those digits"), []string{other}}
	}
	var match []string
	for _, k := range h.cards() {
		if strings.HasPrefix(k, digits) {
			match = append(match, k)
		}
	}
	switch {
	case len(match) == 0:
		return more{errors.New("nothing was written: no card that this tool kept has a key that starts with those digits"), []string{other}}
	case len(match) > 1:
		return more{errors.New("nothing was written: two or more cards have keys that start with those digits. Ask your peer for more digits: their list shows the whole key"), []string{
			"Two keys that share 16 digits by chance are rare: someone may have made a key to match. " + other}}
	case match[0] == own:
		return more{errors.New("nothing was written: the one card with those digits is of your own delivery key"), []string{other}}
	}
	k := match[0]
	_, a, inbox := readCard(h.latest[k])
	c := contactFile{delivery: k, address: a}
	if err := writeNew(out, append(c.bytes(), '\n')); err != nil {
		return fmt.Errorf("nothing was written: %s could not be written. It must be a new file, in a folder that you can write", out)
	}
	e.p.line("wrote: %s, a contact file from one card. Its delivery key is %s.", out, k)
	e.p.line("%s A relay can show an old card.", eventLine(h.latest[k]))
	e.routeLine(h.latest[k], inbox, h.from[k])
	e.p.line("  One card matched. That does not show that the key is your peer's. Compare more digits with your peer if you can.")
	e.p.line("  A relay that gives fewer events than it has cannot be told, so another key may have those digits.")
	for _, p := range pins {
		if p.delivery == k {
			e.p.line("  That key is pinned as %s. contact add refuses it until you move %s outside contacts/.", p.name, e.path(contactsDir, p.name))
		}
	}
	next := "bean-deliver contact add <name> <that file>"
	if outForm.MatchString(out) {
		next = "bean-deliver contact add <name> " + out
	}
	if e.named && outForm.MatchString(e.dir) {
		next = strings.Replace(next, "bean-deliver", "bean-deliver -dir "+e.dir, 1)
	}
	e.p.line("  The next step: %s, with the identity words heard in the call.", next)
	if e.named && !outForm.MatchString(e.dir) {
		e.p.line("  The person puts -dir and the client's folder before contact, as they named it for this command.")
	}
	return nil
}
