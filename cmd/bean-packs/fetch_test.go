package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFetchAddress: the address of each fetch is a host line, a slash and
// the digest. A digest twice is fetched once.
func TestFetchAddress(t *testing.T) {
	r := newReader(t)
	d := r.b.put(fixture(t))
	out, code := r.run("fetch", d, d)
	exitIs(t, code, 0, out)
	hasNot(t, out, "It was not fetched again.")
	if q := r.a.requests(); len(q) != 1 || q[0] != "GET /"+d {
		t.Errorf("the first host saw %v", q)
	}
	if q := r.b.requests(); len(q) != 1 || q[0] != "GET /packs/v1/"+d {
		t.Errorf("the second host saw %v", q)
	}
}

// TestFetchArgs: each word that is no digest is an error of use, before
// any dial. With no host line, fetch dials nothing.
func TestFetchArgs(t *testing.T) {
	r := newReader(t)
	d := sum(fixture(t))
	for _, bad := range []string{strings.ToUpper(d), d[:63], d + "0", "../" + d[3:], "-" + d[1:], "lab-a", ""} {
		out, code := r.run("fetch", d, bad)
		exitIs(t, code, 2, out)
		if bad != "" {
			hasNot(t, out, bad)
		}
	}
	if len(r.a.requests())+len(r.b.requests()) != 0 {
		t.Fatal("a host was dialed")
	}
	noFile(t, r.dir+"/packs")
	r.choices("publisher "+r.signer.pk+" lab-a", "relay "+r.relay.url())
	out, code := r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, "has no host line")
	noFile(t, r.dir+"/packs")
}

// TestFetchRequest: no Authorization, no redirect followed, no proxy of
// the environment.
func TestFetchRequest(t *testing.T) {
	third := newHost(t, "")
	d := third.put(fixture(t))
	proxied := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { proxied++; w.WriteHeader(502) }))
	t.Cleanup(proxy.Close)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("https_proxy", proxy.URL)
	r := newReader(t)
	r.a.hook = func(w http.ResponseWriter, q *http.Request) bool {
		http.Redirect(w, q, third.line()+"/"+d, http.StatusFound)
		return true
	}
	out, code := r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, "it answered 302, a redirect, which this tool does not follow")
	if len(third.requests()) != 0 {
		t.Fatal("the redirect was followed")
	}
	// Go never proxies a loopback address, so this holds little.
	// TestTransport holds the rule: the transport takes no proxy.
	if proxied != 0 {
		t.Fatal("the proxy of the environment was used")
	}
	for _, h := range append(r.a.heads, r.b.heads...) {
		if h.Get("Authorization") != "" {
			t.Fatal("a request has an Authorization header")
		}
	}
}

// TestFetchStall: a host that sends some bytes and then nothing is cut,
// and the next host is tried.
func TestFetchStall(t *testing.T) {
	r := newReader(t)
	good := fixture(t)
	r.a.hook = func(w http.ResponseWriter, q *http.Request) bool {
		w.Write(good[:100])
		w.(http.Flusher).Flush()
		<-q.Context().Done()
		return true
	}
	d := r.b.put(good)
	out, code := r.run("fetch", d)
	exitIs(t, code, 0, out)
	has(t, out, "the fetch was cut, or made no progress. The next host is tried.", "fetched from "+r.b.line())
}

// TestFetchHostWords: a host's words are quoted, after "it said:".
func TestFetchHostWords(t *testing.T) {
	r := newReader(t)
	r.a.hook = func(w http.ResponseWriter, q *http.Request) bool {
		w.WriteHeader(402)
		w.Write([]byte("pay \x1b[2J\"here\" \\ now‮\n" + strings.Repeat("x", 200)))
		return true
	}
	out, _ := r.run("fetch", sum(fixture(t)))
	has(t, out, `it answered 402, and it said: "pay ?[2J\"here\" \\ now??`+strings.Repeat("x", 120-22)+`" (cut at 120 characters). The next host is tried.`)
}

// TestFetchLinks: a link at packs, and at packs/<sha256>, is refused. A
// file there with another SHA-256 is not replaced.
func TestFetchLinks(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	elsewhere := t.TempDir()
	os.Symlink(elsewhere, r.dir+"/packs")
	out, code := r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, "is not a folder")
	noFile(t, elsewhere+"/"+d)
	os.Remove(r.dir + "/packs")
	os.Mkdir(r.dir+"/packs", 0o700)
	os.Symlink(elsewhere+"/target", r.pack(d))
	out, code = r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, "is not a file")
	noFile(t, elsewhere+"/target")
	os.Remove(r.pack(d))
	os.WriteFile(r.pack(d), []byte("other bytes"), 0o600)
	out, code = r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, "has another SHA-256. The tool replaces nothing")
	if b, _ := os.ReadFile(r.pack(d)); string(b) != "other bytes" {
		t.Fatal("the file was replaced")
	}
	if len(r.a.requests()) != 0 {
		t.Fatal("a host was asked")
	}
}

// TestFetchAppears: a file that appears at packs/<sha256> after the check
// is not replaced, with a hard link or without.
func TestFetchAppears(t *testing.T) {
	for _, linkWorks := range []bool{true, false} {
		r := newReader(t)
		d := r.a.put(fixture(t))
		hardLink = func(old, new string) error {
			os.WriteFile(new, []byte("appeared"), 0o600)
			if linkWorks {
				return os.Link(old, new)
			}
			return errors.New("no hard links here")
		}
		out, code := r.run("fetch", d)
		hardLink = os.Link
		exitIs(t, code, 1, out)
		if b, _ := os.ReadFile(r.pack(d)); string(b) != "appeared" {
			t.Fatalf("the file that appeared was replaced (hard link: %v)", linkWorks)
		}
		onlyPack(t, r.dir+"/packs", d)
	}
	// With no hard link, the tool writes the name itself.
	r := newReader(t)
	d := r.a.put(fixture(t))
	hardLink = func(string, string) error { return errors.New("no hard links here") }
	out, code := r.run("fetch", d)
	hardLink = os.Link
	exitIs(t, code, 0, out)
	if b, _ := os.ReadFile(r.pack(d)); sum(b) != d {
		t.Fatal("the pack is not there")
	}
	onlyPack(t, r.dir+"/packs", d)
}

// onlyPack holds that the folder holds the one name, and no file of a
// random name.
func onlyPack(t *testing.T, dir, d string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != d {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf("packs/ holds %v", names)
	}
}

// TestFetchModes: a fetch that fails leaves no file. A pack and packs/
// are for their owner only. A pack that is there is not fetched again.
func TestFetchModes(t *testing.T) {
	r := newReader(t)
	d := sum(fixture(t))
	out, code := r.run("fetch", d)
	exitIs(t, code, 1, out)
	has(t, out, d+": no host served bytes with that SHA-256. This pack was not fetched")
	// The last host's failure names no next host.
	w := newWorld(t)
	w.choices("publisher "+r.signer.pk+" a", "host "+r.b.line())
	out, _ = w.run("fetch", d)
	hasNot(t, out, "The next host is tried.")
	if ents, _ := os.ReadDir(r.dir + "/packs"); len(ents) != 0 {
		t.Fatal("a failed fetch left a file")
	}
	r.a.put(fixture(t))
	out, code = r.run("fetch", d)
	exitIs(t, code, 0, out)
	for path, want := range map[string]os.FileMode{r.dir + "/packs": 0o700, r.pack(d): 0o600} {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != want {
			t.Errorf("%s has mode %v, want %v", path, fi.Mode().Perm(), want)
		}
	}
	before := len(r.a.requests())
	out, code = r.run("fetch", d)
	exitIs(t, code, 0, out)
	has(t, out, "It was not fetched again.", "for bean: bean compare -pack")
	if len(r.a.requests()) != before {
		t.Fatal("a pack that is there was fetched again")
	}
}

// TestFetchBeanLine: the line for bean names the file as one word for a
// shell, also with a space and a quotation mark in the folder's name. It
// has no flag.
func TestFetchBeanLine(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	odd := filepath.Join(t.TempDir(), "it's my folder")
	os.Mkdir(odd, 0o700)
	b, _ := os.ReadFile(r.dir + "/choices")
	os.WriteFile(odd+"/choices", b, 0o600)
	r.dir = odd
	out, code := r.run("fetch", d)
	exitIs(t, code, 0, out)
	want := "  for bean: bean compare -pack '" + strings.ReplaceAll(r.pack(d), "'", `'\''`) + "'\n"
	has(t, out, want)
	if words := shellWords(strings.TrimPrefix(strings.TrimSuffix(want, "\n"), "  for bean: ")); len(words) != 4 || words[3] != r.pack(d) {
		t.Fatalf("a shell reads %q", words)
	}
	hasNot(t, out, "-accept-pack", "-cohort", "-type")
	has(t, out, "A SHA-256 that holds shows that a file is the one that its digest names. It does not show who stated that digest")
}

// TestFetchRelativeDir: with a -dir that is relative, the line for bean
// names the file from the top, so it works from any folder.
func TestFetchRelativeDir(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	t.Chdir(filepath.Dir(r.dir))
	abs := r.dir
	r.dir = filepath.Base(r.dir)
	out, code := r.run("fetch", d)
	exitIs(t, code, 0, out)
	has(t, out, "for bean: bean compare -pack '"+filepath.Join(abs, "packs", d)+"'")
}

// shellWords splits a line as a POSIX shell does, for single quotes and
// plain words.
func shellWords(s string) []string {
	var out []string
	var cur bytes.Buffer
	in, any := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			in, any = !in, true
		case c == '\\' && !in && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			any = true
		case c == ' ' && !in:
			if any {
				out = append(out, cur.String())
			}
			cur.Reset()
			any = false
		default:
			cur.WriteByte(c)
			any = true
		}
	}
	if any {
		out = append(out, cur.String())
	}
	return out
}
