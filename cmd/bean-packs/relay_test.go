package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestRelayRequest: each request holds the kind, the mark, one key and
// the limit, and no other member. One request for each key, each closed.
func TestRelayRequest(t *testing.T) {
	r := newReader(t)
	other := newSigner(t)
	r.choices("publisher "+r.signer.pk+" lab-a", "publisher "+other.pk+" lab-b", "relay "+r.relay.url())
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	reqs := r.relay.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want one for each key", len(reqs))
	}
	for i, key := range []string{r.signer.pk, other.pk} {
		var m []json.RawMessage
		json.Unmarshal(reqs[i], &m)
		if len(m) != 3 {
			t.Fatalf("a request of %d parts: %s", len(m), reqs[i])
		}
		var f map[string]any
		json.Unmarshal(m[2], &f)
		want := map[string]any{"kinds": []any{1063.0}, "#t": []any{"bean-pack"}, "authors": []any{key}, "limit": 1000.0}
		if !reflect.DeepEqual(f, want) {
			t.Errorf("the filter is %v, want %v", f, want)
		}
	}
	r.relay.mu.Lock()
	closes := r.relay.closes
	r.relay.mu.Unlock()
	if closes != 2 {
		t.Errorf("%d requests closed, want 2", closes)
	}
	has(t, out, "0 announcements of these keys from this relay.")
}

// TestRelayNeedsLines: with no publisher line, find dials nothing and
// reads no file. With no relay line and no -file, it stops.
func TestRelayNeedsLines(t *testing.T) {
	r := newReader(t)
	r.choices("relay " + r.relay.url())
	out, code := r.run("find")
	exitIs(t, code, 1, out)
	has(t, out, "has no publisher line")
	out, code = r.run("find", "-file", r.dir+"/no such file")
	exitIs(t, code, 1, out)
	has(t, out, "has no publisher line")
	if len(r.relay.requests()) != 0 {
		t.Fatal("a request with no key")
	}
	r.choices("publisher " + r.signer.pk + " lab-a")
	out, code = r.run("find")
	exitIs(t, code, 1, out)
	has(t, out, "has no relay line")
}

// TestRelayAuth: a challenge gets no answer, and the request still goes.
func TestRelayAuth(t *testing.T) {
	r := newReader(t)
	got := make(chan string, 10)
	r.relay.first = func(ctx context.Context, c *websocket.Conn) {
		send(ctx, c, "AUTH", "a-made-up-challenge")
	}
	r.relay.play = func(ctx context.Context, c *websocket.Conn, sub, author string) bool {
		got <- "REQ"
		return false
	}
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, exampleDigest, "t")))
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	if entries(out) != 1 {
		t.Fatalf("one entry:\n%s", out)
	}
	for _, q := range r.relay.requests() {
		if strings.Contains(string(q), "AUTH") {
			t.Fatal("the tool answered the challenge")
		}
	}
}

// relayFails plays one relay that fails, and holds that it gives no
// entry, also for what it sent before. It gives the output.
func relayFails(t *testing.T, play func(ctx context.Context, c *websocket.Conn, sub string) bool) string {
	t.Helper()
	r := newReader(t)
	other := newSigner(t)
	r.choices("publisher "+r.signer.pk+" lab-a", "publisher "+other.pk+" lab-b", "relay "+r.relay.url())
	good := raw(t, r.signer.announce(t, exampleDigest, "sent before the fault"))
	r.relay.hold(r.signer.pk, good)
	r.relay.play = func(ctx context.Context, c *websocket.Conn, sub, author string) bool {
		if author != other.pk {
			return false
		}
		sendRaw(ctx, c, sub, good)
		return play(ctx, c, sub)
	}
	out, code := r.run("find")
	exitIs(t, code, 1, out)
	if entries(out) != 0 {
		t.Fatalf("a relay that failed gave an entry:\n%s", out)
	}
	hasNot(t, out, "sent before the fault", "0 announcements of these keys")
	has(t, out, r.relay.url()+" failed: ", "Nothing that it sent is shown.", "1 relay of 1 did not answer whole", "No relay answered whole, so nothing is shown.")
	return out
}

func TestRelayEndsEarly(t *testing.T) {
	relayFails(t, func(ctx context.Context, c *websocket.Conn, sub string) bool {
		c.Close(websocket.StatusNormalClosure, "")
		return true
	})
}

// TestRelayClosed: a CLOSED is no empty result, and its reason is quoted.
func TestRelayClosed(t *testing.T) {
	out := relayFails(t, func(ctx context.Context, c *websocket.Conn, sub string) bool {
		send(ctx, c, "CLOSED", sub, "blocked: \x1b[31mred\" and \\ and\nnew line")
		return true
	})
	has(t, out, `it refused the request, and it said: "blocked: ?[31mred\" and \\ and?new line"`)
}

// TestRelayTooMany: 1001 events for one request fail the relay, whatever
// they are. 1000 show, with a line that more may wait.
func TestRelayTooMany(t *testing.T) {
	relayFails(t, func(ctx context.Context, c *websocket.Conn, sub string) bool {
		for i := 0; i < 1000; i++ {
			sendRaw(ctx, c, sub, json.RawMessage(`{}`))
		}
		send(ctx, c, "EOSE", sub)
		return true
	})
	r := newReader(t)
	one := raw(t, r.signer.announce(t, exampleDigest, "t"))
	for i := 0; i < 1000; i++ {
		r.relay.hold(r.signer.pk, one)
	}
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	has(t, out, r.relay.url()+" gave 1000 events for the key "+r.signer.pk+", the most that one request takes. More may wait there.")
	if entries(out) != 1 {
		t.Fatalf("one entry, by its id:\n%s", out)
	}
}

// TestRelayBigMessage: a message past 64 KiB ends the talk.
func TestRelayBigMessage(t *testing.T) {
	out := relayFails(t, func(ctx context.Context, c *websocket.Conn, sub string) bool {
		sendRaw(ctx, c, sub, json.RawMessage(`{"pad":"`+strings.Repeat("a", maxEvent)+`"}`))
		send(ctx, c, "EOSE", sub)
		return true
	})
	has(t, out, "it sent a message past 64 KiB")
}

// TestRelayStall: a relay that sends a part and then nothing is cut at
// its time.
func TestRelayStall(t *testing.T) {
	start := time.Now()
	out := relayFails(t, func(ctx context.Context, c *websocket.Conn, sub string) bool {
		<-ctx.Done()
		return true
	})
	has(t, out, "it did not answer in time")
	if d := time.Since(start); d > testWait.relay+5*time.Second {
		t.Fatalf("the stall took %s", d)
	}
}

// TestRelayOtherRequest: a message for another request is passed over.
func TestRelayOtherRequest(t *testing.T) {
	r := newReader(t)
	r.relay.play = func(ctx context.Context, c *websocket.Conn, sub, author string) bool {
		sendRaw(ctx, c, "not-the-tools", raw(t, r.signer.announce(t, exampleDigest, "for another request")))
		send(ctx, c, "EOSE", "not-the-tools")
		send(ctx, c, "CLOSED", "not-the-tools", "no")
		sendRaw(ctx, c, sub, raw(t, r.signer.announce(t, exampleDigest, "for the request")))
		send(ctx, c, "EOSE", sub)
		return true
	}
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	hasNot(t, out, "for another request")
	has(t, out, `"for the request"`, "Left out: 0 events with a signature that does not hold, 0 of another form, 0 that were not asked for.")
}

// TestRelayOneOfTwo: a relay that fails is named apart. The other's
// entries show, and the exit is 1. Nothing found differs from a failure.
func TestRelayOneOfTwo(t *testing.T) {
	r := newReader(t)
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, exampleDigest, "from the good relay")))
	r.choices("publisher "+r.signer.pk+" lab-a", "relay "+r.relay.url(), "relay wss://127.0.0.1:1")
	out, code := r.run("find")
	exitIs(t, code, 1, out)
	has(t, out, "from the good relay", "1 announcement of 1 key from 1 relay.", "wss://127.0.0.1:1 failed: nothing answered at its name.")
}
