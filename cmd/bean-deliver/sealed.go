package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/nbd-wtf/go-nostr/nip44"
)

// A sealed line is NIP-44 from the delivery key to its own public half
// (3.2). After the passphrase the client reads only the sealed lines, and
// refuses a file whose clear line says another thing.

// After init -plain the host and pins use clear text (3.8). The second line holds the
// same text in clear.
func (e *env) seal(sk, pk, text string) (string, error) {
	if e.plain {
		return text, nil
	}
	return seal(sk, pk, text)
}

func (e *env) unseal(sk, pk, line string) (string, error) {
	if e.plain {
		return line, nil
	}
	return unseal(sk, pk, line)
}

func seal(sk, pk, plain string) (string, error) {
	ck, err := nip44.GenerateConversationKey(pk, sk)
	if err != nil {
		return "", err
	}
	return nip44.Encrypt(plain, ck)
}

func unseal(sk, pk, sealed string) (string, error) {
	ck, err := nip44.GenerateConversationKey(pk, sk)
	if err != nil {
		return "", err
	}
	return nip44.Decrypt(sealed, ck)
}

const (
	maxHostFile = 4 << 10
	maxPinFile  = 8 << 10 // the address occurs in both lines
)

// twoLines reads a file of a clear line and a sealed line.
func twoLines(path string, limit int64) (clear, sealed string, err error) {
	ls, err := lines(path, limit)
	if err != nil || len(ls) != 2 {
		return "", "", errors.New("not two lines")
	}
	return ls[0], ls[1], nil
}

// The host file: https://<name>[:port] in clear, and the whole address
// sealed (3.9). The client dials the name inside the sealed line.

func writeHost(e *env, sk, pk string, a address) error {
	s, err := e.seal(sk, pk, a.blob())
	if err != nil {
		return err
	}
	return writeNew(e.path(hostFile), []byte(a.base+"\n"+s+"\n"))
}

// hostBase is the clear line. It is no truth. Anyone who can write the
// folder can write it, so it is used only in the base form of an address,
// and an escape never reaches the terminal. take-back holds each line of
// uploads to it before the prompt, and to the sealed line after it.
func hostBase(e *env) string {
	clear, _, err := twoLines(e.path(hostFile), maxHostFile)
	if err != nil || !baseForm.MatchString(clear) {
		return ""
	}
	return clear
}

// hostName is the clear line as it is shown, for a prompt and for list.
func hostName(e *env) string {
	if b := hostBase(e); b != "" {
		return b + "/…"
	}
	return ""
}

// A public inbox never needs the private host file, even for a prompt.
func (e *env) relayName(inbox address, verb string) (string, error) {
	if inbox.base != "" {
		return inbox.relay(), nil
	}
	if err := e.needHost(verb); err != nil {
		return "", err
	}
	return hostName(e), nil
}

func (e *env) openRelay(inbox address, sk, pk string) (address, error) {
	if inbox.base != "" {
		return inbox, nil
	}
	return openHost(e, sk, pk)
}

func openHost(e *env, sk, pk string) (address, error) {
	clear, sealed, err := twoLines(e.path(hostFile), maxHostFile)
	if err != nil {
		return address{}, fmt.Errorf("the host file %s does not read as two lines. The person moves it away under another name, then runs bean-deliver host again, at their own terminal. Nothing was %s", e.path(hostFile), e.verb)
	}
	plain, err := e.unseal(sk, pk, sealed)
	if err != nil {
		return address{}, fmt.Errorf("the sealed line of the host file does not open with the delivery key. The person moves %s away under another name, then runs bean-deliver host again, at their own terminal. Nothing was %s", e.path(hostFile), e.verb)
	}
	a, err := parseAddress(plain)
	if err != nil || a.base != clear {
		return address{}, fmt.Errorf("the clear line of the host file says another thing than its sealed line. The person moves %s away under another name, then runs bean-deliver host again, at their own terminal. Nothing was %s", e.path(hostFile), e.verb)
	}
	return a, nil
}

// A pin (3.7): contacts/<name> holds the delivery key and the address in
// clear, for list. The sealed line holds the name, both again, the time of
// the pin and the eight identity words.

var (
	nameForm  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	wordsForm = regexp.MustCompile(`^[a-z]+( [a-z]+){7}$`)
)

type pin struct {
	name     string
	delivery string
	address  string
	at       int64
	words    string
}

func (p pin) sealedText() string {
	return fmt.Sprintf("%s %s %s %d %s", p.name, p.delivery, p.address, p.at, p.words)
}

func writePin(e *env, sk, pk string, p pin) error {
	s, err := e.seal(sk, pk, p.sealedText())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.path(contactsDir), 0o700); err != nil {
		return err
	}
	return writeNew(e.path(contactsDir, p.name), []byte(p.delivery+" "+p.address+"\n"+s+"\n"))
}

func openPin(e *env, sk, pk, name string) (pin, error) {
	refused := fmt.Errorf("the pin %s does not hold: its sealed line does not open, or its clear line says another thing. The person removes that file, and adds the contact again at their own terminal, with the eight words from a new call. Nothing was %s", e.path(contactsDir, name), e.verb)
	clear, sealed, err := twoLines(e.path(contactsDir, name), maxPinFile)
	if err != nil {
		return pin{}, refused
	}
	plain, err := e.unseal(sk, pk, sealed)
	if err != nil {
		return pin{}, refused
	}
	f := strings.SplitN(plain, " ", 5)
	if len(f) != 5 || f[0] != name || clear != f[1]+" "+f[2] || !wordsForm.MatchString(f[4]) {
		return pin{}, refused
	}
	at, err := strconv.ParseInt(f[3], 10, 64)
	if err != nil {
		return pin{}, refused
	}
	return pin{name: f[0], delivery: f[1], address: f[2], at: at, words: f[4]}, nil
}

// openPins opens every pin. One that does not hold stops the command. No
// contacts folder is no pin. A folder that does not read stops it too.
func openPins(e *env, sk, pk string) ([]pin, error) {
	ds, err := os.ReadDir(e.path(contactsDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the folder %s could not be read as a folder of pins. The person looks at it: it is a folder of the person's own, mode 0700. Nothing was %s", e.path(contactsDir), e.verb)
	}
	var out []pin
	for _, d := range ds {
		if !nameForm.MatchString(d.Name()) {
			continue
		}
		p, err := openPin(e, sk, pk, d.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
