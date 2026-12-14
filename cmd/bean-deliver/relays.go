package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// The file of card relays (3.4). The person writes it with an editor: no
// command writes it. It is adapted from the file of choices of
// bean-packs (choices.go), whose lines start with a word. These do not.
const (
	relaysFile   = "card-relays"
	maxRelayFile = 1 << 20 // bytes: the limit of bean-packs, far past any file that a person writes
	pathPart     = `((/[A-Za-z0-9._~-]+)*)`
)

var cardRelayForm = regexp.MustCompile(`^wss://` + namePart + portPart + pathPart + `$`)

// cardRelay is one line of the file: the address to dial, and all that
// is shown of it.
type cardRelay struct{ url, shown string }

// lineForm is the form of a line, as a refusal and help give it.
const lineForm = "one relay's address alone: wss://, a name in lower case, an optional port, and an optional path, such as wss://relay.example.org"

// noRelays is what a card command says with no relay to ask. It names
// the other way, and what each run shows.
func (e *env) noRelays(why string) error {
	return more{errors.New(why), []string{
		"The person writes " + e.path(relaysFile) + " with an editor, one line for each relay.",
		"A line is " + lineForm + ".",
		"A line comes from the person's group or peer. No relay is built into this tool.",
		"list and card find show each relay's name, also to an assistant that runs them.",
		"The other way needs no relay: bean-deliver me writes a contact file, and the person sends it in a message."}}
}

// relayFile reads the file of card relays: its relays, and the refusal
// of each line that does not read. err is a fault of the whole file. A
// refusal names a line by its number and the rule, and never shows the
// line: a person may have pasted a secret there.
func (e *env) relayFile() (rs []cardRelay, bad []string, err error) {
	path := e.path(relaysFile)
	if fi, err := os.Stat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a plain file. The person writes it as a plain file with an editor", path)
	}
	b, err := readSmall(path, maxRelayFile)
	switch {
	case os.IsNotExist(err):
		return nil, nil, err
	case errors.Is(err, errTooLong):
		return nil, nil, fmt.Errorf("%s is past 1 MiB, which no person writes. The person looks at it", path)
	case err != nil:
		return nil, nil, fmt.Errorf("%s could not be read as a file", path)
	}
	seen := map[string]bool{}
	var ls []string
	if len(b) > 0 {
		ls = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	for i, l := range ls {
		if why := relayLine(l); why != "" {
			bad = append(bad, fmt.Sprintf("line %d: %s", i+1, why))
			continue
		}
		if l == "" || l[0] == '#' || seen[l] {
			continue // one relay twice counts once
		}
		seen[l] = true
		rs = append(rs, cardRelay{url: l, shown: shownRelay(l)})
	}
	return rs, bad, nil
}

// readRelays reads the file for a card command, which stops with no
// file, a line that does not read, or no relay line.
func (e *env) readRelays() ([]cardRelay, error) {
	path := e.path(relaysFile)
	rs, bad, err := e.relayFile()
	switch {
	case os.IsNotExist(err):
		return nil, e.noRelays(fmt.Sprintf("there is no file of card relays at %s. Nothing was done", path))
	case err != nil:
		return nil, fmt.Errorf("%s. Nothing was done", err)
	case len(bad) > 0:
		return nil, more{fmt.Errorf("%s does not read. Nothing was done", path),
			append(bad, "The person mends each line named, with an editor. bean-deliver help shows the form.")}
	case len(rs) == 0:
		return nil, e.noRelays(fmt.Sprintf("%s has no relay line. Nothing was done", path))
	}
	return rs, nil
}

// relayLine gives the words of a line's refusal, or "".
func relayLine(l string) string {
	// A secret key gets its words wherever it stands, before any other rule.
	if strings.Contains(strings.ToLower(l), "nsec1") {
		return "this looks like a secret key. The person takes it out of the file now, and counts that key as known to others from now on"
	}
	if strings.HasSuffix(l, "\r") {
		return "the line ends with a carriage return. The person saves the file with Unix line ends"
	}
	for i := 0; i < len(l); i++ {
		if l[i] == '\t' {
			return "the line has a tab. A line is one relay's address alone"
		}
		if l[i] < 0x20 || l[i] > 0x7e {
			return fmt.Sprintf("byte %d of the line is not printable ASCII. The file is plain ASCII: the person types that part of the line again", i+1)
		}
	}
	if l == "" || l[0] == '#' {
		return ""
	}
	if strings.Contains(l, " ") {
		return "a line is one relay's address alone, with no word before it or after it, and no space"
	}
	if strings.HasPrefix(l, "ws://") {
		return "a relay line takes wss:// only. ws:// is refused"
	}
	if strings.HasSuffix(l, "/") {
		return "a relay line has no slash at its end. The person takes it out"
	}
	m := cardRelayForm.FindStringSubmatch(l)
	if m == nil {
		return "a line is " + lineForm
	}
	if p := m[6]; p != "" {
		if n, err := strconv.Atoi(p); err != nil || n > 65535 {
			return "the port is past 65535"
		}
	}
	for _, part := range strings.Split(m[7], "/") {
		if part == "." || part == ".." {
			return "a part of the path is never . or .."
		}
	}
	return ""
}

// shownRelay is all that a command prints of a relay: wss://, the name
// and the port, and /… for a path.
func shownRelay(l string) string {
	m := cardRelayForm.FindStringSubmatch(l)
	if m == nil {
		return "a relay"
	}
	s := "wss://" + m[1]
	if m[6] != "" {
		s += ":" + m[6]
	}
	if m[7] != "" {
		s += "/…"
	}
	return s
}
