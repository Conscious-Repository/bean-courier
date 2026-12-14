package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// The dial of a card relay (3.4). It is apart from dialRelay, which dials
// the host's secret address, and it never reads the host file. It keeps
// the client's rules: the one transport of newClient, 64 KiB for a
// message, 1000 events in an answer, and the client's time for a talk.
// It answers no AUTH. It prints no text of a relay for find. publish
// shows a relay's words of an OK, after "it said:", as for a notice.

// cardLink is the one client for card relays.
type cardLink struct {
	l *link
}

func (e *env) cardLink() cardLink {
	t := standard
	if e.wait != nil {
		t = *e.wait
	}
	return cardLink{l: &link{c: newClient(e.roots, t), t: t}}
}

// dial opens one talk with one card relay. A refused connection gets the
// tool's own words: its body and its headers are not read.
func (c cardLink) dial(ctx context.Context, url string) (*relay, error) {
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: c.l.c, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if resp == nil {
			return nil, errors.New(cardNetErr(err))
		}
		resp.Body.Close()
		return nil, fmt.Errorf("it refused the connection with the code %d", resp.StatusCode)
	}
	ws.SetReadLimit(maxEvent)
	return &relay{ws: ws, ctx: ctx}, nil
}

// cardNetErr is netErr in the words of a card relay.
func cardNetErr(err error) string {
	switch netErr(err) {
	case "the host did not answer in time":
		return "it did not answer in time"
	case "the host's certificate does not hold":
		return "its certificate does not hold"
	case "nothing answered at the host's name":
		return "nothing answered at its name"
	}
	return "the connection failed: check this machine's network"
}

// cardEnded is ended in the words of a card relay.
func cardEnded(r *relay, err error) error {
	switch {
	case r.ctx.Err() != nil:
		return errors.New("it did not answer in time")
	case errors.Is(err, websocket.ErrMessageTooBig):
		return errors.New("it sent a message past 64 KiB")
	}
	return errors.New("it ended the talk before its answer was whole")
}

// cardFilter is the one request of find (3.6): the kind, until and the
// limit, and no key.
type cardFilter struct {
	Kinds []int `json:"kinds"`
	Until int64 `json:"until"`
	Limit int   `json:"limit"`
}

// ask sends the one request, and reads each event until the relay says
// that it has no more. A message for another request is passed over, an
// AUTH challenge too. More than 1000 events, a CLOSED, or an end before
// EOSE fails the relay: what it sent before is not given.
func (c cardLink) ask(ctx context.Context, url string, until int64) ([]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.l.t.relay)
	defer cancel()
	r, err := c.dial(ctx, url)
	if err != nil {
		return nil, err
	}
	defer r.close()
	const sub = "cards"
	if err := r.sendCard("REQ", sub, cardFilter{Kinds: []int{cardKind}, Until: until, Limit: maxWraps}); err != nil {
		return nil, err
	}
	var out []json.RawMessage
	for {
		label, m, err := r.nextCard()
		if err != nil {
			return nil, err
		}
		var id string
		if len(m) == 0 || json.Unmarshal(m[0], &id) != nil || id != sub {
			continue
		}
		switch label {
		case "EVENT":
			if len(m) != 2 {
				return nil, errCardForm
			}
			if len(out) >= maxWraps {
				return nil, errors.New("it sent more than the 1000 events that the request allowed")
			}
			out = append(out, m[1])
		case "EOSE":
			return out, nil
		case "CLOSED":
			return nil, errors.New("it closed the request, which this tool counts as no answer. A relay that asks for AUTH closes it so: this tool answers no AUTH")
		}
	}
}

var errCardForm = errors.New("it sent a message that is not of its form")

func (r *relay) sendCard(v ...any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := r.ws.Write(r.ctx, websocket.MessageText, b); err != nil {
		return cardEnded(r, err)
	}
	return nil
}

func (r *relay) nextCard() (string, []json.RawMessage, error) {
	_, b, err := r.ws.Read(r.ctx)
	if err != nil {
		return "", nil, cardEnded(r, err)
	}
	var m []json.RawMessage
	var label string
	if json.Unmarshal(b, &m) != nil || len(m) == 0 || json.Unmarshal(m[0], &label) != nil {
		return "", nil, errCardForm
	}
	return label, m[1:], nil
}

// What a relay did with an event (3.5).
const (
	putOK      = iota // it answered OK true
	putRefused        // it answered OK false, or was not reached
	putUnknown        // the event went out, or may have, with no OK
)

// put sends one event to one relay, on its own connection, and gives
// what came back, with the relay's words for a refusal. An AUTH challenge
// is passed over.
func (c cardLink) put(ctx context.Context, url string, ev nostr.Event) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, c.l.t.relay)
	defer cancel()
	r, err := c.dial(ctx, url)
	if err != nil {
		return putRefused, err.Error()
	}
	defer r.close()
	if err := r.sendCard("EVENT", ev); err != nil {
		return putUnknown, err.Error()
	}
	for {
		label, m, err := r.nextCard()
		if err != nil {
			return putUnknown, err.Error()
		}
		var got, why string
		var ok bool
		if label != "OK" || len(m) != 3 || json.Unmarshal(m[0], &got) != nil || got != ev.ID {
			continue
		}
		if json.Unmarshal(m[1], &ok) != nil || json.Unmarshal(m[2], &why) != nil {
			return putUnknown, errCardForm.Error()
		}
		if ok {
			return putOK, ""
		}
		return putRefused, said(asciiCut(why, 120))
	}
}
