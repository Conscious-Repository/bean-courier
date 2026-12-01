package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip42"
)

// conn is one socket. One goroutine reads a message and writes its
// answers. Nothing else writes to it, since nothing is delivered live.
type conn struct {
	h         *Host
	ws        *websocket.Conn
	challenge string
	who       string // the key of the last AUTH that passed
}

func (h *Host) serveRelay(w http.ResponseWriter, r *http.Request) {
	select {
	case h.socks <- struct{}{}:
		defer func() { <-h.socks }()
	default:
		h.log.Printf("cap: sockets, %d open", h.lim.Sockets)
		refuse(w, http.StatusServiceUnavailable, "the host has too many connections, try again later")
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		// Not an upgrade: a body that never comes cannot hold the
		// connection. An upgrade keeps no deadline, since the socket
		// reads under its own context.
		http.NewResponseController(w).SetReadDeadline(time.Now())
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(h.lim.Message) // before the first read (R9)
	if !h.track(ws, true) {
		ws.Close(websocket.StatusServiceRestart, "the host restarts")
		return
	}
	defer h.track(ws, false)
	b := make([]byte, 16)
	rand.Read(b)
	c := &conn{h: h, ws: ws, challenge: hex.EncodeToString(b)}
	c.send("AUTH", c.challenge) // at connect (R5)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), h.lim.Idle)
		typ, data, err := ws.Read(ctx)
		cancel()
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			c.send("NOTICE", "send text messages only")
			continue
		}
		c.handle(string(data))
	}
}

// send writes one message as JSON, with no escape of HTML, so that a
// stored wrap goes out as its bytes are.
func (c *conn) send(v ...any) bool {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.h.lim.Write)
	defer cancel()
	if c.ws.Write(ctx, websocket.MessageText, bytes.TrimSuffix(b.Bytes(), []byte("\n"))) != nil {
		c.ws.CloseNow()
		return false
	}
	return true
}

func (c *conn) handle(msg string) {
	var arr []json.RawMessage
	var label string
	if json.Unmarshal([]byte(msg), &arr) != nil || len(arr) == 0 || json.Unmarshal(arr[0], &label) != nil {
		c.send("NOTICE", "a message is a JSON array that starts with its label")
		return
	}
	switch label {
	case "EVENT", "AUTH":
		env, err := nostr.NewMessageParser().ParseMessage(msg)
		if ev, ok := env.(*nostr.EventEnvelope); ok && err == nil && label == "EVENT" {
			ok, why := c.h.takeWrap(&ev.Event)
			c.send("OK", ev.ID, ok, why)
		} else if a, ok := env.(*nostr.AuthEnvelope); ok && err == nil && label == "AUTH" {
			c.auth(&a.Event)
		} else {
			c.send("NOTICE", "the event could not be read")
		}
	case "REQ":
		c.req(arr[1:])
	case "COUNT":
		var id string
		if len(arr) > 1 && json.Unmarshal(arr[1], &id) == nil {
			c.send("CLOSED", id, "unsupported: this relay does not count")
		} else {
			c.send("NOTICE", "this relay does not count")
		}
	case "CLOSE":
		// Nothing is open after EOSE, so a CLOSE asks for nothing.
	default:
		c.send("NOTICE", "this relay takes EVENT, REQ and AUTH only")
	}
}

// takeWrap holds a wrap to the rules R1 to R4, then stores it (R10, R11).
func (h *Host) takeWrap(e *nostr.Event) (bool, string) {
	now := h.now().Unix()
	skew := int64(h.lim.Skew.Seconds())
	if !hex64.MatchString(e.ID) || !hex64.MatchString(e.PubKey) {
		return false, "invalid: an id and a key are 64 hex digits in lower case"
	}
	if e.Kind != nostr.KindGiftWrap {
		return false, "blocked: this relay takes kind 1059 only"
	}
	p, exp, ok := wrapTags(e.Tags)
	if !ok {
		return false, "invalid: a wrap has one p tag and one expiration tag and no other tag"
	}
	if exp <= now || exp > now+int64((h.lim.Keep+h.lim.Round).Seconds())+skew {
		return false, "invalid: the expiration is past or too far ahead"
	}
	if int64(e.CreatedAt) > now+skew {
		return false, "invalid: the time of the wrap is ahead of the clock of the host, check the clock of your machine"
	}
	if !e.CheckID() {
		return false, "invalid: the id is not the hash of the event"
	}
	if ok, _ := e.CheckSignature(); !ok {
		return false, "invalid: the signature does not hold"
	}
	raw, err := e.MarshalJSON() // seven members, as the library writes them (R12)
	if err != nil {
		return false, "invalid: the event could not be written"
	}
	return h.store.AddWrap(p, e.ID, exp, raw)
}

// wrapTags reads exactly one p tag and one expiration tag, and no other
// tag (R2).
func wrapTags(tags nostr.Tags) (p string, exp int64, ok bool) {
	for _, t := range tags {
		switch {
		case len(t) != 2:
			return "", 0, false
		case t[0] == "p" && p == "" && hex64.MatchString(t[1]):
			p = t[1]
		case t[0] == "expiration" && exp == 0 && digits.MatchString(t[1]) && atoi(t[1]) > 0:
			exp = atoi(t[1])
		default:
			return "", 0, false
		}
	}
	return p, exp, p != "" && exp > 0
}

// auth takes an AUTH that answers this connection's challenge, for this
// relay's address exactly (R5). A later AUTH replaces an earlier one.
func (c *conn) auth(e *nostr.Event) {
	ok := e.CheckID() && hex64.MatchString(e.PubKey) && count(e.Tags, "relay") == 1 && count(e.Tags, "challenge") == 1
	if ok {
		_, ok = nip42.ValidateAuthEvent(e, c.challenge, c.h.relayURL)
	}
	if !ok {
		c.send("OK", e.ID, false, "restricted: sign the challenge of this connection with the relay address exactly as the operator gave it")
		return
	}
	c.who = strings.Clone(e.PubKey)
	c.send("OK", e.ID, true, "")
}

func count(tags nostr.Tags, name string) (n int) {
	for _, t := range tags {
		if len(t) > 0 && t[0] == name {
			n++
		}
	}
	return n
}

// req answers a request with the reader's own wraps, then EOSE (R6, R7).
func (c *conn) req(args []json.RawMessage) {
	var id string
	if len(args) == 0 || json.Unmarshal(args[0], &id) != nil || id == "" || utf8.RuneCountInString(id) > 64 {
		c.send("NOTICE", "a request has an id of 1 to 64 characters")
		return
	}
	if c.who == "" {
		c.send("AUTH", c.challenge)
		c.send("CLOSED", id, "auth-required: send AUTH then ask again")
		return
	}
	since, until, limit, ok := c.filter(args[1:])
	if !ok {
		c.send("CLOSED", id, "restricted: ask for kind 1059 by the p tag of your own key after AUTH")
		return
	}
	for _, w := range c.h.store.Wraps(c.who, since, until, limit) {
		if raw, err := readFile(w.path); err == nil && !c.send("EVENT", id, json.RawMessage(raw)) {
			return
		}
	}
	c.send("EOSE", id)
}

// filter allows one filter: kinds [1059] and #p of the key of the AUTH,
// with since, until and limit. All else is refused (R6).
func (c *conn) filter(fs []json.RawMessage) (since, until int64, limit int, ok bool) {
	until, limit = math.MaxInt64, c.h.lim.Answer
	var m map[string]json.RawMessage
	if len(fs) != 1 || json.Unmarshal(fs[0], &m) != nil {
		return 0, 0, 0, false
	}
	var kinds []int
	var ps []string
	for k, v := range m {
		var err error
		switch k {
		case "kinds":
			err = json.Unmarshal(v, &kinds)
		case "#p":
			err = json.Unmarshal(v, &ps)
		case "since":
			err = json.Unmarshal(v, &since)
		case "until":
			err = json.Unmarshal(v, &until)
		case "limit":
			err = json.Unmarshal(v, &limit)
		default:
			return 0, 0, 0, false
		}
		if err != nil {
			return 0, 0, 0, false
		}
	}
	if len(kinds) != 1 || kinds[0] != nostr.KindGiftWrap || len(ps) != 1 || ps[0] != c.who || limit < 0 {
		return 0, 0, 0, false
	}
	return since, until, min(limit, c.h.lim.Answer), true
}
