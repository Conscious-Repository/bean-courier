package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestStoreNotice(t *testing.T) {
	n := notice{sha256: goodHash, size: 4000, share: "sha256:" + goodHash}
	v0 := `{"v":0,"sha256":"` + goodHash + `","size":4000,"share":"sha256:` + goodHash + `"}`
	if string(n.bytes()) != v0 || !n.valid() {
		t.Fatal("v0 changed")
	}
	limit := "https://" + strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("b", 61)
	for _, origin := range []string{"https://store.example", "https://s1-2.example:1", "https://127.0.0.1:8443", limit + ":65535"} {
		n.store = origin
		want := `{"v":1,"sha256":"` + goodHash + `","size":4000,"share":"sha256:` + goodHash + `","store":"` + origin + `"}`
		if string(n.bytes()) != want || !n.valid() {
			t.Fatalf("notice for %q: %s", origin, n.bytes())
		}
		reordered := `{"store":"` + origin + `", "v":1,` + v0[len(`{"v":0,`):]
		if got, err := readNotice([]byte(reordered)); err != nil || got != n {
			t.Fatalf("reordered: %v", err)
		}
	}
	n.store = "https://store.example"
	good := string(n.bytes())
	for _, bad := range []string{
		strings.Replace(good, `"v":1`, `"v":0`, 1),
		strings.Replace(good, `"v":1`, `"v":2`, 1),
		strings.Replace(good, `"store":`, `"store":"https://other","store":`, 1),
		strings.Replace(good, `"store":`, `"extra":1,"store":`, 1),
		strings.Replace(good, `"https://store.example"`, "null", 1),
		strings.Replace(good, n.store, n.store+`\u002f`, 1),
		good + strings.Repeat(" ", 513-len(good)),
	} {
		if _, err := readNotice([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []string{"", "http://s", "wss://s", "https://S", "https://user@s", "https://s/", "https://s?q",
		"https://s#x", "https://s:443", "https://s:0", "https://s:01", "https://s:65536", "https://s.", "https://.s",
		"https://s/" + madeUpSecret, "https://s%2f", "https://s\n", limit + "b"} {
		if _, err := readNotice([]byte(strings.Replace(good, n.store, bad, 1))); err == nil || uploadTarget("store="+bad) {
			t.Errorf("accepted invalid origin %q", bad)
		}
	}
}

func TestStoreOptions(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	file, hash := pkgFile(t, 5000)
	for _, cmd := range [][]string{{"send", "peer", file, madeUpShare()}, {"receive", "-out", t.TempDir()}, {"take-back", hash}} {
		for _, opt := range [][]string{{"-store", si.address()}, {"-store", ""}, {"-store", si.s.URL, "-store", si.s.URL}} {
			args := append([]string{cmd[0]}, opt...)
			p.ends(2, "", nil, append(args, cmd[1:]...)...)
		}
	}
	if si.logged("") != 0 || uploadsOf(p) != "" {
		t.Fatal("invalid option reached the host or wrote uploads")
	}
	// The old three-argument form still accepts this contact name.
	storePin(t, p, storePeer(t, si), "-store")
	// Where a colon is allowed, a local path can itself contain ://.
	if dir := filepath.Join(t.TempDir(), "batch:"); os.Mkdir(dir, 0700) == nil {
		if err := os.Rename(file, filepath.Join(dir, "file")); err != nil {
			t.Fatal(err)
		}
		file = dir + "//file"
	}
	p.must([]string{testPass}, "send", "-store", file, madeUpShare())
	if si.logged("PUT") != 1 || strings.Contains(uploadsOf(p), "store=") {
		t.Fatal("lost the legacy contact named -store")
	}
}

// Use the existing TLS store at a separate origin. Inspect requests
// before the stand-in handles them, including their exact paths.
func publicStore(t *testing.T) *standIn {
	s := newStandIn(t)
	s.secret = ""
	for _, method := range []string{"GET", "PUT", "DELETE", "UPGRADE"} {
		s.hook[method] = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasPrefix(r.RequestURI, "/") || strings.Contains(r.RequestURI, madeUpSecret) ||
				(r.Method == "PUT" && r.RequestURI != "/upload") ||
				(r.Method != "PUT" && !hex64.MatchString(r.RequestURI[1:])) || r.Header.Get("Upgrade") != "" {
				t.Errorf("unexpected public request: %s %s", r.Method, r.RequestURI)
			}
			header := r.Header.Get("Authorization")
			if r.Method == "GET" {
				if header != "" {
					t.Error("GET carried authorization")
				}
				return false
			}
			b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(header, "Nostr "))
			var ev nostr.Event
			if err != nil || json.Unmarshal(b, &ev) != nil || ev.Kind != 24242 || !ev.CheckID() {
				t.Error("invalid authorization")
				return true
			}
			if ok, _ := ev.CheckSignature(); !ok || !ev.Tags.ContainsAny("server", []string{"127.0.0.1"}) {
				t.Error("authorization has wrong signature or server")
			}
			return false
		}
	}
	return s
}

func storePeer(t *testing.T, relay *standIn, stores ...*standIn) *person {
	p := newPerson(t)
	p.roots = rootsOf(append(stores, relay)...)
	p.must([]string{testPass, testPass}, "init")
	p.must([]string{relay.address(), testPass}, "host")
	return p
}

func storePin(t *testing.T, owner, peer *person, name string) {
	f, _ := contactOf(t, peer, vectorAddr)
	owner.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", name, f)
}

func TestStoreRoundTrip(t *testing.T) {
	relay, s, other := newStandIn(t), publicStore(t), publicStore(t)
	alice, bob := storePeer(t, relay, s), storePeer(t, relay, s, other)
	storePin(t, alice, bob, "bob")
	file, hash := pkgFile(t, 5000)
	id, origin := madeUpShare(), s.s.URL
	pass := []string{testPass}
	mark := alice.len()
	alice.must(pass, "send", "-store", origin, "bob", file, id)
	said := since(alice, mark)
	if !strings.Contains(said, "take-back -store "+origin+" "+hash) || strings.Contains(said, "7 days") ||
		!strings.HasSuffix(uploadsOf(alice), " store="+origin+"\n") || s.logged("PUT") != 1 || s.logged("GET "+hash) != 1 || relay.logged("PUT") != 0 {
		t.Fatalf("wrong upload or recovery command: %s", said)
	}
	sk, pk := openWith(t, bob)
	relay.mu.Lock()
	raw := relay.wraps[0]
	relay.mu.Unlock()
	o, err := openWrap(raw, sk, pk, time.Now().Unix())
	if err != nil || o.n != (notice{sha256: hash, size: 5000, share: id, store: origin}) ||
		bytes.Contains(raw, []byte(origin)) || bytes.Contains(raw, []byte(hash)) {
		t.Fatal("the store and hash belong inside the sealed notice")
	}
	out := t.TempDir()
	bob.refused("not pinned", pass, "receive", "-store", origin, "-out", out)
	storePin(t, bob, alice, "alice")
	bob.refused("pinned as alice names "+origin, pass, "receive", "-out", out)
	bob.refused("did not choose", pass, "receive", "-store", other.s.URL, "-out", out)
	for _, name := range []string{seenWraps, seenShares} {
		if b, _ := os.ReadFile(filepath.Join(bob.dir, name)); len(b) != 0 {
			t.Errorf("%s changed before approval", name)
		}
	}
	if s.logged("GET") != 1 || other.logged("") != 0 || relay.logged("GET") != 0 {
		t.Fatal("a pin or a store choice alone caused a fetch")
	}
	bob.must(pass, "receive", "-store", origin, "-out", out)
	bob.must(pass, "receive", "-store", origin, "-out", out)
	if !bytes.Equal(sealedFile(t, file), sealedFile(t, filepath.Join(out, hash+".bean"))) || s.logged("GET "+hash) != 2 {
		t.Fatal("expected one receipt of exactly the sealed file")
	}
	mark = alice.len()
	alice.must(nil, "list")
	alice.refused("public store", nil, "take-back", hash)
	alice.refused("public store", nil, "take-back", "-store", other.s.URL, hash)
	if inventory := since(alice, mark); !strings.Contains(inventory, "public upload, line 1") ||
		strings.Contains(inventory, origin) || strings.Contains(inventory, hash) {
		t.Fatal("routine inventory or a wrong target disclosed a public upload")
	}
	if err := os.Remove(filepath.Join(alice.dir, hostFile)); err != nil {
		t.Fatal(err)
	}
	alice.must(pass, "take-back", "-store", origin, hash)
	if uploadsOf(alice) != "" || s.logged("DELETE "+hash) != 1 || relay.logged("DELETE") != 0 || other.logged("") != 0 {
		t.Fatal("take-back did not use exactly the chosen store")
	}
}

// One reader can see a mixed inbox. An origin choice covers only the
// matching notices, and never substitutes for the private path.
func TestStoreMixed(t *testing.T) {
	relay, a, b := newStandIn(t), publicStore(t), publicStore(t)
	var unavailable atomic.Bool
	b.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
		if unavailable.Load() {
			w.WriteHeader(503)
			return true
		}
		return false
	}
	alice, bob, carol := storePeer(t, relay, a), storePeer(t, relay, a, b), storePeer(t, relay, b)
	storePin(t, alice, bob, "bob")
	storePin(t, carol, bob, "bob")
	storePin(t, bob, alice, "alice")
	storePin(t, bob, carol, "carol")
	f, hash := pkgFile(t, 5000)
	id, out, pass := madeUpShare(), t.TempDir(), []string{testPass}
	alice.must(pass, "send", "bob", f, id)
	bob.must(pass, "receive", "-out", out)
	seen := func() string {
		data, err := os.ReadFile(filepath.Join(bob.dir, seenWraps))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// A prior v0 receipt cannot complete an unapproved v1 wrap.
	before := seen()
	alice.must(pass, "send", "-store", a.s.URL, "bob", f, id)
	bob.refused("did not choose", pass, "receive", "-out", out)
	if seen() != before {
		t.Fatal("store check came after share deduplication")
	}
	g, second := pkgFile(t, 5001)
	carol.must(pass, "send", "-store", b.s.URL, "bob", g, madeUpShare())
	h, legacy := pkgFile(t, 5002)
	alice.must(pass, "send", "bob", h, madeUpShare())
	b.mu.Lock()
	delete(b.blobs, second)
	b.mu.Unlock()
	mark := bob.len()
	bob.refused("pinned as alice names "+a.s.URL, pass, "receive", "-store", b.s.URL, "-out", out)
	if said := since(bob, mark); !strings.Contains(said, "404 for the file named by the key pinned as carol") || strings.Contains(said, "7 days") ||
		relay.logged("GET "+legacy) != 2 || b.logged("GET "+second) != 2 || a.logged("GET "+hash) != 1 {
		t.Fatalf("wrong route or claim: %s", said)
	}
	set := func(body []byte) {
		b.mu.Lock()
		b.blobs[second] = body
		b.mu.Unlock()
	}
	unavailable.Store(true)
	mark = bob.len()
	bob.refused(b.s.URL+" answered 503", pass, "receive", "-store", b.s.URL, "-out", out)
	if !strings.Contains(since(bob, mark), "Retry with the same -store choice") {
		t.Fatal("a plain receive cannot retry a named store")
	}
	unavailable.Store(false)
	set(sealedLike(5001))
	bob.refused(b.s.URL+" served other bytes", pass, "receive", "-store", b.s.URL, "-out", out)
	if _, err := os.Stat(filepath.Join(out, second+".bean")); !os.IsNotExist(err) {
		t.Fatal("kept the wrong bytes")
	}
	set(sealedFile(t, g))
	bob.refused("pinned as alice names", pass, "receive", "-store", b.s.URL, "-out", out)
	bob.must(pass, "receive", "-store", a.s.URL, "-out", out)
	if b.logged("GET "+second) != 5 || a.logged("GET "+hash) != 1 || !bytes.Equal(sealedFile(t, filepath.Join(out, second+".bean")), sealedFile(t, g)) {
		t.Fatal("retry or deduplication failed")
	}
}

func TestStoreSizes(t *testing.T) {
	for _, sameID := range []bool{false, true} {
		for _, flip := range []bool{false, true} {
			relay, s := newStandIn(t), publicStore(t)
			alice, bob := storePeer(t, relay), storePeer(t, relay, s)
			storePin(t, bob, alice, "alice")
			sk, pk := openWith(t, alice)
			_, to := openWith(t, bob)
			now := time.Now()
			body := sealedLike(5000)
			hash := hashOf(body)
			relay.blobs[hash], s.blobs[hash] = body, body
			ns := []notice{
				{sha256: hash, size: 5000, share: madeUpShare()},
				{sha256: hash, size: 4000, share: madeUpShare(), store: s.s.URL},
			}
			if sameID {
				ns[1].share = ns[0].share
			}
			if flip {
				// A long claim lets us verify the full digest. A short one
				// stops the read after the first excess byte.
				if !sameID {
					ns[1].size = 5001
				}
				ns[0], ns[1] = ns[1], ns[0]
			}
			for _, n := range ns {
				w, err := buildWrap(sk, pk, to, n, expiration(now), now)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := w.MarshalJSON()
				if err != nil {
					t.Fatal(err)
				}
				relay.wraps = append(relay.wraps, raw)
			}
			// Check both orders with the file present, then on a fresh reader state.
			for _, present := range []bool{true, false} {
				out := t.TempDir()
				if present {
					if err := os.WriteFile(filepath.Join(out, hash+".bean"), body, 0600); err != nil {
						t.Fatal(err)
					}
				}
				mark := bob.len()
				bob.refused("1 of 2 notices", []string{testPass}, "receive", "-store", s.s.URL, "-out", out)
				said := since(bob, mark)
				if strings.Contains(said, "moves it away") || strings.Contains(said, "removes line") ||
					((present || !flip) && !strings.Contains(said, "matches the hash and has 5000 bytes")) {
					t.Fatalf("wrong advice for inconsistent sizes: %s", said)
				}
				want := "Ask for a corrected notice"
				if !present && flip && sameID {
					want = "exceeded the 4000 bytes"
				}
				if !strings.Contains(said, want) || strings.Contains(said, "Retry with the same -store choice") {
					t.Fatalf("expected size guidance %q", want)
				}
				if !present && !strings.Contains(said, "total size is unknown") {
					t.Fatal("reported one size despite conflicting claims")
				}
				f := filepath.Join(bob.dir, seenWraps)
				seen, err := os.ReadFile(f)
				if err != nil || bytes.Count(seen, []byte("\n")) != 1 {
					t.Fatal("matching digest must not override a different size")
				}
				if err := os.Remove(f); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

}

// A public DELETE may affect every copy of a hash. A failed second
// send must never withdraw the first. Even a later 404 can be stale.
func TestStoreRecovery(t *testing.T) {
	for _, failure := range []string{"put", "read", "relay"} {
		t.Run(failure, func(t *testing.T) {
			relay, s := newStandIn(t), publicStore(t)
			p := sender(t, relay)
			p.roots = rootsOf(relay, s)
			file, hash := pkgFile(t, 5000)
			var fail atomic.Bool
			s.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool {
				if fail.Load() && failure == "put" {
					w.WriteHeader(500)
					return true
				}
				return false
			}
			s.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
				if fail.Load() && failure != "relay" {
					if failure == "put" {
						w.WriteHeader(404)
					} else {
						w.Write(sealedLike(5000))
					}
					return true
				}
				return false
			}
			pass := []string{testPass}
			args := []string{"send", "-store", s.s.URL, "peer", file, madeUpShare()}
			p.must(pass, args...)
			fail.Store(true)
			if failure == "relay" {
				relay.ok = []any{false, "refused"}
			}
			p.refused("take-back -store "+s.s.URL+" "+hash, pass, args...)
			if s.logged("DELETE") != 0 || strings.Count(uploadsOf(p), "store="+s.s.URL) != 2 || (failure != "relay" && relay.logged("UPGRADE") != 1) {
				t.Fatal("failed send lost a key, withdrew an earlier upload or published without read-back")
			}
		})
	}
}

func TestStoreDelete(t *testing.T) {
	relay, s := newStandIn(t), publicStore(t)
	p := sender(t, relay)
	p.roots = rootsOf(relay, s)
	var step atomic.Int32
	s.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool {
		if step.Load() == 0 {
			w.WriteHeader(403)
			return true
		}
		return step.Load() < 3 // 200 with a later GET of 200 or 403
	}
	s.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
		if step.Load() == 0 {
			w.WriteHeader(404)
			return true
		}
		if step.Load() == 2 {
			w.WriteHeader(403)
			return true
		}
		return false
	}
	key := onRecord(t, p, goodHash, "store="+s.s.URL, time.Now())
	s.hold(goodHash, key)
	line := uploadsOf(p)
	args := []string{"take-back", "-store", s.s.URL, goodHash}
	for i, st := range []string{"404", "200", "403"} {
		step.Store(int32(i))
		mark := p.len()
		p.refused("Deletion unconfirmed: a fetch from "+s.s.URL+" answered "+st, []string{testPass}, args...)
		if !strings.Contains(since(p, mark), "take-back -store "+s.s.URL+" "+goodHash) {
			t.Fatal("missing public retry command")
		}
		if uploadsOf(p) != line {
			t.Fatal("contradictory answers discarded the only key")
		}
	}
	step.Store(3)
	p.must([]string{testPass}, args...)
	if uploadsOf(p) != "" || s.logged("DELETE "+goodHash+" "+key) != 4 {
		t.Fatal("expected retry with the same upload key")
	}
}

func TestStoreSameOrigin(t *testing.T) {
	for _, public := range []bool{true, false} {
		s := newStandIn(t)
		p := sender(t, s)
		privateKey := onRecord(t, p, goodHash, s.s.URL, time.Now())
		publicKey := onRecord(t, p, goodHash, "store="+s.s.URL, time.Now())
		if err := appendLine(filepath.Join(p.dir, seenShares), "peer "+madeUpShare()+" "+goodHash+" 1788000000"); err != nil {
			t.Fatal(err)
		}
		mark := p.len()
		p.must(nil, "list")
		if said := since(p, mark); !strings.Contains(said, "Retention unknown") || strings.Count(said, "7 days") != 1 {
			t.Fatal("mixed up retention at two targets")
		}
		if strings.Contains(since(p, mark), goodHash) {
			t.Fatal("another upload or receipt disclosed the public digest")
		}
		key, want, args := privateKey, "public store", []string{"take-back", goodHash}
		if public {
			s.secret = "" // same origin, now serve only the public root
			key, want, args = publicKey, "private host", []string{"take-back", "-store", s.s.URL, goodHash}
		}
		s.hold(goodHash, key)
		mark = p.len()
		p.refused(want, []string{testPass}, args...)
		if strings.Contains(since(p, mark), "during an edit") || strings.Contains(since(p, mark), "move "+filepath.Join(p.dir, hostFile)) || s.logged("DELETE") != 1 || s.logged("DELETE "+goodHash+" "+key) != 1 ||
			strings.Count(uploadsOf(p), "\n") != 1 || strings.Contains(uploadsOf(p), "store=") == public {
			t.Fatal("the public root and private path shared a key or recovery step")
		}
	}
}

func TestStoreLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), uploadsFile)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxList - 2); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := appendLine(path, "x"); err != nil {
		t.Fatal("refused a line ending exactly at the limit")
	}
	if err := appendLine(path, ""); err != errTooLong {
		t.Fatal("allowed an unreadable uploads file")
	}
	relay := newStandIn(t)
	p := sender(t, relay)
	if err := os.Rename(path, filepath.Join(p.dir, uploadsFile)); err != nil {
		t.Fatal(err)
	}
	file, _ := pkgFile(t, 4096)
	p.refused("would exceed 16 MiB", []string{testPass}, "send", "-store", relay.s.URL, "peer", file, madeUpShare())
	if relay.logged("") != 0 {
		t.Fatal("request before upload key could fit")
	}
	// The upload cap must never silently suppress a receipt. Existing
	// receipt logs crossing the limit stop the next run before it dials.
	seen := filepath.Join(p.dir, seenShares)
	if err := os.Rename(filepath.Join(p.dir, uploadsFile), seen); err != nil {
		t.Fatal(err)
	}
	if err := appendLine(seen, "peer "+madeUpShare()+" "+goodHash+" 1788000000"); err != nil {
		t.Fatal("lost receipt at the upload limit")
	}
	p.refused("past 16 MiB", nil, "receive", "-out", t.TempDir())
}

func TestStoreFileLength(t *testing.T) {
	body := []byte("verified")
	f := packagePath(t, body)
	if hashFile(f, int64(len(body)-1)) != "" || hashFile(f, int64(len(body)+1)) != "" {
		t.Fatal("accepted a changed length")
	}
	// A sparse file of maxBlob+1 zero bytes. Even the correct digest
	// must never make it count as a local package.
	if err := os.Truncate(f, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(f, maxBlob+1); err != nil {
		t.Fatal(err)
	}
	r := newReading(t, t.TempDir())
	n := notice{sha256: "91990977345985aaf03af1358f4f989d7eaf985b58529efb72f613c588f6599a", size: 1}
	if r.localFile(f, opened{n: n}, pin{}, nil) {
		t.Fatal("checked an oversized file")
	}
}

// A created blob still needs byte-for-byte read-back. Other 2xx codes
// cannot tell a sender that this particular upload completed.
func TestStoreCreated(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		wrong  bool
	}{
		{"created", 201, false},
		{"different bytes", 201, true},
		{"pending", 202, false},
		{"no descriptor", 204, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relay, s := newStandIn(t), publicStore(t)
			p := sender(t, relay)
			p.roots = rootsOf(relay, s)
			file, hash := pkgFile(t, 5000)
			s.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool {
				w.WriteHeader(tc.status)
				return false // let the stand-in store the actual body
			}
			if tc.wrong {
				s.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool {
					w.Write(sealedLike(5000))
					return true
				}
			}
			wantExit, wantRelay := 1, 0
			if tc.status == 201 && !tc.wrong {
				wantExit, wantRelay = 0, 1
			}
			rc := p.run([]string{testPass}, "send", "-store", s.s.URL, "peer", file, madeUpShare())
			if rc != wantExit || relay.logged("UPGRADE") != wantRelay ||
				s.logged("GET "+hash) != 1 || s.logged("DELETE") != 0 || uploadsOf(p) == "" {
				t.Fatal("unexpected publish, read-back or recovery state")
			}
		})
	}
}

func TestStoreDeleteNoContent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		second, get int
	}{
		{"single delete", 0, 404},
		{"both acknowledged", 200, 404},
		{"still available", 204, 200},
		{"second created", 201, 404},
		{"second pending", 202, 404},
		{"second refused", 403, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relay, s := newStandIn(t), publicStore(t)
			p := sender(t, relay)
			p.roots = rootsOf(relay, s)
			first := onRecord(t, p, goodHash, "store="+s.s.URL, time.Now())
			var second string
			if tc.second != 0 {
				second = onRecord(t, p, goodHash, "store="+s.s.URL, time.Now())
			}
			before := uploadsOf(p)
			s.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool {
				if authKey(r) == first {
					w.WriteHeader(204)
				} else {
					w.WriteHeader(tc.second)
				}
				return true
			}
			s.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool { w.WriteHeader(tc.get); return true }
			args := []string{"take-back", "-store", s.s.URL, goodHash}
			mark := p.len()
			if (tc.second == 0 || tc.second == 200) && tc.get == 404 {
				p.must([]string{testPass}, args...)
				if uploadsOf(p) != "" {
					t.Fatal("keys kept after every delete and fresh 404")
				}
			} else {
				p.refused("Deletion unconfirmed", []string{testPass}, args...)
				if uploadsOf(p) != before {
					t.Fatal("lost an upload key")
				}
			}
			out := since(p, mark)
			if !strings.Contains(out, "the host answered 204\n") || strings.Contains(out, "answered 200 to each") ||
				s.logged("DELETE "+goodHash+" "+first) != 1 ||
				(second != "" && s.logged("DELETE "+goodHash+" "+second) != 1) ||
				s.logged("GET "+goodHash) != 1 {
				t.Fatal("missing or inaccurate delete evidence")
			}
		})
	}
}
