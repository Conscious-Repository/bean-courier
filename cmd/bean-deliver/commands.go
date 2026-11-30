package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// cmdInit makes the delivery key, and asks twice for its passphrase
// (3.8). Lap two: -plain.
func cmdInit(e *env, args []string) error {
	if len(args) != 0 {
		return useErr("init takes no argument")
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return fmt.Errorf("the folder %s could not be made", e.dir)
	}
	if _, err := os.Stat(e.path(keyFile)); err == nil {
		return fmt.Errorf("there is a delivery key in %s already. A new key needs a new folder, and a new contact file to each peer", e.dir)
	}
	first, err := e.askFor(fmt.Sprintf("Choose a passphrase for the new delivery key in %s. Type it only at a terminal that no assistant reads, never in a chat. Nothing brings a lost passphrase back: a lost one means a new delivery key, and a new contact file to each peer. Type it, then Enter:", e.dir), true)
	if err != nil {
		return err
	}
	if first == "" {
		return errors.New("no key was made: the passphrase is empty")
	}
	again, err := e.askFor("Type the passphrase again, then Enter:", true)
	if err != nil {
		return err
	}
	if again != first {
		return errors.New("no key was made: the two passphrases are not the same")
	}
	factor := e.factor
	if factor == 0 {
		factor = writeFactor
	}
	enc, _, pk, err := makeKey(first, factor)
	if err != nil {
		return err
	}
	if err := writeNew(e.path(keyFile), []byte(enc+"\n")); err != nil {
		return fmt.Errorf("no key was made: %s could not be written", e.path(keyFile))
	}
	if err := writeNew(e.path(pubFile), []byte(pk+"\n")); err != nil {
		os.Remove(e.path(keyFile))
		return fmt.Errorf("no key was made: %s could not be written", e.path(pubFile))
	}
	e.p.line("made: a delivery key in %s, sealed with your passphrase", e.dir)
	e.p.line("  its public half: %s", pk)
	e.p.line("  The passphrase is read as NFKC, as NIP-49 says. bean's key file takes the bytes as typed.")
	e.p.line("  So one passphrase with an accent can open one and not the other.")
	return nil
}

// cmdHost reads the host's address at a prompt with no echo, and stores
// it sealed (3.9). Like every command of this client, it writes over no
// file: a host on record is refused before any prompt.
func cmdHost(e *env, args []string) error {
	if len(args) != 0 {
		return useErr("host takes no argument: it asks for the address at the terminal")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	if _, err := os.Lstat(e.path(hostFile)); err == nil {
		return fmt.Errorf("there is a host on record in %s. To replace it, move that file away, then run bean-deliver host again. Nothing was changed", e.path(hostFile))
	}
	line, err := e.askFor("Paste the host's address, the wss:// line or the https:// line that the operator gave, then Enter. Nothing shows as you paste:", true)
	if err != nil {
		return err
	}
	a, err := parseAddress(strings.TrimSpace(line))
	if err != nil {
		return err
	}
	e.p.secret = a.secret
	sk, pk, err := e.openKey(e.passPrompt(a.shown()))
	if err != nil {
		return err
	}
	if err := writeHost(e, sk, pk, a); err != nil {
		return errors.New("the host file could not be written")
	}
	e.p.line("host: %s, sealed to the delivery key in %s", a.shown(), e.path(hostFile))
	return nil
}

// cmdMe writes the person's own contact file. It asks nothing.
func cmdMe(e *env, args []string) error {
	fs := flag.NewFlagSet("me", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("address", "", "")
	out := fs.String("out", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *addr == "" || *out == "" {
		return useErr("me -address <your age1 address> -out <file>")
	}
	pk, err := e.readPub()
	if err != nil {
		return fmt.Errorf("%s. Run bean-deliver init first", err)
	}
	c := contactFile{delivery: pk, address: *addr}
	if _, err := readContact(c.bytes()); err != nil {
		return useErr("the address is not an age1 address of bean")
	}
	if err := writeNew(*out, append(c.bytes(), '\n')); err != nil {
		return fmt.Errorf("%s could not be written. It must be a new file", *out)
	}
	e.p.line("wrote: %s, your contact file. Send it to your peer by any message.", *out)
	e.p.line("  The first 16 digits of your delivery key: %s", pk[:16])
	return nil
}

// cmdContact pins a peer, after the person types the identity words
// (3.7). A delivery key that is pinned already, and the person's own, are
// refused: receive names a sender by the one pin of its key.
func cmdContact(e *env, args []string) error {
	if len(args) != 3 || args[0] != "add" {
		return useErr("contact add <name> <file>")
	}
	name, file := args[1], args[2]
	if !nameForm.MatchString(name) {
		return useErr("a name is 1 to 32 letters, digits, - and _")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	if _, err := os.Lstat(e.path(contactsDir, name)); err == nil {
		return fmt.Errorf("the name %s is taken: %s is there. To unpin, remove that file", name, e.path(contactsDir, name))
	}
	b, err := readSmall(file, maxNotice+1)
	if err != nil {
		return fmt.Errorf("%s could not be read as a contact file", file)
	}
	b = bytes.TrimRight(b, "\r\n") // a file saved with CRLF, or with blank lines after it
	c, err := readContact(b)
	if err != nil {
		return fmt.Errorf("%s is not a contact file: three members, v, delivery and address, and a delivery key that is a point of the curve", file)
	}
	// The person's own key is refused before any prompt, by delivery.pub,
	// and again below by the key itself.
	if own, err := e.readPub(); err != nil {
		return err
	} else if c.delivery == own {
		return errors.New("nothing was pinned: that is your own delivery key")
	}
	e.p.line("contact: %s has the delivery key %s", name, c.delivery)
	e.p.line("  and the address %s", c.address)
	e.p.line("  The first 16 digits of the delivery key: %s", c.delivery[:16])
	w, err := e.askFor(fmt.Sprintf("Type the eight identity words of %s that you heard in the call, in lower case with one space between them, then Enter:", name), false)
	if err != nil {
		return err
	}
	w = strings.Join(strings.Fields(w), " ")
	if !wordsForm.MatchString(w) {
		return errors.New("nothing was pinned: the identity words are eight words in lower case")
	}
	sk, pk, err := e.openKey(e.passPrompt(hostName(e)))
	if err != nil {
		return err
	}
	if c.delivery == pk {
		return errors.New("nothing was pinned: that is your own delivery key")
	}
	pins, err := openPins(e, sk, pk)
	if err != nil {
		return err
	}
	for _, q := range pins {
		if q.delivery == c.delivery {
			return fmt.Errorf("nothing was pinned: that delivery key is pinned already, as %s. To pin it under a new name, remove %s first", q.name, e.path(contactsDir, q.name))
		}
	}
	p := pin{name: name, delivery: c.delivery, address: c.address, at: e.now().Unix(), words: w}
	if err := writePin(e, sk, pk, p); err != nil {
		return fmt.Errorf("nothing was pinned: %s could not be written", e.path(contactsDir, name))
	}
	e.p.line("pinned: %s, in %s", name, e.path(contactsDir, name))
	return nil
}
