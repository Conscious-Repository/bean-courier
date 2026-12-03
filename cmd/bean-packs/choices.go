package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The file of choices (scope 3.5). The person writes it with an editor.
// No command of this tool writes it.
const (
	choicesFile = "choices"
	packsDir    = "packs"
	maxChoices  = 1 << 20 // far past any file that a person writes
)

// namePart and portPart are copied from cmd/bean-deliver/address.go: a
// name in lower case, and a port of 1 to 65535 with no zero at the front.
const (
	namePart = `([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*)`
	portPart = `(:([1-9][0-9]{0,4}))?`
	pathPart = `((/[A-Za-z0-9._~-]+)*)`
)

var (
	relayForm = regexp.MustCompile(`^wss://` + namePart + portPart + pathPart + `$`)
	hostForm  = regexp.MustCompile(`^https://` + namePart + portPart + pathPart + `$`)
	hex64     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	nameForm  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`) // as a name in bean-deliver
)

// publisher is one key that the person recorded, with their own name for it.
type publisher struct{ key, name string }

// choices is the file as the tool reads it, in the order of its lines.
type choices struct {
	path       string
	publishers []publisher
	relays     []string
	hosts      []string
}

func (c *choices) nameOf(key string) string {
	for _, p := range c.publishers {
		if p.key == key {
			return p.name
		}
	}
	return ""
}

func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.dir}, parts...)...)
}

// readSmall is copied from cmd/bean-deliver/folder.go: a file of at most
// max bytes.
// It is adapted: a path that is no plain file, such as a pipe, is refused
// before it is opened, since a read of it can wait for ever.
func readSmall(path string, max int64) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, errNotFile
	}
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

var (
	errTooLong = errors.New("the file is too long")
	errNotFile = errors.New("not a plain file")
)

// lines is adapted from cmd/bean-deliver/folder.go: a last line with no
// end is read.
func lines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// readChoices reads the file of choices. Each refusal says the number of
// the line, which rule it breaks, and what to do. It never shows the
// line's text: a person may have pasted a secret there.
func (e *env) readChoices() (*choices, error) {
	path := e.path(choicesFile)
	b, err := readSmall(path, maxChoices)
	switch {
	case os.IsNotExist(err):
		return nil, more{fmt.Errorf("there is no file of choices at %s. Nothing was done", path), []string{
			"The person writes that file with an editor, at their own terminal. No command writes it.",
			"bean-packs help shows its form, and the two commands of a first run."}}
	case errors.Is(err, errNotFile):
		return nil, fmt.Errorf("%s is not a plain file. The person writes choices as a plain file with an editor. Nothing was done", path)
	case errors.Is(err, errTooLong):
		return nil, fmt.Errorf("%s is past 1 MiB, which no person writes. The person looks at it. Nothing was done", path)
	case err != nil:
		return nil, fmt.Errorf("%s could not be read as a file. Nothing was done", path)
	}
	c := &choices{path: path}
	keys, names, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var bad []string
	for i, l := range lines(b) {
		why := c.readLine(l, keys, names, seen)
		if why != "" {
			bad = append(bad, fmt.Sprintf("line %d: %s", i+1, why))
		}
	}
	if len(bad) > 0 {
		return nil, more{fmt.Errorf("%s does not read. Nothing was done", path),
			append(bad, "The person mends each line named, with an editor. bean-packs help shows the form.")}
	}
	return c, nil
}

// readLine reads one line into c, or gives the words of its refusal.
func (c *choices) readLine(l string, keys, names, seen map[string]bool) string {
	// A secret key gets its words wherever it stands, before any other
	// rule: in any line, in a note, and on a line with a carriage return.
	if strings.Contains(strings.ToLower(l), "nsec1") {
		return keyWords("nsec1")
	}
	if strings.HasPrefix(l, "\xef\xbb\xbf") {
		return "the file starts with a byte-order mark, which no editor shows. The person saves the file as plain text with no such mark"
	}
	if strings.HasSuffix(l, "\r") {
		return "the line ends with a carriage return. The person saves the file with Unix line ends"
	}
	for i := 0; i < len(l); i++ {
		if l[i] == '\t' {
			return "the line has a tab, which an editor shows as spaces. The person puts one space between the parts"
		}
		if l[i] < 0x20 || l[i] > 0x7e {
			return fmt.Sprintf("byte %d of the line is not printable ASCII. The file is plain ASCII: the person types that part of the line again", i+1)
		}
	}
	if l == "" || l[0] == '#' {
		return ""
	}
	f := strings.Split(l, " ")
	for _, x := range f {
		if x == "" {
			return "the parts of a line have one space between them, and none at either end. The person takes out the extra spaces"
		}
	}
	for _, x := range f[1:] {
		if strings.HasPrefix(x, "#") {
			return "a note goes on a line of its own, that starts with #. The person moves it there"
		}
	}
	switch f[0] {
	case "publisher":
		if len(f) < 3 {
			if len(f) == 2 && hex64.MatchString(f[1]) {
				return "a publisher line ends with a name of your own, after the key. The person adds one"
			}
			if len(f) == 2 {
				return keyWords(f[1])
			}
			return "a publisher line is the word publisher, a key, and a name of your own"
		}
		if len(f) > 3 {
			return "a publisher line has three parts: publisher, the key, and a name of 1 to 32 letters, digits, _ or -, with no space"
		}
		if !hex64.MatchString(f[1]) {
			return keyWords(f[1])
		}
		if !nameForm.MatchString(f[2]) {
			return "a name is 1 to 32 letters, digits, _ or -. The person writes the name again"
		}
		if flagIn(f[2]) {
			return "the name holds the name of a flag of bean. The person chooses another name"
		}
		if keys[f[1]] {
			return "this key is on an earlier line too. The person keeps one of the two lines"
		}
		if names[f[2]] {
			return "this name is on an earlier line too. The person gives each key a name of its own"
		}
		keys[f[1]], names[f[2]] = true, true
		c.publishers = append(c.publishers, publisher{key: f[1], name: f[2]})
	case "relay", "host":
		if len(f) != 2 {
			return fmt.Sprintf("a %s line is the word %s, one space, and one address", f[0], f[0])
		}
		if why := addressWords(f[0], f[1]); why != "" {
			return why
		}
		if flagIn(f[1]) {
			return fmt.Sprintf("the %s line holds the name of a flag of bean. The person asks the publisher for its address again", f[0])
		}
		if seen[f[1]] {
			return "" // one relay or one host twice counts once
		}
		seen[f[1]] = true
		if f[0] == "relay" {
			c.relays = append(c.relays, f[1])
		} else {
			c.hosts = append(c.hosts, f[1])
		}
	default:
		return "a line starts with publisher, relay or host, or with # for a line of your own"
	}
	return ""
}

// keyWords says why a word is no key. It never shows the word.
func keyWords(k string) string {
	switch k = strings.ToLower(k); {
	case strings.HasPrefix(k, "nsec1"):
		return "this looks like a secret key. The person takes it out of the file now, and counts that key as known to others from now on. They ask its owner for the public key in hex. If it is only a word in a note, they write the note another way"
	case strings.HasPrefix(k, "npub1"):
		return "a key is 64 hex digits in lower case. A key that starts with npub1 is another form: the person takes the hex from the publisher's page"
	}
	return "a key is 64 hex digits in lower case. The person copies it again from the publisher's page"
}

// addressWords says why an address is not of the form of a relay line or
// a host line (scope 3.4), or gives "".
func addressWords(kind, a string) string {
	scheme, form := "wss", relayForm
	if kind == "host" {
		scheme, form = "https", hostForm
	}
	if strings.HasPrefix(a, "ws://") || strings.HasPrefix(a, "http://") {
		return fmt.Sprintf("a %s line takes %s:// only. ws:// and http:// are refused", kind, scheme)
	}
	if strings.HasSuffix(a, "/") {
		return fmt.Sprintf("a %s line has no slash at its end. The person takes it out", kind)
	}
	m := form.FindStringSubmatch(a)
	if m == nil {
		return fmt.Sprintf("a %s line is %s://, a name in lower case, an optional port, and an optional path of letters, digits, . _ ~ and -. The person copies it again from the publisher's page", kind, scheme)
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
