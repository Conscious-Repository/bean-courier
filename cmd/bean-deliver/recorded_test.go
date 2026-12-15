package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// The tests that play recorded exchanges (3.11). A stand-in plays a file
// of frames or of HTTP answers from testdata. The keys in them are made
// up, and the clock is the one of the recording.

// inbox is a reader of the recordings, with an out folder, and the
// stand-in serving both packages.
func inbox(t *testing.T, frames string) (*person, *standIn, string) {
	si := newStandIn(t)
	si.frames = frames
	for _, n := range []string{"a", "b"} {
		r := recording(t, n)
		si.blobs[r.hash] = r.body
	}
	p := recordedReader(t, si)
	out := t.TempDir()
	return p, si, out
}

// TestRecordedRelay holds the words of each way that the relay ends
// before a whole answer: none is an empty inbox, and nothing is fetched
// (R3 to R7, the outages).
func TestRecordedRelay(t *testing.T) {
	for _, c := range []struct{ frames, answer, want string }{
		{"restart.frames", "", "receive: the host restarts, and it ended the conversation before its answer was whole. Run the command again in a minute. Nothing was fetched"},
		{"closed.frames", "", "receive: the relay refused the request (it said: restricted: ask for kind 1059 by the p tag of your own key after AUTH). Nothing was fetched"},
		{"auth-refused.frames", "", "receive: the relay refused the AUTH (it said: restricted: sign the challenge of this connection with the relay address exactly as the operator gave it). The address on record may not be current, or this machine's clock may be more than 10 minutes off. The person checks the clock first, then asks the operator for the current address. Nothing was fetched"},
		{"big.frames", "", "receive: the relay sent a message past 64 KiB. Nothing was fetched"},
		{"over.frames", "", "receive: the relay sent more than the 1000 notices that one answer holds. Nothing was fetched"},
		{"three-members.frames", "", "receive: the relay sent a message that is not of its form. Nothing was fetched"},
		{"", "gate-403", "receive: the relay answered 403 at the upgrade (it said: not this address, ask the operator for the current one). The address on record is not current, or was pasted wrong. The person asks the operator for the current one, moves the file host away under another name, and runs bean-deliver host at their own terminal. Nothing was fetched"},
		{"", "busy-503", "receive: the relay answered 503 at the upgrade (it said: the host has too many connections, try again later). Try again later. Nothing was fetched"},
	} {
		p, si, out := inbox(t, c.frames)
		if c.answer != "" {
			si.answer["UPGRADE"] = c.answer
		}
		p.refused(c.want+"\n", []string{testPass}, "receive", "-out", out)
		if si.logged("GET") != 0 {
			t.Errorf("%s%s: a blob was fetched", c.frames, c.answer)
		}
		if ls, _ := os.ReadDir(out); len(ls) != 0 {
			t.Errorf("%s%s: the folder holds a file", c.frames, c.answer)
		}
		if _, err := os.Stat(filepath.Join(p.dir, seenWraps)); !os.IsNotExist(err) {
			t.Errorf("%s%s: a notice was used up", c.frames, c.answer)
		}
	}
}

// TestRecordedReplay holds R14 and the share seen before in one answer.
// The same wrap twice is fetched once. A second wrap of the same notice
// finds its package in the folder already, and is an end.
func TestRecordedReplay(t *testing.T) {
	p, si, out := inbox(t, "replay.frames")
	a, b := recording(t, "a"), recording(t, "b")
	before := p.out.Len()
	p.must([]string{testPass}, "receive", "-out", out)
	said := p.out.String()[before:]
	for _, want := range []string{
		"receive: 2 packages wait, 1300 bytes in all, as the notices name them\n",
		"  " + filepath.Join(out, a.hash+".bean") + " is there already, from a package received at ",
		"receive: notices from the relay: 4. Packages received: 2. Seen before, and skipped: 1. In the folder already: 1.\n",
	} {
		if !strings.Contains(said, want) {
			t.Fatalf("receive does not say %q:\n%s", want, said)
		}
	}
	if si.logged("GET "+a.hash) != 1 || si.logged("GET "+b.hash) != 1 {
		t.Fatalf("the fetches: %v", si.log)
	}
	seen, _ := os.ReadFile(filepath.Join(p.dir, seenWraps))
	if n := strings.Count(string(seen), "\n"); n != 3 {
		t.Fatalf("seen-wraps holds %d lines, want three:\n%s", n, seen)
	}
	before = p.out.Len()
	p.must([]string{testPass}, "receive", "-out", out)
	if said := p.out.String()[before:]; !strings.Contains(said, "Packages received: 0. Seen before, and skipped: 4.") || strings.Contains(said, "wait") {
		t.Fatalf("a second run:\n%s", said)
	}
}

// again is a new wrap of a notice from the sender of the recordings to
// their reader, at the recorded clock.
func again(t *testing.T, n notice) json.RawMessage {
	spk, _ := nostr.GetPublicKey(senderSK)
	rpk, _ := nostr.GetPublicKey(readerSK)
	now := time.Unix(recordedAt, 0)
	w, err := buildWrap(senderSK, spk, rpk, n, expiration(now), now)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := w.MarshalJSON()
	return b
}

// TestSeenShare holds R22 and its one end. A share on seen-shares whose
// line names the notice's hash, with that file in the folder, is in the
// folder already: an end, and exit 0. With the file gone, of other bytes,
// or with another hash, it is refused: nothing is fetched, the wrap stays
// off seen-wraps, and the words name the line to remove. With that line
// gone, the next run fetches.
func TestSeenShare(t *testing.T) {
	p, si, out := inbox(t, "")
	a, b := recording(t, "a"), recording(t, "b")
	file := filepath.Join(out, a.hash+".bean")
	na := notice{sha256: a.hash, size: int64(len(a.body)), share: a.share}
	si.wraps = []json.RawMessage{readTestdata(t, "relay", "wrap-a.json")}
	p.must([]string{testPass}, "receive", "-out", out)
	si.wraps = []json.RawMessage{readTestdata(t, "relay", "wrap-a2.json")}
	before := p.out.Len()
	p.must([]string{testPass}, "receive", "-out", out)
	if said := p.out.String()[before:]; !strings.Contains(said, "  "+file+" is there already, from a package received at ") || !strings.Contains(said, "In the folder already: 1.") {
		t.Fatalf("the same share and its file:\n%s", said)
	}
	lines := func() int {
		b, _ := os.ReadFile(filepath.Join(p.dir, seenWraps))
		return strings.Count(string(b), "\n")
	}
	if lines() != 2 {
		t.Fatal("the wrap of a share in the folder is not on seen-wraps")
	}
	refused := func(name string, w json.RawMessage) {
		t.Helper()
		si.wraps = []json.RawMessage{w}
		gets, before := si.logged("GET"), p.out.Len()
		p.refused("receive: 1 of 1 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
		said := p.out.String()[before:]
		// A share seen before is not among the packages that wait (R23).
		if !strings.Contains(said, "  To take it again, the person removes line 1 of "+filepath.Join(p.dir, seenShares)+", and runs receive again.\n") || strings.Contains(said, "wait") || si.logged("GET") != gets || lines() != 2 {
			t.Fatalf("%s:\n%s", name, said)
		}
	}
	w3 := again(t, na)
	os.Rename(file, filepath.Join(t.TempDir(), "moved"))
	refused("the file gone", w3)
	os.WriteFile(file, make([]byte, len(a.body)), 0o600)
	refused("a file of other bytes", w3)
	// Another hash, with the file of that hash in the folder.
	os.WriteFile(filepath.Join(out, b.hash+".bean"), b.body, 0o600)
	refused("another hash", again(t, notice{sha256: b.hash, size: int64(len(b.body)), share: a.share}))
	// The line removed, and the file moved away: the next run fetches.
	os.Remove(file)
	p.edit(seenShares, func(s string) string { _, rest, _ := strings.Cut(s, "\n"); return rest })
	si.wraps = []json.RawMessage{w3}
	before = p.out.Len()
	p.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String()[before:], "Packages received: 1.") || si.logged("GET "+a.hash) != 2 {
		t.Fatalf("a run with the line removed:\n%s", p.out.String()[before:])
	}
}

// TestRecordedFolder holds R28: a file of the package's name is looked at
// before the fetch. With the same bytes it is an end, and asks for no
// blob. With other bytes it is not: the wrap stays off the list, and the
// words say to move it away.
func TestRecordedFolder(t *testing.T) {
	p, si, out := inbox(t, "two.frames")
	a, b := recording(t, "a"), recording(t, "b")
	os.WriteFile(filepath.Join(out, a.hash+".bean"), a.body, 0o600)
	// Other bytes of the same length, as a file cut by a stop and filled
	// by the disk.
	os.WriteFile(filepath.Join(out, b.hash+".bean"), make([]byte, len(b.body)), 0o600)
	before := p.out.Len()
	p.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	said := p.out.String()[before:]
	for _, want := range []string{
		"  " + filepath.Join(out, a.hash+".bean") + " is there already, with the bytes that the key pinned as sender named. Nothing was written.\n",
		"In the folder already: 1.",
		"  1 a file of that name is there with other bytes, or is no file. The person moves it away, and the next run tries again\n",
	} {
		if !strings.Contains(said, want) {
			t.Fatalf("receive does not say %q:\n%s", want, said)
		}
	}
	if si.logged("GET") != 0 {
		t.Fatalf("a blob was fetched for a name that is taken: %v", si.log)
	}
	seen, _ := os.ReadFile(filepath.Join(p.dir, seenWraps))
	if strings.Count(string(seen), "\n") != 1 {
		t.Fatalf("seen-wraps: %q", seen)
	}
	// The cut file moved away: the next run fetches b.
	os.Remove(filepath.Join(out, b.hash+".bean"))
	p.must([]string{testPass}, "receive", "-out", out)
	if got, _ := os.ReadFile(filepath.Join(out, b.hash+".bean")); string(got) != string(b.body) {
		t.Fatal("b was not written")
	}
}

// TestRecordedFetch holds R23 and R27. The line of what waits comes
// before the first request for a blob. A 404, no answer, another code
// and other bytes each have their count, and leave the notice off the
// list. Then a good run fetches each.
func TestRecordedFetch(t *testing.T) {
	a := recording(t, "a")
	for _, c := range []struct {
		name string
		set  func(si *standIn)
		want string
	}{
		{"a 404", func(si *standIn) { si.answer["GET"] = "gone-404" }, "  2 the host has no blob under that hash. It may have been taken back, or its 7 days by the host's stated rule are over. The person asks the sender to share again\n"},
		{"another code", func(si *standIn) { si.answer["GET"] = "store-500" }, "  2 the host did not serve the blob, and the next run tries again\n"},
		{"other bytes", func(si *standIn) { si.blobs[a.hash] = append([]byte("x"), a.body[1:]...) }, "  1 the host served other bytes than the notice names, and the next run tries again\n"},
		{"no answer", func(si *standIn) { si.s.Close() }, ""},
	} {
		p, si, out := inbox(t, "two.frames")
		var mu sync.Mutex
		at := -1
		si.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
			mu.Lock()
			if at < 0 {
				at = p.len()
			}
			mu.Unlock()
			if c.name != "no answer" {
				return false
			}
			// The relay answers, and the blob store does not: each
			// connection of a fetch is closed.
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return true
		}
		if c.name == "no answer" {
			c.want = "  2 the host did not answer, and the next run tries again\n"
		} else {
			c.set(si)
		}
		before := p.out.Len()
		p.refused("notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
		said := p.out.String()[before:]
		if !strings.Contains(said, c.want) {
			t.Fatalf("%s: receive does not say %q:\n%s", c.name, c.want, said)
		}
		mu.Lock()
		first := at
		mu.Unlock()
		if i := strings.Index(said, "receive: 2 packages wait, 1300 bytes in all, as the notices name them\n"); i < 0 || first < 0 || before+i >= first {
			t.Fatalf("%s: the line of what waits is not before the first fetch:\n%s", c.name, said)
		}
		// A good run then fetches what was not taken.
		delete(si.answer, "GET")
		delete(si.hook, "GET")
		si.blobs[a.hash] = a.body
		before = p.out.Len()
		p.must([]string{testPass}, "receive", "-out", out)
		if said := p.out.String()[before:]; !strings.Contains(said, "Packages received: ") || strings.Contains(said, "Packages received: 0.") {
			t.Fatalf("%s: the good run:\n%s", c.name, said)
		}
	}
}

// TestRecordedTimeouts holds N5 on the relay: a relay that sends its
// challenge and then nothing ends at the limit of the conversation, and
// a blob that stalls half way ends at the limit of no progress.
func TestRecordedTimeouts(t *testing.T) {
	short := &timeouts{dial: time.Second, relay: 300 * time.Millisecond, idle: 300 * time.Millisecond, blob: 5 * time.Second}
	p, _, out := inbox(t, "stall-challenge.frames")
	p.wait = short
	start := time.Now()
	p.refused("receive: the relay did not answer in time. Nothing was fetched\n", []string{testPass}, "receive", "-out", out)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the relay's limit took %v", d)
	}

	p, si, out := inbox(t, "two.frames")
	p.wait = short
	si.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Length", "600")
		w.WriteHeader(200)
		w.Write(make([]byte, 300))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return true
	}
	start = time.Now()
	p.refused("receive: 2 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "  2 the host did not answer, and the next run tries again\n") {
		t.Fatalf("a blob that stalls:\n%s", p.out.String())
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the limit of no progress took %v", d)
	}
	if ls, _ := os.ReadDir(out); len(ls) != 0 {
		t.Fatal("a half file stays")
	}
}

// TestRecordedFull holds R8: an answer of 1000 says that more may wait.
// A message of 64 KiB is read, and an EVENT of another subscription is
// not of the answer.
func TestRecordedFull(t *testing.T) {
	p, _, out := inbox(t, "full.frames")
	p.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "  The relay's answer holds 1000 notices, the most of one answer. More may wait, and this client does not ask for them.\n") ||
		!strings.Contains(p.out.String(), "Packages received: 1. Seen before, and skipped: 999.") {
		t.Fatalf("an answer of 1000:\n%s", p.out.String())
	}
	p, _, out = inbox(t, "edge.frames")
	p.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "Packages received: 1.") {
		t.Fatalf("a message of 64 KiB:\n%s", p.out.String())
	}
	p, _, out = inbox(t, "other-sub.frames")
	p.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String(), "receive: notices from the relay: 0.") {
		t.Fatalf("an EVENT of another subscription:\n%s", p.out.String())
	}
}
