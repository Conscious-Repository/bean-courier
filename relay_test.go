package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

const gateLine = "not this address, ask the operator for the current one"

// G1: the first segment of the path, as the request wrote it, is the secret.
func TestG1Gate(t *testing.T) {
	f := start(t, testLimits(), "")
	for _, uri := range []string{
		"/", "/x", "//" + testSecret, "/./" + testSecret, "/" + testSecret[:25] + "%7a",
		"/%2e/" + testSecret, "/" + strings.ToUpper(testSecret), "/" + testSecret + "x",
		"*", "/list", "/upload", "/" + testSecret[:25],
	} {
		for _, m := range []string{"GET", "OPTIONS", "PUT", "DELETE"} {
			resp := f.raw(m + " " + uri + " HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != 403 || string(body) != gateLine+"\n" {
				t.Errorf("%s %s: %d %q", m, uri, resp.StatusCode, body)
			}
		}
	}
	// An upgrade to a wrong path gets 403 too.
	_, resp, err := websocket.Dial(context.Background(), "ws://"+f.addr+"/"+strings.ToUpper(testSecret), nil)
	if err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatalf("an upgrade to a wrong path: %v %v", err, resp)
	}
	// The right path opens the relay.
	f.dial()
	if resp := f.raw("GET /" + testSecret + "/upload HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); resp.StatusCode != 404 {
		t.Fatalf("inside the gate: %d", resp.StatusCode)
	}
}

// G2: the secret has one form, and a stop closes each socket with the code
// for a restart.
func TestG2SecretAndRestart(t *testing.T) {
	for _, s := range []string{"", "abc", strings.ToUpper(testSecret), testSecret + "a", "abcdefghijklmnopqrstuvwxy1", "abcdefghijklmnopqrstuvwxy/"} {
		if _, err := New("ws://127.0.0.1:1", s, stateDir(t), testLimits(), time.Now, nil); err == nil {
			t.Errorf("the secret %q was taken", s)
		}
	}
	for _, p := range []string{"http://x", "ws://x/path", "ws://", "wss://x?q=1"} {
		if _, err := New(p, testSecret, stateDir(t), testLimits(), time.Now, nil); err == nil {
			t.Errorf("the public address %q was taken", p)
		}
	}
	f := start(t, testLimits(), "")
	c := f.dial()
	go f.h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, err := c.ws.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusServiceRestart {
		t.Fatalf("a stop closed with %v", err)
	}
}

// signUpper signs an event whose key is in upper case: its id and its
// signature hold, and only the form is wrong.
func signUpper(t *testing.T, e *nostr.Event) {
	sk, _ := btcec.NewPrivateKey()
	pk := schnorr.SerializePubKey(sk.PubKey())
	e.PubKey = strings.ToUpper(fmt.Sprintf("%x", pk))
	e.ID = e.GetID()
	id, _ := hexBytes(e.ID)
	sig, err := schnorr.Sign(sk, id)
	if err != nil {
		t.Fatal(err)
	}
	e.Sig = fmt.Sprintf("%x", sig.Serialize())
	if ok, _ := e.CheckSignature(); !ok || !e.CheckID() {
		t.Fatal("the event in upper case does not hold")
	}
}

func hexBytes(s string) ([]byte, error) {
	b := make([]byte, len(s)/2)
	_, err := fmt.Sscanf(s, "%x", &b)
	return b, err
}

// R1: CheckID, then the signature; the form of the id and the key; kind 1059.
func TestR1Event(t *testing.T) {
	f := start(t, testLimits(), "")
	c := f.dial()
	_, p := newKey()
	exp, now := f.clk.unix()+3600, f.clk.unix()
	if ok, why := c.publish(wrap(t, p, exp, now)); !ok {
		t.Fatalf("a good wrap: %s", why)
	}
	other := wrap(t, p, exp, now)
	other.ID = wrap(t, p, exp, now).ID // a good signature with another id
	dots := wrap(t, p, exp, now)
	dots.ID = "../../x"
	upper := nostr.Event{Kind: 1059, CreatedAt: nostr.Timestamp(now), Tags: nostr.Tags{{"p", p}, {"expiration", fmt.Sprint(exp)}}}
	signUpper(t, &upper)
	sig := wrap(t, p, exp, now)
	sig.Sig = strings.ToUpper(sig.Sig)
	bad := []nostr.Event{other, dots, upper, sig}
	for _, k := range []int{1, 5, 13, 22242} {
		bad = append(bad, wrap(t, p, exp, now, func(e *nostr.Event) { e.Kind = k }))
	}
	for i, e := range bad {
		if ok, why := c.publish(e); ok || !strings.Contains(why, ": ") {
			t.Errorf("case %d was taken: %s", i, why)
		}
	}
	if n := len(f.files("wraps")); n != 1 {
		t.Fatalf("%d wraps are stored", n)
	}
}

// R2: exactly two tags, a p of 64 hex digits and an expiration in digits.
func TestR2Tags(t *testing.T) {
	f := start(t, testLimits(), "")
	c := f.dial()
	_, p := newKey()
	_, q := newKey()
	exp := fmt.Sprint(f.clk.unix() + 3600)
	for i, tags := range []nostr.Tags{
		{{"expiration", exp}},
		{{"p", p}, {"p", q}, {"expiration", exp}},
		{{"p", p, "wss://relay"}, {"expiration", exp}},
		{{"p", p}, {"expiration", exp}, {"e", q}},
		{{"p", p}},
		{{"p", p}, {"p", q}},
		{{"p", strings.ToUpper(p)}, {"expiration", exp}},
		{{"p", p}, {"expiration", "+" + exp}},
		{{"p", p}, {"expiration", "0" + exp}},
		{{"p", p}, {"expiration", exp}, {"expiration", exp}},
		{{"expiration", "0"}, {"expiration", exp}, {"p", p}},
		{{"expiration", "00"}, {"p", p}, {"expiration", exp}},
	} {
		e := wrap(t, p, 0, f.clk.unix(), func(e *nostr.Event) { e.Tags = tags })
		if ok, why := c.publish(e); ok {
			t.Errorf("case %d was taken: %s", i, why)
		}
	}
	if n := len(f.files("wraps")); n != 0 {
		t.Fatalf("%d wraps are stored", n)
	}
}

// R3: the expiration is after now, and at most 7 days, one hour and 5
// minutes ahead.
func TestR3Expiration(t *testing.T) {
	lim := testLimits()
	f := start(t, lim, "")
	c := f.dial()
	_, p := newKey()
	now := f.clk.unix()
	top := now + int64((lim.Keep + lim.Round + lim.Skew).Seconds())
	for exp, want := range map[int64]bool{now: false, now + 1: true, top: true, top + 1: false} {
		if ok, why := c.publish(wrap(t, p, exp, now)); ok != want {
			t.Errorf("expiration now%+d: %v %s", exp-now, ok, why)
		}
	}
}

// R4: a time in the past is never refused; one more than 5 minutes ahead is.
func TestR4CreatedAt(t *testing.T) {
	f := start(t, testLimits(), "")
	c := f.dial()
	_, p := newKey()
	now, exp := f.clk.unix(), f.clk.unix()+3600
	for at, want := range map[int64]bool{now - 2*86400: true, now - 400*86400: true, 0: true, -1: false, now + 300: true, now + 301: false, now + 3600: false} {
		if ok, why := c.publish(wrap(t, p, exp, at)); ok != want {
			t.Errorf("created at now%+d: %v %s", at-now, ok, why)
		}
	}
}

// R5: an AUTH answers this connection's challenge, for this address exactly.
func TestR5Auth(t *testing.T) {
	f := start(t, testLimits(), "wss://host.example")
	addr := "wss://host.example/" + testSecret
	sk, pk := newKey()
	c, d := f.dial(), f.dial()
	if c.challenge == d.challenge || len(c.challenge) != 32 {
		t.Fatalf("challenges: %q %q", c.challenge, d.challenge)
	}
	cases := map[string][]func(*nostr.Event){
		"a wrong challenge":               {func(e *nostr.Event) { e.Tags[1][1] = strings.Repeat("0", 32) }},
		"the challenge of another socket": {func(e *nostr.Event) { e.Tags[1][1] = d.challenge }},
		"another host":                    {func(e *nostr.Event) { e.Tags[0][1] = "wss://other.example/" + testSecret }},
		"another path":                    {func(e *nostr.Event) { e.Tags[0][1] = "wss://host.example/" + testSecret + "/x" }},
		"no path":                         {func(e *nostr.Event) { e.Tags[0][1] = "wss://host.example" }},
		":443 added":                      {func(e *nostr.Event) { e.Tags[0][1] = "wss://host.example:443/" + testSecret }},
		"another scheme":                  {func(e *nostr.Event) { e.Tags[0][1] = "ws://host.example/" + testSecret }},
		"two relay tags":                  {func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"relay", addr}) }},
		"two challenge tags":              {func(e *nostr.Event) { e.Tags = append(e.Tags, nostr.Tag{"challenge", c.challenge}) }},
		"an old time":                     {func(e *nostr.Event) { e.CreatedAt -= 3600 }},
		"another kind":                    {func(e *nostr.Event) { e.Kind = 1059 }},
	}
	for name, mod := range cases {
		if ok, why := c.authAs(sk, addr, mod...); ok || !strings.Contains(why, "address exactly as the operator gave it") {
			t.Errorf("%s was taken: %s", name, why)
		}
		if m := c.ask("q", filterFor(pk)); m[len(m)-1][0] != "CLOSED" || !strings.HasPrefix(m[len(m)-1][2].(string), "auth-required:") {
			t.Fatalf("after %s: %v", name, m)
		}
	}
	// Another id with a good signature.
	pk2, _ := nostr.GetPublicKey(sk)
	e := nostr.Event{PubKey: pk2, Kind: 22242, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"relay", addr}, {"challenge", c.challenge}}}
	e.Sign(sk)
	e.ID = strings.Repeat("a", 64)
	c.send("AUTH", e)
	if m := c.read(); m[2] != false {
		t.Fatalf("an AUTH with another id: %v", m)
	}
	if ok, why := c.authAs(sk, addr); !ok {
		t.Fatalf("a good AUTH: %s", why)
	}
}

// R6: one filter, by kind 1059 and the reader's own p, after AUTH.
func TestR6Filter(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	tk, tp := newKey()
	_, other := newKey()
	w := f.dial()
	w.publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix()))
	c := f.dial()
	// Before AUTH: the challenge again, and auth-required.
	m := c.ask("a", filterFor(pk))
	if len(m) != 2 || m[0][0] != "AUTH" || m[0][1] != c.challenge || !strings.HasPrefix(m[1][2].(string), "auth-required:") {
		t.Fatalf("before AUTH: %v", m)
	}
	third := f.dial()
	third.authAs(tk, f.relay)
	if m := third.ask("t", filterFor(pk)); events(m) != 0 || m[0][0] != "CLOSED" || !strings.HasPrefix(m[0][2].(string), "restricted:") {
		t.Fatalf("a third key by the reader's p: %v", m)
	}
	_ = tp
	c.authAs(sk, f.relay)
	k := []int{1059}
	for name, args := range map[string][]any{
		"ids":           {map[string]any{"kinds": k, "#p": []string{pk}, "ids": []string{other}}},
		"authors":       {map[string]any{"kinds": k, "#p": []string{pk}, "authors": []string{other}}},
		"a search":      {map[string]any{"kinds": k, "#p": []string{pk}, "search": "x"}},
		"#e":            {map[string]any{"kinds": k, "#p": []string{pk}, "#e": []string{other}}},
		"two keys":      {map[string]any{"kinds": k, "#p": []string{pk, other}}},
		"another key":   {map[string]any{"kinds": k, "#p": []string{other}}},
		"two kinds":     {map[string]any{"kinds": []int{1059, 1}, "#p": []string{pk}}},
		"kind 1":        {map[string]any{"kinds": []int{1}, "#p": []string{pk}}},
		"no kinds":      {map[string]any{"#p": []string{pk}}},
		"no p":          {map[string]any{"kinds": k}},
		"a bad limit":   {map[string]any{"kinds": k, "#p": []string{pk}, "limit": -1}},
		"a float since": {map[string]any{"kinds": k, "#p": []string{pk}, "since": 1.5}},
		"no filter":     {},
		"two filters":   {filterFor(pk), filterFor(pk)},
		"a list":        {[]any{filterFor(pk)}},
	} {
		m := c.ask("r", args...)
		if events(m) != 0 || len(m) != 1 || m[0][0] != "CLOSED" || !strings.HasPrefix(m[0][2].(string), "restricted:") {
			t.Errorf("%s: %v", name, m)
		}
	}
	for _, id := range []string{"", strings.Repeat("x", 65)} {
		if m := c.ask(id, filterFor(pk)); m[0][0] != "NOTICE" {
			t.Errorf("an id of %d: %v", len(id), m)
		}
	}
	if m := c.ask(strings.Repeat("x", 64), filterFor(pk)); events(m) != 1 {
		t.Fatalf("the reader's own request: %v", m)
	}
	since := map[string]any{"kinds": k, "#p": []string{pk}, "since": f.clk.unix() + 1, "until": f.clk.unix() + 2, "limit": 5}
	if m := c.ask("s", since); events(m) != 0 || m[0][0] != "EOSE" {
		t.Fatalf("since and until: %v", m)
	}
}

// R7: the reader's wraps, the newest first, at most the cap, then EOSE and
// nothing more.
func TestR7Answer(t *testing.T) {
	lim := testLimits()
	lim.Answer = 2
	f := start(t, lim, "")
	sk, pk := newKey()
	w := f.dial()
	now := f.clk.unix()
	var ids []string
	for i := range 3 {
		e := wrap(t, pk, now+3600, now-int64(100*(3-i)))
		w.publish(e)
		ids = append(ids, e.ID)
	}
	c := f.dial()
	c.authAs(sk, f.relay)
	m := c.ask("a", filterFor(pk))
	if events(m) != 2 || m[0][2].(map[string]any)["id"] != ids[2] || m[1][2].(map[string]any)["id"] != ids[1] || m[2][0] != "EOSE" {
		t.Fatalf("the answer: %v", m)
	}
	more := filterFor(pk)
	more["limit"] = 1000
	if m := c.ask("m", more); events(m) != 2 {
		t.Fatalf("limit 1000 past the cap: %v", m)
	}
	one := filterFor(pk)
	one["limit"] = 1
	if m := c.ask("b", one); events(m) != 1 || m[0][2].(map[string]any)["id"] != ids[2] {
		t.Fatalf("limit 1: %v", m)
	}
	w.publish(wrap(t, pk, now+3600, now))
	if m := c.read(); m != nil {
		t.Fatalf("after EOSE: %v", m)
	}
}

// R7: of two wraps of one second, the lower id comes first, whatever their
// expirations (NIP-01).
func TestR7Tie(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	w := f.dial()
	now := f.clk.unix()
	a, b := wrap(t, pk, now+3600, now), wrap(t, pk, now+7200, now)
	for a.ID < b.ID { // the one that expires first has the higher id
		a = wrap(t, pk, now+3600, now)
		b = wrap(t, pk, now+7200, now)
	}
	w.publish(a)
	w.publish(b)
	c := f.dial()
	c.authAs(sk, f.relay)
	m := c.ask("a", filterFor(pk))
	if events(m) != 2 || m[0][2].(map[string]any)["id"] != b.ID {
		t.Fatalf("the answer: %v", m)
	}
}

// R8: no wrap is served after its expiration; the sweep removes it and
// its folder.
func TestR8Expired(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	exp := f.clk.unix() + 3600
	w := f.dial()
	w.publish(wrap(t, pk, exp, f.clk.unix()))
	c := f.dial()
	c.authAs(sk, f.relay)
	if events(c.ask("a", filterFor(pk))) != 1 {
		t.Fatal("not served before its expiration")
	}
	f.clk.add(3599 * time.Second)
	f.h.store.Sweep(false)
	if events(c.ask("b", filterFor(pk))) != 1 {
		t.Fatal("not served a second before its expiration")
	}
	f.clk.add(time.Second)
	if events(c.ask("c", filterFor(pk))) != 0 {
		t.Fatal("served at its expiration")
	}
	if len(f.files("wraps")) != 1 {
		t.Fatal("the file went before a sweep")
	}
	f.h.store.Sweep(false)
	if _, err := os.Stat(filepath.Join(f.dir, "wraps", pk)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder of the reader stays: %v", err)
	}
	if f.h.store.wraps != 0 {
		t.Fatalf("the count is %d", f.h.store.wraps)
	}
}

// R9: a message over 16 KiB closes the socket with the code for too big.
func TestR9ReadLimit(t *testing.T) {
	lim := testLimits()
	f := start(t, lim, "")
	ok := f.dial()
	ok.send("NOTICE", strings.Repeat("x", int(lim.Message)-13))
	if m := ok.read(); m == nil || m[0] != "NOTICE" {
		t.Fatalf("a message at the limit: %v", m)
	}
	c := f.dial()
	c.send("NOTICE", strings.Repeat("x", int(lim.Message)-12))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, err := c.ws.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Fatalf("one byte over: %v", err)
	}
}

// R10: a wrap that the host holds gets OK true, also when the host is full.
// R11: a full host refuses a new wrap, and a socket past the cap.
func TestR10R11Caps(t *testing.T) {
	lim := testLimits()
	lim.Wraps, lim.Sockets = 1, 2
	f := start(t, lim, "")
	_, pk := newKey()
	c := f.dial()
	e := wrap(t, pk, f.clk.unix()+3600, f.clk.unix())
	if ok, _ := c.publish(e); !ok {
		t.Fatal("the first wrap")
	}
	if ok, why := c.publish(e); !ok || !strings.HasPrefix(why, "duplicate:") {
		t.Fatalf("the same wrap again, when full: %v %s", ok, why)
	}
	ok, why := c.publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix()))
	if words, found := strings.CutPrefix(why, "blocked: "); ok || !found || strings.Contains(words, ":") {
		t.Fatalf("a new wrap, when full: %v %s", ok, why)
	}
	if n := len(f.files("wraps")); n != 1 {
		t.Fatalf("%d files", n)
	}
	f.dial()
	_, resp, err := websocket.Dial(context.Background(), f.relay, nil)
	if err == nil || resp == nil || resp.StatusCode != 503 {
		t.Fatalf("a socket past the cap: %v", err)
	}
	refused(t, resp, 503)
	if !strings.Contains(f.log.String(), "cap: wraps") || !strings.Contains(f.log.String(), "cap: sockets") {
		t.Fatalf("the log has no cap: %s", f.log.String())
	}
}

// R12: a wrap is stored and served as the library writes it again. The
// library refuses an eighth member, so the test sends spaces, another
// order of members, and an escape.
func TestR12AsWrittenAgain(t *testing.T) {
	f := start(t, testLimits(), "")
	sk, pk := newKey()
	e := wrap(t, pk, f.clk.unix()+3600, f.clk.unix(), func(e *nostr.Event) { e.Content = "sealed" })
	odd := fmt.Sprintf(`["EVENT", { "sig" : %q, "content" : "seal\u0065d", "tags" : [ [ "p", %q ], [ "expiration", "%d" ] ], "kind" : 1059, "created_at" : %d, "pubkey" : %q, "id" : %q } ]`,
		e.Sig, pk, f.clk.unix()+3600, e.CreatedAt, e.PubKey, e.ID)
	w := f.dial()
	w.sendRaw([]byte(odd))
	if m := w.read(); len(m) != 4 || m[2] != true {
		t.Fatalf("the wrap: %v", m)
	}
	w.sendRaw([]byte(`["EVENT",` + strings.TrimSuffix(mustJSON(e), "}") + `,"extra":1}]`))
	if m := w.read(); m[0] != "NOTICE" {
		t.Fatalf("an eighth member: %v", m)
	}
	c := f.dial()
	c.authAs(sk, f.relay)
	c.send("REQ", "a", filterFor(pk))
	want, _ := e.MarshalJSON()
	if got := string(c.readRaw()); got != `["EVENT","a",`+string(want)+`]` {
		t.Fatalf("the wrap came back as\n%s\nwant\n%s", got, want)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// R13, a test of an absence: an EVENT needs no AUTH, and no other message
// gets data.
func TestR13OtherMessages(t *testing.T) {
	f := start(t, testLimits(), "")
	c := f.dial()
	_, pk := newKey()
	if ok, _ := c.publish(wrap(t, pk, f.clk.unix()+3600, f.clk.unix())); !ok {
		t.Fatal("an EVENT with no AUTH")
	}
	c.send("COUNT", "c", filterFor(pk))
	if m := c.read(); m[0] != "CLOSED" || m[1] != "c" || !strings.HasPrefix(m[2].(string), "unsupported:") {
		t.Fatalf("COUNT: %v", m)
	}
	for _, msg := range []string{`["COUNT",5,{}]`, `["NEG-OPEN","x",{},""]`, `["EOSE","x"]`, `{}`, `not json`, `[]`, `["EVENT",{"kind":"x"}]`} {
		c.sendRaw([]byte(msg))
		if m := c.read(); m == nil || m[0] != "NOTICE" {
			t.Errorf("%s: %v", msg, m)
		}
	}
	c.ws.Write(context.Background(), websocket.MessageBinary, []byte("[]"))
	if m := c.read(); m == nil || m[0] != "NOTICE" {
		t.Fatalf("a binary message: %v", m)
	}
	c.send("CLOSE", "c")
	if m := c.read(); m != nil {
		t.Fatalf("CLOSE: %v", m)
	}
}

// A byte that is not UTF-8 grows sixfold when the host writes the event,
// so a wrap of 16 KB passed the reader's 64 KiB and stopped each answer.
// What the host stores is what was signed, and fits in an answer.
func TestStoredWrapFitsAnAnswer(t *testing.T) {
	f := start(t, testLimits(), "")
	_, p := newKey()
	now := f.clk.unix()
	c := f.dial()
	for name, content := range map[string]string{
		"not UTF-8":        strings.Repeat("\xff", 15500),
		"one byte of that": "\xff",
	} {
		e := wrap(t, p, now+600, now, func(e *nostr.Event) { e.Content = content })
		// As a hostile client writes it, the bytes as they are.
		c.sendRaw([]byte(fmt.Sprintf(`["EVENT",{"id":"%s","pubkey":"%s","created_at":%d,"kind":1059,"tags":[["p","%s"],["expiration","%d"]],"content":"%s","sig":"%s"}]`,
			e.ID, e.PubKey, e.CreatedAt, p, now+600, content, e.Sig)))
		if m := c.read(); len(m) < 3 || m[2] != false {
			t.Errorf("%s: %v", name, m)
		}
	}
	if n := len(f.files("wraps")); n != 0 {
		t.Errorf("%d wraps stored", n)
	}
	if ok, why := c.publish(wrap(t, p, now+600, now, func(e *nostr.Event) { e.Content = "größe 漢字 \"\\" })); !ok {
		t.Errorf("a good wrap: %s", why)
	}
	big := wrap(t, p, now+600, now, func(e *nostr.Event) { e.Content = strings.Repeat("x", maxStored) })
	if raw, _ := big.MarshalJSON(); storable(raw) {
		t.Error("an event past the size of an answer is storable")
	}
}
