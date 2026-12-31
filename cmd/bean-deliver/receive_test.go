package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// blobHost serves body for any path, and counts its requests.
func blobHost(t *testing.T, tls bool, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	n := &atomic.Int32{}
	f := func(w http.ResponseWriter, r *http.Request) { n.Add(1); h(w, r) }
	var s *httptest.Server
	if tls {
		s = httptest.NewTLSServer(http.HandlerFunc(f))
	} else {
		s = httptest.NewServer(http.HandlerFunc(f))
	}
	t.Cleanup(s.Close)
	return s, n
}

func serve(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write(b) }
}

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func at(s *httptest.Server) address {
	return address{base: s.URL, host: "127.0.0.1", secret: madeUpSecret}
}

// linkTo is the one transport to a stand-in, with the given roots.
func linkTo(s *httptest.Server, roots *x509.CertPool) *link {
	return &link{c: newClient(roots, standard), a: at(s), t: standard}
}

// newReading is one run of receive with no relay, for take alone.
func newReading(t *testing.T, out string) *reading {
	return &reading{e: &env{dir: t.TempDir(), now: time.Now, p: &printer{w: io.Discard}}, out: out, shares: map[string]shareLine{}, count: map[refusal]int{}, verified: map[string]int64{}}
}

// TestTake holds the checks of a fetched package (R26): bytes of
// another hash, fewer bytes or more bytes than the notice says are
// refused, and no file is written.
func TestTake(t *testing.T) {
	body := make([]byte, 5000)
	rand.Read(body)
	other := bytes.Clone(body)
	other[0] ^= 1
	for name, c := range map[string]struct {
		serve []byte
		size  int64
	}{
		"other bytes under the hash": {other, 5000},
		"fewer bytes than the size":  {body, 5001},
		"more bytes than the size":   {append(bytes.Clone(body), 0), 5000},
	} {
		s, _ := blobHost(t, true, serve(c.serve))
		roots := x509.NewCertPool()
		roots.AddCert(s.Certificate())
		out := t.TempDir()
		r := newReading(t, out)
		hash := hashOf(body)
		if name == "fewer bytes than the size" {
			hash = hashOf(c.serve)
		}
		o := opened{id: goodHash, exp: 1, n: notice{sha256: hash, size: c.size, share: "sha256:" + goodHash}}
		r.take(context.Background(), linkTo(s, roots), o, pin{name: "peer"})
		want := rOtherBytes
		if name == "fewer bytes than the size" {
			want = rSize
		} else if name == "more bytes than the size" {
			want = rOversize
		}
		if r.got != 0 || r.count[want] != 1 {
			t.Errorf("%s: got %d, counts %v", name, r.got, r.count)
		}
		if ls, _ := os.ReadDir(out); len(ls) != 0 {
			t.Errorf("%s: a file was written", name)
		}
		if _, err := os.Stat(filepath.Join(r.e.dir, seenWraps)); !os.IsNotExist(err) {
			t.Errorf("%s: seen-wraps was written", name)
		}
	}
}

// TestFetch holds the rules of the one transport for a blob (N1, N3,
// R24, R25).
func TestFetch(t *testing.T) {
	big, _ := blobHost(t, true, serve(make([]byte, 1<<20)))
	second, hits := blobHost(t, true, serve([]byte("x")))
	first, _ := blobHost(t, true, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL+"/"+madeUpSecret+"/"+goodHash, http.StatusTemporaryRedirect)
	})
	plain, plainHits := blobHost(t, false, serve([]byte("x")))
	roots := x509.NewCertPool()
	for _, s := range []*httptest.Server{big, first, second} {
		roots.AddCert(s.Certificate())
	}
	ctx := context.Background()

	// The read stops at the size and one byte.
	b, _, err := linkTo(big, roots).fetch(ctx, goodHash, 5000)
	if err != nil || len(b) != 5001 {
		t.Errorf("a long answer: read %d bytes, %v", len(b), err)
	}
	// A redirect is not followed.
	if _, st, err := linkTo(first, roots).fetch(ctx, goodHash, 1); err == nil || st != http.StatusTemporaryRedirect {
		t.Errorf("a redirect: status %d, %v", st, err)
	}
	if hits.Load() != 0 {
		t.Errorf("the redirect was followed: %d requests", hits.Load())
	}
	// http:// is refused before any request.
	if !strings.HasPrefix(plain.URL, "http://") {
		t.Fatal(plain.URL)
	}
	if _, _, err := linkTo(plain, roots).fetch(ctx, goodHash, 1); err == nil {
		t.Error("http://: taken")
	}
	if plainHits.Load() != 0 {
		t.Errorf("http://: %d requests", plainHits.Load())
	}
}

// TestWriteLinked holds that a file that is there is not written over.
func TestWriteLinked(t *testing.T) {
	out := t.TempDir()
	f := filepath.Join(out, goodHash+".bean")
	os.WriteFile(f, []byte("the bytes that were there"), 0o600)
	if err := writeLinked(f, []byte("other bytes")); err == nil {
		t.Error("a file that is there: no error")
	}
	if b, _ := os.ReadFile(f); string(b) != "the bytes that were there" {
		t.Errorf("the file was written over: %q", b)
	}
	if ls, _ := os.ReadDir(out); len(ls) != 1 {
		t.Errorf("the temporary file stays: %d files", len(ls))
	}
}

// TestTornSeenWraps holds that a last line with no end stops receive
// before the prompt and the relay, with words that say what to do. A
// file that is not there is an empty list.
func TestTornSeenWraps(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	out := t.TempDir()
	// No seen-wraps, and no host: the host's words, before any prompt.
	p.refused("there is no host on record in "+p.dir+". The person runs bean-deliver host at their own terminal. Nothing was fetched. With no private host, use -inbox and -store: bean-deliver help has them", nil, "receive", "-out", out)
	if len(p.asked) != 2 {
		t.Fatal("the client asked for the passphrase with no host on record")
	}
	torn := filepath.Join(p.dir, seenWraps)
	os.WriteFile(torn, []byte(goodHash+" 1700000000 1700000000\n"+goodHash[:20]), 0o600)
	asked := len(p.asked)
	p.refused(torn+" does not read as whole lines: its last line has no end. The person removes that last line. Nothing was fetched", nil, "receive", "-out", out)
	if len(p.asked) != asked {
		t.Fatal("the client asked for the passphrase")
	}
}

// TestOutName holds R1: the name of the out folder goes into the command
// that the person pastes, so only a safe name is taken, before any
// prompt.
func TestOutName(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	for _, name := range []string{"o;x", "-x", "a b", "in$(touch X)", `in"; echo hi; "`, "a/../-x", "-x/.."} {
		asked := len(p.asked)
		p.ends(2, "name the out folder with letters, digits and . _ / + @ - only, and not with - first, so that the printed command is safe to copy. Or go into the folder, and name it as a dot. Nothing was fetched",
			nil, "receive", "-out", name)
		if len(p.asked) != asked {
			t.Fatalf("%q: the client asked for the passphrase", name)
		}
	}
}
