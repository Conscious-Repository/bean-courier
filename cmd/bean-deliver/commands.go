package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nbd-wtf/go-nostr"
)

// cmdInit makes the delivery key, and asks twice for its passphrase
// (3.8). With -plain it makes a key with no passphrase, as the person's
// own choice, after they type the word plain.
//
// It writes delivery.pub first, and the key last. A stop between the two
// leaves a public half with no key, which the next init names, and no key
// that no command takes.
func cmdInit(e *env, args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	plain := fs.Bool("plain", false, "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return useErr("init takes no argument")
	}
	// The folder is made only after the answers: with no terminal, init
	// makes nothing.
	for _, f := range []string{keyFile, plainFile} {
		if _, err := os.Lstat(e.path(f)); err == nil {
			return fmt.Errorf("there is a delivery key in %s already. A new key needs a new folder, and a new contact file to each peer", e.dir)
		}
	}
	if _, err := os.Lstat(e.path(pubFile)); err == nil {
		return fmt.Errorf("there is a %s in %s with no key: a stop of an earlier init may have left it. The person moves it away, then runs bean-deliver init again, at their own terminal", pubFile, e.dir)
	}
	var enc, pk, file string
	if *plain {
		w, err := e.askFor(fmt.Sprintf("This makes a delivery key with no passphrase, in %s. Any program that runs as you can then read the key, the host's address, each contact with its delivery key, address and identity words, and the keys of your uploads. It can send, receive and take back under this key. No package opens without bean's key file. There is no way back to a passphrase but a new init in a new folder, and a new contact file to each peer. Type it yourself. An assistant does not type it for you. To make it, type the word plain, then Enter:", e.path(plainFile)), false)
		if err != nil {
			return err
		}
		if strings.TrimSpace(w) != "plain" {
			return errors.New("no key was made: the word typed was not plain")
		}
		sk := nostr.GeneratePrivateKey()
		var err2 error
		pk, err2 = nostr.GetPublicKey(sk)
		if len(sk) != 64 || err2 != nil {
			return errors.New("no key was made: the random source failed")
		}
		if enc, err2 = nsec(sk); err2 != nil {
			return errors.New("no key was made")
		}
		file = plainFile
	} else {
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
		if enc, _, pk, err = makeKey(first, factor); err != nil {
			return err
		}
		file = keyFile
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return fmt.Errorf("no key was made: the folder %s could not be made", e.dir)
	}
	if err := writeNew(e.path(pubFile), []byte(pk+"\n")); err != nil {
		return fmt.Errorf("no key was made: %s could not be written", e.path(pubFile))
	}
	if err := writeKey(e.path(file), []byte(enc+"\n")); err != nil {
		os.Remove(e.path(pubFile))
		return fmt.Errorf("no key was made: %s could not be written", e.path(file))
	}
	if *plain {
		e.p.line("made: a delivery key in %s, with no passphrase", e.path(plainFile))
		e.p.line("  its public half: %s", pk)
		e.p.line("  Ordinary send, receive and take-back now ask nothing. Only you run send -write, host and contact add at a terminal.")
		e.p.line("  To change your mind: a new init in a new folder, and a new contact file to each peer.")
		e.p.line("  %s", plainCard)
		return nil
	}
	e.p.line("made: a delivery key in %s, sealed with your passphrase", e.dir)
	e.p.line("  its public half: %s", pk)
	e.p.line("  The passphrase is read as NFKC, as NIP-49 says. bean's key file takes the bytes as typed.")
	e.p.line("  So one passphrase with an accent can open one and not the other.")
	return nil
}

// plainCard is the fact of a key with no passphrase for cards, and the
// rule beside it (the scope of peer cards, 3.5).
const plainCard = "A program that runs as you can publish a card under this key, for good, with this tool or another. An assistant must never do so."

// writeKey is writeNew. A test plays a key file that is not written.
var writeKey = writeNew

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
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Lstat(e.path(hostFile)); err == nil {
		return fmt.Errorf("there is a host on record in %s. To replace it, the person moves that file away under another name, then runs bean-deliver host again, at their own terminal. Nothing was changed", e.path(hostFile))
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
	if e.plain {
		e.p.line("host: %s, in clear in %s, since the delivery key has no passphrase", a.shown(), e.path(hostFile))
	} else {
		e.p.line("host: %s, sealed to the delivery key in %s", a.shown(), e.path(hostFile))
	}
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
	if _, err := e.keyString(); err != nil {
		return fmt.Errorf("%s. Nothing was written", err)
	}
	pk, err := e.readPub()
	if err != nil {
		return fmt.Errorf("%s. Nothing was written", err)
	}
	c := contactFile{delivery: pk, address: *addr}
	if !recipient(*addr) {
		return useErr("the address is not an age1 address of bean")
	}
	if err := writeNew(*out, append(c.bytes(), '\n')); err != nil {
		return fmt.Errorf("%s could not be written. It must be a new file", *out)
	}
	e.p.line("wrote: %s, your contact file. The person sends it to their peer by any message.", *out)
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
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	// A name that is taken, also in another letter case: on a disk that
	// folds case, Bob and bob are one file.
	names, err := e.pinNames()
	if err != nil {
		return err
	}
	for n := range names {
		if strings.EqualFold(n, name) {
			return fmt.Errorf("the name %s is taken: %s is there. To unpin, the person removes that file", name, e.path(contactsDir, n))
		}
	}
	if err := e.needPins(); err != nil {
		return err
	}
	b, err := readSmall(file, maxContact+2) // room for CRLF
	if err != nil {
		return fmt.Errorf("%s could not be read as a contact file", file)
	}
	b = bytes.TrimRight(b, "\r\n") // a file saved with CRLF, or with blank lines after it
	c, err := readContact(b)
	if err != nil {
		return fmt.Errorf("%s is not a contact file: expected v, delivery and address. Check the delivery key and the classical or hybrid age address", file)
	}
	// The person's own key is refused before any prompt, by delivery.pub,
	// which openKey holds to the key itself.
	if own, err := e.readPub(); err != nil {
		return err
	} else if c.delivery == own {
		return errors.New("nothing was pinned: that is your own delivery key")
	}
	e.p.line("contact: %s has the delivery key %s", name, c.delivery)
	e.p.line("  and the %s address %s", addressKind(c.address), c.address)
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
	pins, err := openPins(e, sk, pk)
	if err != nil {
		return err
	}
	for _, q := range pins {
		if q.delivery == c.delivery {
			return fmt.Errorf("nothing was pinned: that delivery key is pinned already, as %s. To pin it under a new name, the person removes %s first", q.name, e.path(contactsDir, q.name))
		}
	}
	p := pin{name: name, delivery: c.delivery, address: c.address, at: e.now().Unix(), words: w}
	if err := writePin(e, sk, pk, p); err != nil {
		return fmt.Errorf("nothing was pinned: %s could not be written", e.path(contactsDir, name))
	}
	e.p.line("pinned: %s, in %s", name, e.path(contactsDir, name))
	return nil
}
