package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr"
)

// The one strict reader (3.12). It reads the five JSON forms: the wrap,
// the seal, the rumor, the notice and a contact file. It walks the tokens
// of the standard library, and refuses bytes that are no UTF-8, a member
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
	// A bool is in none of the five forms.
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

var (
	hex64     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hex128    = regexp.MustCompile(`^[0-9a-f]{128}$`)
	shareForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	ageForm   = regexp.MustCompile(`^age1[0-9a-z]+$`)
)

// readEvent reads a signed event of seven members, or a rumor of five:
// no id and no signature.
func readEvent(b []byte, signed bool) (nostr.Event, error) {
	var e nostr.Event
	v, err := strictRead(b)
	if err != nil {
		return e, err
	}
	names := []string{"pubkey", "created_at", "kind", "tags", "content"}
	if signed {
		names = append(names, "id", "sig")
	}
	m, err := v.members(names...)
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
	if signed {
		var a, b bool
		e.ID, a = m["id"].text(hex64)
		e.Sig, b = m["sig"].text(hex128)
		if !a || !b {
			return e, errForm
		}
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

// printable holds text to at most max characters of printable ASCII.
func printable(b []byte, max int) bool {
	if len(b) > max {
		return false
	}
	// The bound of 0x7e fails no test alone: a DEL stands between
	// tokens, where JSON refuses it, or in a string that holds to a form.
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// The rumor's content has four members in v0. Only v1 has a fifth,
// store. Both fit in 512 printable ASCII characters.
type notice struct {
	sha256 string
	size   int64
	share  string
	store  string // empty for v0
}

const maxNotice = 512

func (n notice) bytes() []byte {
	if n.store != "" {
		return fmt.Appendf(nil, `{"v":1,"sha256":"%s","size":%d,"share":"%s","store":"%s"}`, n.sha256, n.size, n.share, n.store)
	}
	return fmt.Appendf(nil, `{"v":0,"sha256":"%s","size":%d,"share":"%s"}`, n.sha256, n.size, n.share)
}

// valid holds a notice to its form, as the reader holds it.
func (n notice) valid() bool {
	m, err := readNotice(n.bytes())
	return err == nil && m == n
}

func readNotice(b []byte) (notice, error) {
	var n notice
	if !printable(b, maxNotice) {
		return n, errForm
	}
	v, err := strictRead(b)
	if err != nil {
		return n, err
	}
	m, err := v.members("v", "sha256", "size", "share")
	version := int64(0)
	if err != nil {
		m, err = v.members("v", "sha256", "size", "share", "store")
		if err != nil {
			return n, err
		}
		store, _ := m["store"].text(nil)
		if _, ok := parseStore(store); !ok {
			return n, errForm
		}
		version, n.store = 1, store
	}
	_, ok0 := m["v"].whole(version, version)
	h, ok1 := m["sha256"].text(hex64)
	size, ok2 := m["size"].whole(1, maxBlob)
	share, ok3 := m["share"].text(shareForm)
	if !ok0 || !ok1 || !ok2 || !ok3 {
		return n, errForm
	}
	n.sha256, n.size, n.share = h, size, share
	return n, nil
}

const maxContact = 2300

// contactFile is what a person hands to a peer (3.7): exactly three
// members, at most 2300 printable ASCII characters. The delivery key is a
// point of the curve.
type contactFile struct {
	delivery string
	address  string
}

func (c contactFile) bytes() []byte {
	return fmt.Appendf(nil, `{"v":0,"delivery":"%s","address":"%s"}`, c.delivery, c.address)
}

func readContact(b []byte) (contactFile, error) {
	var c contactFile
	if !printable(b, maxContact) {
		return c, errForm
	}
	v, err := strictRead(b)
	if err != nil {
		return c, err
	}
	m, err := v.members("v", "delivery", "address")
	if err != nil {
		return c, err
	}
	_, ok0 := m["v"].whole(0, 0)
	d, ok1 := m["delivery"].text(hex64)
	a, ok2 := m["address"].text(ageForm)
	if !ok0 || !ok1 || !ok2 || !recipient(a) || !nostr.IsValidPublicKey(d) {
		return c, errForm
	}
	return contactFile{delivery: d, address: a}, nil
}

// parseWhole reads a whole number of the client's own files.
func parseWhole(s string) (int64, bool) {
	if !wholeForm.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}
