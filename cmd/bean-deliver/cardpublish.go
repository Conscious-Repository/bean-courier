package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
)

// cardPoints are the fixed points of the screen of a card (3.5).
var cardPoints = []string{
	"A card is public and stays. Anyone can copy it. card publish -empty later replaces it only on a relay that keeps only your newest event.",
	"It says that this key is used with bean, a tool for health records. On the relay of a group, it can say more of you.",
	"A relay sees your network address when you publish.",
	"Your delivery key becomes public. Anyone who holds your host's address can then send notices to it.",
	"This tool tells no peer of a card. bean seals only to an address whose eight words it was given. So tell each peer your address words in a call.",
	"A peer's card find asks only the relays that the peer wrote down.",
	"A card that is dated ahead can keep your later cards out on a relay. Hold the time above against a clock that you trust.",
	"Your host's operator can tie this address to the deliveries of this key.",
	"After a change of address, keep the old reader's key file until each peer has moved. A sender may seal to the old address until then.",
	"Hold the address above against your key file. bean address -key <file> prints its address again.",
	"Keep each relay's line in card-relays. A relay whose line you take out is not asked when you publish an empty card.",
	"If you lose the key or its passphrase, nothing replaces this card.",
}

// emptyPoints are the four points of the screen of an empty card.
var emptyPoints = []string{
	"This is a request. A relay that keeps only your newest event gives the empty card, unless it holds a card of this key with a later date. Each copy of the card stays.",
	"An empty card is public too, and says that this key is used with bean. A relay that never had your card learns the key by it. Anyone who holds your host's address can then send notices to that key.",
	"A relay whose line you took out is not asked, and may keep the card. A relay sees your network address.",
	"Hold the time above against a clock that you trust. An empty card that is dated ahead keeps your later cards out on a relay.",
}

// cardPublish signs a card, or an empty card, with the delivery key, and
// sends it to each relay of card-relays in turn (3.5). It needs a
// terminal and the typed word publish, with either kind of key.
func cardPublish(e *env, args []string) error {
	fs := flag.NewFlagSet("card publish", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("address", "", "")
	empty := fs.Bool("empty", false, "")
	var inbox string
	fs.Func("inbox", "", func(s string) error {
		if _, ok := parseInbox(s); !ok || inbox != "" {
			return errors.New(inboxUse)
		}
		inbox = s
		return nil
	})
	use := useErr("card publish -address <your age1 address> [-inbox <public wss:// origin without a path>], or card publish -empty to ask each relay to stop giving your card")
	if fs.Parse(args) != nil || fs.NArg() != 0 || (*empty && inbox != "") {
		return use
	}
	withAddr := false
	fs.Visit(func(f *flag.Flag) { withAddr = withAddr || f.Name == "address" })
	if withAddr == *empty || (withAddr && *addr == "") {
		return use
	}
	// Before any prompt: the key, delivery.pub, the address and each line.
	if err := e.needKey(); err != nil {
		return err
	}
	shown, err := e.readPub()
	if err != nil {
		return err
	}
	if withAddr && !recipient(*addr) {
		return useErr("the address is not a real age recipient. Use the lower case address from bean address, 62 characters for classical or 1959 for hybrid. Nothing was signed")
	}
	relays, err := e.readRelays()
	if err != nil {
		return err
	}
	if !signable(e.now()) {
		return clockErr(e.now())
	}

	points := cardPoints
	if *empty {
		e.p.line("card publish: this asks each relay below to stop giving your card. It makes public, for good:")
		points = emptyPoints
	} else {
		e.p.line("card publish: this makes public, on each relay below, for good:")
	}
	e.p.line("  your delivery key: %s, by %s", shown, e.path(pubFile))
	if !*empty {
		e.p.line("  the address: %s", *addr)
		if inbox != "" {
			e.p.line("  public inbox: %s", inbox)
			e.p.line("  Anyone can link this inbox to your key and address and try to send notices. Copies can last forever.")
			e.p.line("  Older clients cannot read this card. A later address card without -inbox withdraws the route only where it replaces this one.")
		}
	}
	e.p.line("  this machine's time now: %s. The event is dated by this clock when it is signed.", utc(e.now()))
	for _, r := range relays {
		e.p.line("  relay: %s", r.shown)
	}
	for _, l := range points {
		e.p.line("  %s", l)
	}
	w, err := e.askFor("To publish it, type the word publish yourself, then Enter. An assistant does not type it for you:", false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(w) != "publish" {
		return errors.New("nothing was signed: the word typed was not publish")
	}
	sk, pk, err := e.openKey(fmt.Sprintf("Card. Type the passphrase of the delivery key in %s, then Enter. Type it only at a terminal that no assistant reads, never in a chat:", e.dir))
	if err != nil {
		return err
	}
	// The key that the screen showed is the key of the event.
	if pk != shown {
		return fmt.Errorf("the delivery key is not the key that the screen showed: %s changed during the run. Nothing was signed", pubFile)
	}
	content := cardContent(*addr)
	if inbox != "" {
		content = routeContent(*addr, inbox)
	}
	at := e.now()
	if !signable(at) {
		return clockErr(at)
	}
	ev, err := signCard(sk, at.Unix(), content)
	if err != nil {
		return errors.New("the event could not be signed. Nothing was signed")
	}
	e.p.line("signed: an event of the key %s, dated %s. Its id is %s.", ev.PubKey, utc(at), ev.ID)

	cl := e.cardLink()
	var ok []string
	public, took := false, false
	for _, r := range relays {
		e.p.line("asking: %s", r.shown)
		got, why := cl.put(context.Background(), r.url, ev)
		switch got {
		case putOK:
			ok = append(ok, r.shown)
			public, took = true, true
			e.p.line("OK: %s: the relay answered OK. That is its word that it took the event. It may still give readers an older card, or none.", r.shown)
		case putRefused:
			if strings.Contains(why, "auth-required") {
				why += ". This tool answers no AUTH"
			}
			public = true
			e.p.line("NOT published: %s: %s.", r.shown, why)
			e.p.line("  The relay said no after it got the event. It may keep it all the same.")
			if strings.Contains(why, "replaced:") {
				e.p.line("  It may hold a later event of this key. Check this machine's clock, then run card find.")
			}
		case putAway:
			e.p.line("NOT published: %s: %s.", r.shown, why)
			e.p.line("  The relay was not reached, and did not get the event.")
		default:
			public, took = true, true
			e.p.line("not known: %s: %s. The relay may hold the event, or not.", r.shown, why)
		}
	}
	if len(ok) > 0 {
		e.p.line("card publish: each of these relays answered OK, its word that it took the event: %s.", strings.Join(ok, ", "))
	} else {
		e.p.line("card publish: no relay said that it took the event.")
	}
	if public {
		e.p.line("  Count the event as public from now on.")
	}
	e.p.line("  Run card find to see what your relays give for your key. A relay that hides the card shows none there too.")
	e.p.line("  card find shows the first 12 digits of an event's id. Those of this event are %s. They name an event to the eye, and show nothing of who made it.", ev.ID[:12])
	e.p.line("  A relay that is not in your file now was not asked, and keeps what it had of this key.")
	switch {
	case *empty:
		e.p.line("  Each copy of the card stays.")
	case took:
		e.p.line("  Tell your peer the first 16 digits of your delivery key: %s.", pk[:16])
		e.p.line("  Your peer needs your identity words and your address words in the same call.")
	}
	if n := len(relays) - len(ok); n > 0 {
		return fmt.Errorf("%s of %d did not answer OK, as the lines above say", count(n, "relay", "relays"), len(relays))
	}
	return nil
}

// clockErr refuses a clock that no card can hold.
func clockErr(t time.Time) error {
	return fmt.Errorf("this machine's clock says %s, and a card is dated from 1970 to 2106. Set the clock, then run card publish again. Nothing was signed", utc(t))
}

// utc is a time in UTC, to the second.
func utc(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05 UTC") }
