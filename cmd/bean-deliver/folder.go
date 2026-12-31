package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The files of the client's folder (3.2). Each is plain text, mode 0600,
// in a folder of mode 0700. Lines are fields with one space between them.
const (
	keyFile     = "delivery.ncryptsec" // the delivery key in NIP-49, one line
	plainFile   = "delivery.nsec"      // or, after init -plain, in NIP-19 with no passphrase
	pubFile     = "delivery.pub"       // its public half, 64 hex digits
	hostFile    = "host"               // a clear line, and the address sealed
	contactsDir = "contacts"           // contacts/<name>: a clear line, and the pin sealed
	uploadsFile = "uploads"            // hash, share id, contact, upload key, time, host
	seenWraps   = "seen-wraps"         // id, expiration, time added
	seenShares  = "seen-shares"        // contact, share id, hash, time
	lockFile    = "lock"               // held while a mutating command runs
)

func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.dir}, parts...)...)
}

// readSmall reads a file of at most max bytes.
func readSmall(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errTooLong
	}
	return b, nil
}

var errNoEnd = errors.New("the last line has no end")

// lines reads a file of lines, each with its end.
func lines(path string, max int64) ([]string, error) {
	b, err := readSmall(path, max)
	if err != nil {
		return nil, err
	}
	s := string(b)
	if s == "" {
		return nil, nil // a list whose last line went
	}
	if !strings.HasSuffix(s, "\n") {
		return nil, errNoEnd
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), nil
}

// writeNew writes a new file, over no file, and syncs it.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// needHost checks that a host is on record, before any prompt.
func (e *env) needHost(verb string) error {
	if _, err := os.Lstat(e.path(hostFile)); err != nil {
		return fmt.Errorf("there is no host on record in %s. The person runs bean-deliver host at their own terminal. Nothing was %s. With no private host, use -inbox and -store: bean-deliver help has them", e.dir, verb)
	}
	// Its form, before any prompt. The sealed line opens only with the
	// key, after the passphrase.
	if hostName(e) == "" {
		return fmt.Errorf("the host file %s does not read as two lines, the first the host's name. The person moves it away under another name, then runs bean-deliver host again, at their own terminal. Nothing was %s", e.path(hostFile), verb)
	}
	return nil
}

// clearPin is the clear line of one pin, as list reads it.
type clearPin struct {
	name, delivery, address string
	bad                     bool
}

// clearPins reads the clear line of each pin, in the order of the names.
func (e *env) clearPins() ([]clearPin, error) {
	names, err := e.pinNames()
	if err != nil {
		return nil, err
	}
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var ps []clearPin
	for _, n := range sorted {
		ps = append(ps, e.readClearPin(n))
	}
	return ps, nil
}

// Only the old client could pin an unchecked address. Its limit was
// 200 characters after age1. Anything longer must pass the full check.
func pinAddress(s string) bool {
	return ageForm.MatchString(s) && (len(s) <= 204 || recipient(s))
}

func (e *env) readClearPin(name string) clearPin {
	clear, _, err := twoLines(e.path(contactsDir, name), maxPinFile)
	f := fields(clear)
	if err != nil || len(f) != 2 || !hex64.MatchString(f[0]) || !pinAddress(f[1]) {
		return clearPin{name: name, bad: true}
	}
	return clearPin{name: name, delivery: f[0], address: f[1]}
}

// needPin holds a pin file to its form before any prompt: two lines, the
// first a delivery key and an address. The sealed line opens only with
// the key, after the passphrase.
func (e *env) needPin(name string) error {
	if e.readClearPin(name).bad {
		// receive and contact add read each pin, so one damaged pin stops
		// them for every contact: the words say so.
		stops := ""
		if e.verb != "sent" {
			stops = " Until then, this command stops at that pin, whoever it is for."
		}
		return fmt.Errorf("the pin %s does not read as two lines, the first a delivery key and an address. The person removes that file, and adds the contact again at their own terminal, with the eight words from a new call.%s Nothing was %s", e.path(contactsDir, name), stops, e.verb)
	}
	return nil
}

// appendLine adds one line to a file, and syncs it before it returns.
func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	// Only uploads must fit before a request. Keep the existing receipt
	// logs' behavior: an oversized log stops the next run before a dial.
	if filepath.Base(path) == uploadsFile {
		fi, err := f.Stat()
		if err != nil {
			f.Close()
			return err
		}
		if fi.Size()+int64(len(line))+1 > maxList {
			f.Close()
			return errTooLong
		}
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// needKey checks that init has run, and holds the key file to its form,
// before any prompt.
func (e *env) needKey() error {
	if _, err := e.keyString(); err != nil {
		return fmt.Errorf("%s. Nothing was %s", err, e.verb)
	}
	// delivery.pub, before any prompt: the key that opens is held to it.
	if _, err := e.readPub(); err != nil {
		return fmt.Errorf("%s. Nothing was %s", err, e.verb)
	}
	return nil
}

// maxList is the most that a list of the folder holds: uploads,
// seen-wraps and seen-shares. No run of the client writes so much.
const maxList = 16 << 20

var errTooLong = errors.New("the file is too long")

// readLines reads one list of the folder. A file that is not there is an
// empty list. A torn last line, a file past 16 MiB and a file that does
// not read stop the command, with words that say what to do, before any
// prompt. then is what was not done: "Nothing was sent", or for list
// "Its lines are not shown".
func (e *env) readLines(name, then string) ([]string, error) {
	path := e.path(name)
	ls, err := lines(path, maxList)
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case errors.Is(err, errNoEnd) && name == uploadsFile:
		// An editor can drop the end of a whole line, and that line may
		// hold the only key that deletes an upload.
		return nil, fmt.Errorf("%s does not read as whole lines: its last line has no end. The person looks at that line. If it has its five or six fields, they add a line end. They remove it only if it is cut short, and its key is then lost. %s", path, then)
	case errors.Is(err, errNoEnd):
		return nil, fmt.Errorf("%s does not read as whole lines: its last line has no end. The person removes that last line. %s", path, then)
	case errors.Is(err, errTooLong):
		return nil, fmt.Errorf("%s is past 16 MiB, which no run of this client writes. The person moves it away, and runs the command again. %s", path, then)
	case err != nil:
		return nil, fmt.Errorf("%s could not be read. %s", path, then)
	}
	return ls, nil
}

// writeLines writes a list of the folder again, whole: a new file in the
// folder, synced, then renamed over the old one.
func writeLines(path string, ls []string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".write-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l + "\n")
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// dropLines writes a list again without each of the lines named.
func dropLines(path string, drop []string) error {
	ls, err := lines(path, maxList)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, l := range drop {
		gone[l] = true
	}
	var keep []string
	for _, l := range ls {
		if !gone[l] {
			keep = append(keep, l)
		}
	}
	return writeLines(path, keep)
}

func dropLine(path, line string) error { return dropLines(path, []string{line}) }

// pinNames gives the names of the pins as they are written in the
// folder. On a disk that folds case, a stat of contacts/Bob finds
// contacts/bob: this does not.
func (e *env) pinNames() (map[string]bool, error) {
	ds, err := os.ReadDir(e.path(contactsDir))
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the folder %s could not be read as a folder of pins. The person looks at it: it is a folder of the person's own, mode 0700. Nothing was %s", e.path(contactsDir), e.verb)
	}
	m := map[string]bool{}
	for _, d := range ds {
		if nameForm.MatchString(d.Name()) {
			m[d.Name()] = true
		}
	}
	return m, nil
}

// needPins holds each pin to its form before any prompt.
func (e *env) needPins() error {
	names, err := e.pinNames()
	if err != nil {
		return err
	}
	for n := range names {
		if err := e.needPin(n); err != nil {
			return err
		}
	}
	return nil
}
