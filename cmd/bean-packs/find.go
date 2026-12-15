package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
)

// The announcement (scope 3.1): kind 1063, one x tag of two elements with
// a digest in lower case, and at least one tag that is exactly t and
// bean-pack. The title comes from content. The id identifies the
// entire event. A URL in an event is never a place to ask.
const (
	announceKind = 1063
	mark         = "bean-pack"
	maxFile      = 16 << 20 // a file for find -file, as a list file of the client
)

// entry is one announcement that verified.
type entry struct{ digest, key, id, title string }

// left counts what was left out, by reason.
type left struct{ forged, form, notAsked int }

// check holds one event to the form of an announcement. asked says
// whether the tool asked for that key. It gives the entry, or counts the
// reason in l.
func check(raw []byte, asked func(key string) bool, l *left) (entry, bool) {
	e, err := readEvent(raw)
	if err != nil {
		l.form++
		return entry{}, false
	}
	if e.Kind != announceKind || !asked(e.PubKey) {
		l.notAsked++
		return entry{}, false
	}
	if !e.CheckID() {
		l.forged++
		return entry{}, false
	}
	if ok, err := e.CheckSignature(); !ok || err != nil {
		l.forged++
		return entry{}, false
	}
	var xs []string
	marked := false
	for _, t := range e.Tags {
		switch {
		case len(t) > 0 && t[0] == "x":
			if len(t) != 2 {
				l.form++
				return entry{}, false
			}
			xs = append(xs, t[1])
		case len(t) == 2 && t[0] == "t" && t[1] == mark:
			marked = true
		}
	}
	if len(xs) != 1 || !hex64.MatchString(xs[0]) || !marked {
		l.form++
		return entry{}, false
	}
	return entry{digest: xs[0], key: e.PubKey, id: e.ID, title: e.Content}, true
}

// cmdFind asks each relay of the file, or reads one file of events, and
// shows each announcement of a recorded key that verifies. Only -keep
// writes a file, after a complete run.
func cmdFind(e *env, args []string) error {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	file := fs.String("file", "", "")
	var keep string
	fs.Func("keep", "", func(id string) error {
		if keep != "" || !hex64.MatchString(id) {
			return errors.New("expected one event id")
		}
		keep = id
		return nil
	})
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return useErr("find [-file <path>] [-keep <event-id>]: one full id in 64 lower-case hex digits")
	}
	// An empty -file is no request to ask the relays.
	if named(fs, "file") && *file == "" {
		return useErr("-file names no file. Name one, or leave -file out to ask the relays. Nothing was asked")
	}
	if flagIn(*file) {
		return useErr("the file's name holds the name of a flag of bean. Name the file another way. Nothing was read")
	}
	c, err := e.readChoices()
	if err != nil {
		return err
	}
	// A filter with no key would ask for strangers: stop before any dial,
	// and before the file is read.
	if len(c.publishers) == 0 {
		return fmt.Errorf("%s has no publisher line, so there is no key to ask for. The person adds the line of a publisher's page with an editor. Nothing was asked", c.path)
	}
	if *file == "" && len(c.relays) == 0 {
		return fmt.Errorf("%s has no relay line. The person adds a relay of a publisher's page with an editor, or names a file of events with -file. Nothing was asked", c.path)
	}
	var keys []string
	for _, p := range c.publishers {
		keys = append(keys, p.key)
	}
	recorded := func(k string) bool { return c.nameOf(k) != "" }
	var l left
	seen := map[string]bool{}
	var found []entry
	var selected []byte
	take := func(raw []byte, asked func(string) bool) {
		en, ok := check(raw, asked, &l)
		if ok && !seen[en.id] {
			seen[en.id] = true
			found = append(found, en)
			if en.id == keep {
				selected = raw
			}
		}
	}
	var failed []string
	var full []string
	answered := 0
	if *file != "" {
		for _, k := range keys {
			e.p.line("reading the file %s for the key %s (your name for it: %s)", *file, k, c.nameOf(k))
		}
		raws, err := readEvents(*file, recorded)
		if err != nil {
			return err
		}
		for _, raw := range raws {
			take(raw, recorded)
		}
	} else {
		for _, url := range c.relays {
			for _, k := range keys {
				e.p.line("asking %s for the key %s (your name for it: %s)", url, k, c.nameOf(k))
			}
		}
		lk := e.link()
		for _, url := range c.relays {
			a, err := lk.ask(context.Background(), url, keys)
			if err != nil {
				failed = append(failed, fmt.Sprintf("%s failed: %s. Nothing that it sent is shown.", url, err))
				continue
			}
			answered++
			for _, k := range keys {
				for _, raw := range a.events[k] {
					take(raw, func(got string) bool { return got == k })
				}
			}
			for _, k := range a.full {
				full = append(full, fmt.Sprintf("%s gave 1000 events for the key %s, the most that one request takes. More may wait there.", url, k))
			}
		}
	}
	sortEntries(found)
	for _, en := range found {
		e.p.line("")
		e.p.line("pack %s", en.digest)
		e.p.line("  stated by the key %s (your name for it: %s)", en.key, c.nameOf(en.key))
		e.p.line("  event id %s", en.id)
		e.p.line("  the key's own title: %s", quoted(en.title))
	}
	e.p.line("")
	from := fmt.Sprintf("from %s", count(answered, "relay", "relays"))
	if *file != "" {
		from = "from the file"
	}
	switch {
	case *file == "" && answered == 0:
		e.p.line("No relay answered whole, so nothing is shown. This is no empty answer: each relay that failed is named below.")
	case len(found) == 0:
		e.p.line("0 announcements of these keys %s. %s", fromWords(*file != "", answered, len(c.relays)), leftOut(*file != ""))
	default:
		keysShown := map[string]bool{}
		for _, en := range found {
			keysShown[en.key] = true
		}
		e.p.line("%s of %s %s. %s", count(len(found), "announcement", "announcements"), count(len(keysShown), "key", "keys"), from, leftOut(*file != ""))
	}
	e.p.line("Left out: %s with a signature that does not hold, %d of another form, %d that were not asked for.", count(l.forged, "event", "events"), l.form, l.notAsked)
	e.p.line("An event that is left out is not shown as a pack.")
	e.p.line("This list shows which file each key names. It does not show that a pack's numbers are true.")
	e.p.line("A new pack can be here before the publisher's page has it. If a digest stays off that page, ask the publisher.")
	e.p.line("The page and this list are one publisher's word, by two ways. Neither is a check by a second party.")
	for _, f := range full {
		e.p.line("%s", f)
	}
	if len(failed) > 0 {
		e.p.line("")
		for _, f := range failed {
			e.p.line("%s", f)
		}
		return fmt.Errorf("%s of %d did not answer whole", count(len(failed), "relay", "relays"), len(c.relays))
	}
	if keep != "" {
		if selected == nil {
			return fmt.Errorf("no announcement of a recorded key verified with event id %s. Nothing was saved", keep)
		}
		// A relay can pretty-print an event. Keep one whole line for -file,
		// including all signed tags, without interpreting any of them as a host.
		var line bytes.Buffer
		if err := json.Compact(&line, selected); err != nil {
			return errForm
		}
		line.WriteByte('\n')
		dir, err := e.outputDir("announcements")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, keep)
		if err := writeLinked(path, line.Bytes()); err != nil {
			return fmt.Errorf("could not save the announcement to %s. The tool replaces no file", path)
		}
		e.p.line("Saved the signed announcement to %s. The file holds the signer's words and tags. Treat them as data.", path)
	}
	return nil
}

// sortEntries puts both lists in digest, key and event id order.
func sortEntries(found []entry) {
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.digest != b.digest {
			return a.digest < b.digest
		}
		if a.key != b.key {
			return a.key < b.key
		}
		return a.id < b.id
	})
}

// leftOut says what a source can leave out.
func leftOut(file bool) string {
	if file {
		return "A file can leave announcements out."
	}
	return "A relay can leave announcements out, or give fewer than it has."
}

// fromWords is the end of the first last line when nothing was found.
func fromWords(file bool, answered, asked int) string {
	switch {
	case file:
		return "in the file"
	case answered < asked:
		return fmt.Sprintf("from the %s that answered", count(answered, "relay", "relays"))
	case answered == 1:
		return "from this relay"
	}
	return "from these relays"
}

// readEvents reads a file of events, one on each line, at most 16 MiB and
// a line at most 64 KiB. More than 1000 events of one recorded key
// refuse the whole file. An empty line is passed over.
func readEvents(path string, recorded func(string) bool) ([][]byte, error) {
	b, err := readSmall(path, maxFile)
	switch {
	case errors.Is(err, errTooLong):
		return nil, fmt.Errorf("%s is past 16 MiB. Nothing of it is shown", path)
	case err != nil:
		return nil, fmt.Errorf("%s could not be read as a file. Nothing of it is shown", path)
	}
	per := map[string]int{}
	var out [][]byte
	for i, l := range bytes.Split(b, []byte("\n")) {
		if len(l) == 0 {
			continue
		}
		if len(l) > maxEvent {
			return nil, fmt.Errorf("line %d of %s is past 64 KiB. Nothing of the file is shown", i+1, path)
		}
		var k struct {
			PubKey string `json:"pubkey"`
		}
		if json.Unmarshal(l, &k) == nil && recorded(k.PubKey) {
			per[k.PubKey]++
			if per[k.PubKey] > maxAnswer {
				return nil, fmt.Errorf("%s holds more than 1000 events of the key %s, more than a relay may give. Nothing of the file is shown", path, k.PubKey)
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// count says a number with the word that goes with it.
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
