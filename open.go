package main

import (
	"crypto/subtle"
	"fmt"
	"github.com/nbd-wtf/go-nostr"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A nil policy keeps the original private gate. An empty reader file
// suspends every mailbox. Only an explicit -all-readers hosts all keys.
type openPolicy struct {
	write   []byte
	readers map[string]bool
	all     bool
}

// Match the origin that bean-deliver can put on a signed card.
var openOrigin = regexp.MustCompile(`^wss://([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*)(:([1-9][0-9]{0,4}))?$`)

func openHost(public, state, writeFile, readersFile string, all bool, lim Limits, now func() time.Time, lg *log.Logger) (*Host, error) {
	if state == "" || writeFile == "" || all == (readersFile != "") {
		return nil, fmt.Errorf("-open needs -state, -write-file and exactly one of -readers-file or -all-readers")
	}
	match := openOrigin.FindStringSubmatch(public)
	if match == nil || len(match[1]) > 253 || strings.Contains(public, "nsec1") {
		return nil, fmt.Errorf("-public must be a lower-case wss origin with no path")
	}
	port, _ := strconv.Atoi(match[6])
	if port == 443 || port > 65535 {
		return nil, fmt.Errorf("omit the default port and use ports up to 65535")
	}
	b, err := configFile(writeFile, 512)
	if err != nil {
		return nil, err
	}
	origin, code, ok := strings.Cut(strings.TrimSuffix(string(b), "\n"), " ")
	if !ok || origin != "https://"+strings.TrimPrefix(public, "wss://") || !secretForm.MatchString(code) {
		return nil, fmt.Errorf("expected the HTTPS origin of -public, one space and the write code")
	}
	p := &openPolicy{write: []byte(code), readers: map[string]bool{}, all: all}
	if !all {
		b, err := configFile(readersFile, 65000)
		if err != nil {
			return nil, err
		}
		for lines := string(b); len(lines) > 0; {
			key, rest, ok := strings.Cut(lines, "\n")
			if !ok || !hex64.MatchString(key) || !nostr.IsValidPublicKey(key) || p.readers[key] {
				return nil, fmt.Errorf("expected distinct full delivery public keys, one per line with a final newline")
			}
			p.readers[key] = true
			lines = rest
		}
	}
	h, err := newHost(public, "", state, lim, now, lg, p)
	if err == nil {
		h.store.each = lim.Answer
	}
	return h, err
}

// full says that a mailbox of an open host holds one whole answer. So a
// stranger who fills it hides nothing: the next sender hears of it. The
// caller holds the lock.
func (s *Store) full(key string) bool {
	if s.each == 0 {
		return false
	}
	ents, err := readDir(s.path("wraps", key))
	live, now := 0, s.now().Unix()
	for _, e := range ents {
		if dated(wrapName, e.Name()) > now {
			live++
		}
	}
	return err != nil || live >= s.each
}

func (p *openPolicy) hosts(key string) bool { return p == nil || p.all || p.readers[key] }

// An open AUTH signs the literal root origin and the challenge of this
// socket. The library alone normalizes URLs and drops some components.
func (c *conn) openAuth(e *nostr.Event) bool {
	p := c.h.open
	if p == nil {
		return true
	}
	if !p.hosts(e.PubKey) {
		return false
	}
	for _, tag := range e.Tags {
		if len(tag) == 0 {
			continue
		}
		if tag[0] == "relay" && (len(tag) != 2 || tag[1] != c.h.relayURL) {
			return false
		}
		if tag[0] == "challenge" && (len(tag) != 2 || tag[1] != c.challenge) {
			return false
		}
	}
	return true
}

// The write code never goes into the public descriptor or the path.
// Each uploader's own signed event remains necessary for PUT and DELETE.
func (h *Host) serveOpen(w http.ResponseWriter, r *http.Request) {
	if r.RequestURI == "/" && r.Method == http.MethodGet && r.ContentLength == 0 {
		h.serveRelay(w, r)
		return
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(h.lim.Header))
	path, ok := strings.CutPrefix(r.RequestURI, "/")
	if !ok {
		refuse(w, http.StatusNotFound, "nothing is here")
		return
	}
	if path == "upload" && r.Method == http.MethodPut {
		v := r.Header.Values("Bean-Write")
		if len(v) != 1 || subtle.ConstantTimeCompare([]byte(v[0]), h.open.write) != 1 {
			refuse(w, http.StatusForbidden, "the store requires write permission")
			return
		}
	}
	h.serveBlob(w, r, path)
}
