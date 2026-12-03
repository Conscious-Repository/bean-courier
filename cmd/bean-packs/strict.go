package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr"
)

// The strict reader, copied from cmd/bean-deliver/strict.go: strictRead,
// readValue, readEvent, readTags, and the methods members, text and
// whole. A mend there does not reach this copy (scope 3.8).
// It walks the tokens of the standard library, and refuses bytes that are no UTF-8, a member
// twice, a member that the form does not name, and anything after the
// value. Go's own decoder takes a member twice, and matches a name in any
// letter case. Only after this does the library compute an id or check a
// signature.

var errForm = errors.New("not of its form")

// value is one JSON value as the strict reader reads it.
type value struct {
	obj    []member // an object, in order
	arr    []value  // an array
	str    *string  // a string
	num    string   // a number, as written
	isObj  bool
	isArr  bool
	isNull bool
}

type member struct {
	name string
	v    value
}

const maxDepth = 4

// strictRead reads one JSON value, and nothing after it.
func strictRead(b []byte) (value, error) {
	if !utf8.Valid(b) {
		return value{}, errForm
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := readValue(dec, 0)
	if err != nil {
		return value{}, errForm
	}
	if _, err := dec.Token(); err != io.EOF {
		return value{}, errForm
	}
	return v, nil
}

func readValue(dec *json.Decoder, depth int) (value, error) {
	if depth > maxDepth {
		return value{}, errForm
	}
	t, err := dec.Token()
	if err != nil {
		return value{}, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			v := value{isObj: true}
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				name, ok := k.(string)
				if err != nil || !ok || seen[name] {
					return value{}, errForm
				}
				seen[name] = true
				m, err := readValue(dec, depth+1)
				if err != nil {
					return value{}, err
				}
				v.obj = append(v.obj, member{name, m})
			}
			_, err := dec.Token() // }
			return v, err
		case '[':
			v := value{isArr: true}
			for dec.More() {
				m, err := readValue(dec, depth+1)
				if err != nil {
					return value{}, err
				}
				v.arr = append(v.arr, m)
			}
			_, err := dec.Token() // ]
			return v, err
		}
	case string:
		return value{str: &x}, nil
	case json.Number:
		return value{num: string(x)}, nil
	case nil:
		return value{isNull: true}, nil
	}
	// A bool is in no event.
	return value{}, errForm
}

// members gives the members of an object that has exactly these names.
func (v value) members(names ...string) (map[string]value, error) {
	if !v.isObj || len(v.obj) != len(names) {
		return nil, errForm
	}
	m := map[string]value{}
	for _, x := range v.obj {
		m[x.name] = x.v
	}
	for _, n := range names {
		if _, ok := m[n]; !ok {
			return nil, errForm
		}
	}
	return m, nil
}

// text gives a string that matches form, or nil form for any string.
func (v value) text(form *regexp.Regexp) (string, bool) {
	if v.str == nil || (form != nil && !form.MatchString(*v.str)) {
		return "", false
	}
	return *v.str, true
}

var wholeForm = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})$`)

// whole gives a whole number from lo to hi, written in digits only: no
// sign, no fraction and no exponent.
func (v value) whole(lo, hi int64) (int64, bool) {
	if !wholeForm.MatchString(v.num) {
		return 0, false
	}
	n, err := strconv.ParseInt(v.num, 10, 64)
	return n, err == nil && n >= lo && n <= hi
}

var hex128 = regexp.MustCompile(`^[0-9a-f]{128}$`)

// readEvent reads a signed event of seven members. The client's second
// form, a rumor of five with no id and no signature, is cut here.
func readEvent(b []byte) (nostr.Event, error) {
	var e nostr.Event
	v, err := strictRead(b)
	if err != nil {
		return e, err
	}
	m, err := v.members("pubkey", "created_at", "kind", "tags", "content", "id", "sig")
	if err != nil {
		return e, err
	}
	var ok [5]bool
	e.PubKey, ok[0] = m["pubkey"].text(hex64)
	var at, kind int64
	at, ok[1] = m["created_at"].whole(0, 1<<32)
	kind, ok[2] = m["kind"].whole(0, 65535)
	e.Content, ok[3] = m["content"].text(nil)
	e.Tags, ok[4] = readTags(m["tags"])
	if ok != [5]bool{true, true, true, true, true} {
		return e, errForm
	}
	e.CreatedAt, e.Kind = nostr.Timestamp(at), int(kind)
	var a, c bool
	e.ID, a = m["id"].text(hex64)
	e.Sig, c = m["sig"].text(hex128)
	if !a || !c {
		return e, errForm
	}
	return e, nil
}

// readTags reads an array of arrays of strings.
func readTags(v value) (nostr.Tags, bool) {
	if !v.isArr {
		return nil, false
	}
	tags := nostr.Tags{}
	for _, t := range v.arr {
		if !t.isArr {
			return nil, false
		}
		tag := nostr.Tag{}
		for _, s := range t.arr {
			x, ok := s.text(nil)
			if !ok {
				return nil, false
			}
			tag = append(tag, x)
		}
		tags = append(tags, tag)
	}
	return tags, true
}
