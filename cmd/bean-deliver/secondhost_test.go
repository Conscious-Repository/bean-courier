package main

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// The tests of a second host (DECISIONS 24). Each host is on loopback,
// each key is made up, and each package is random bytes.

// played is this repository's host on loopback, behind an end of TLS of
// its own, with a made-up secret and a scratch state folder.
type played struct {
	base, secret string
	stop         func()
}

func buildHost(t *testing.T) string {
	bin := filepath.Join(t.TempDir(), "bean-courier")
	if out, err := exec.Command("go", "build", "-C", "../..", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("the host was not built: %v\n%s", err, out)
	}
	return bin
}

func playHost(t *testing.T, bin string, cfg *tls.Config) played {
	return playMode(t, bin, cfg, "")
}

// A named recipient starts a separate open host with exactly one mailbox.
func playMode(t *testing.T, bin string, cfg *tls.Config, reader string) played {
	tmp := t.TempDir()
	front, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	hostAddr := freePort(t)
	go endOfTLS(front, hostAddr)
	secret := madeUpSecretOf(t)
	sf := filepath.Join(tmp, "secret")
	base := "https://" + front.Addr().String()
	args := []string{"-listen", hostAddr, "-public", "wss://" + front.Addr().String(), "-state", filepath.Join(tmp, "state")}
	line, ready, status := secret, "/", 403
	if reader != "" {
		file := filepath.Join(tmp, "readers")
		if err := os.WriteFile(file, []byte(reader+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		line, ready, status = base+" "+secret, "/missing", 404
		args = append(args, "-open", "-write-file", sf, "-readers-file", file)
	} else {
		args = append(args, "-secret-file", sf)
	}
	if err := os.WriteFile(sf, []byte(line+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	log := &safeBuf{}
	h := exec.Command(bin, args...)
	h.Stdout, h.Stderr = log, log
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			h.Process.Signal(syscall.SIGTERM)
			h.Wait()
			front.Close()
		}
	}
	t.Cleanup(stop)
	waitForStatus(t, "http://"+hostAddr+ready, log, status)
	return played{base, secret, stop}
}

// serves asks a host for a hash, as a reader does, and gives the status
// and the SHA-256 of what came.
func (h played) serves(t *testing.T, roots *x509.CertPool, hash string) (int, string) {
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	resp, err := c.Get(h.base + "/" + h.secret + "/" + hash)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, hashOf(b)
}

// secondFolder makes a second folder of a person by the lines of the
// README's part on a second host, which this test holds as its own text.
// The person then runs host in it.
func secondFolder(t *testing.T, p *person, key string) *person {
	q := newPerson(t)
	q.roots, q.secrets = p.roots, p.secrets
	lines := "mkdir -m 700 " + q.dir + "\n" +
		"cp -p " + p.dir + "/" + key + " " + p.dir + "/delivery.pub " + q.dir + "/\n" +
		"cp -Rp " + p.dir + "/contacts " + q.dir + "/\n"
	if out, err := exec.Command("sh", "-e", "-c", lines).CombinedOutput(); err != nil {
		t.Fatalf("the lines of the README: %v\n%s", err, out)
	}
	var names []string
	ds, _ := os.ReadDir(q.dir)
	for _, d := range ds {
		names = append(names, d.Name())
	}
	if got := strings.Join(names, " "); got != "contacts delivery.pub "+key && got != "contacts "+key+" delivery.pub" {
		t.Fatalf("the second folder holds %q", got)
	}
	return q
}

func madeUpShare() string {
	b := make([]byte, 32)
	rand.Read(b)
	return "sha256:" + hex.EncodeToString(b)
}

// after is what a person's client printed since a mark.
func after(p *person, mark int) string { return p.out.String()[mark:] }

// TestTwoHosts is the path with two hosts, once for each kind of key
// (test 1 of the gate). Each person keeps one folder for each host. The
// first host is stopped, and the reader gets the package through the
// second.
func TestTwoHosts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the host")
	}
	bin := buildHost(t)
	for _, key := range []string{keyFile, plainFile} {
		t.Run(key, func(t *testing.T) {
			roots, cfg := testCert(t)
			a, b := playHost(t, bin, cfg), playHost(t, bin, cfg)
			alice, bob := newPerson(t), newPerson(t)
			for _, p := range []*person{alice, bob} {
				p.roots, p.secrets = roots, []string{a.secret, b.secret}
			}
			pass := []string{testPass}
			if key == plainFile {
				pass = nil
				alice.must([]string{"plain"}, "init", "-plain")
				bob.must([]string{"plain"}, "init", "-plain")
			} else {
				alice.must([]string{testPass, testPass}, "init")
				bob.must([]string{testPass, testPass}, "init")
			}
			with := func(s ...string) []string { return append(s, pass...) }
			tmp := t.TempDir()
			af, bf := filepath.Join(tmp, "alice.contact"), filepath.Join(tmp, "bob.contact")
			alice.must(nil, "me", "-address", madeAddr(t), "-out", af)
			bob.must(nil, "me", "-address", madeAddr(t), "-out", bf)
			alice.must(with("india juliet kilo lima mike november oscar papa"), "contact", "add", "bob", bf)
			bob.must(with("able baker charlie delta echo foxtrot golf hotel"), "contact", "add", "alice", af)
			alice.must(with(a.base+"/"+a.secret), "host")
			bob.must(with(a.base+"/"+a.secret), "host")
			alice2, bob2 := secondFolder(t, alice, key), secondFolder(t, bob, key)
			alice2.must(with(b.base+"/"+b.secret), "host")
			bob2.must(with(b.base+"/"+b.secret), "host")

			// One package, sent once in each folder of the sender.
			pkg := sealedLike(5000)
			file, hash, share := filepath.Join(tmp, "package"), hashOf(pkg), madeUpShare()
			os.WriteFile(file, pkg, 0o600)
			alice.must(pass, "send", "bob", file, share)
			alice2.must(pass, "send", "bob", file, share)
			for _, x := range []struct {
				p *person
				h played
			}{{alice, a}, {alice2, b}} {
				if st, got := x.h.serves(t, roots, hash); st != 200 || got != hash {
					t.Fatalf("%s answers %d, with the hash %s", x.h.base, st, got)
				}
				// Each line has six fields, and names the host of its folder.
				ups := uploadsRead(t, x.p)
				if len(ups) != 1 || len(fields(ups[0].line)) != 6 || ups[0].host != x.h.base {
					t.Fatalf("uploads of the folder for %s: %q", x.h.base, uploadsOf(x.p))
				}
			}

			// The first host is stopped, with its end of TLS.
			a.stop()
			in := filepath.Join(tmp, "in")
			os.MkdirAll(in, 0o700)
			bob.refused("receive: nothing answered at the host's name. Nothing was fetched\n", pass, "receive", "-out", in)
			if ds, _ := os.ReadDir(in); len(ds) != 0 {
				t.Fatalf("the folder of the stopped host wrote %d files", len(ds))
			}
			mark := bob2.out.Len()
			bob2.must(pass, "receive", "-out", in)
			got, err := os.ReadFile(filepath.Join(in, hash+".bean"))
			if err != nil || hashOf(got) != hash || !strings.Contains(after(bob2, mark), "Packages received: 1.") {
				t.Fatalf("receive through the second host: %v\n%s", err, after(bob2, mark))
			}
			// A second receive there fetches nothing, and refuses nothing.
			mark = bob2.out.Len()
			bob2.must(pass, "receive", "-out", in)
			if !strings.Contains(after(bob2, mark), "Packages received: 0. Seen before, and skipped: 1. In the folder already: 0.") {
				t.Fatalf("a second receive:\n%s", after(bob2, mark))
			}

			// A take-back runs in each folder. The stopped host keeps its line.
			was := uploadsOf(alice)
			alice.refused("take-back: NOT taken back: the host answers nothing for "+hash+"\n", pass, "take-back", hash)
			if uploadsOf(alice) != was {
				t.Fatalf("uploads of the stopped host changed: %q", uploadsOf(alice))
			}
			alice2.must(pass, "take-back", hash)
			if !strings.Contains(alice2.out.String(), "taken back: the host answers 404 for "+hash+"\n") || uploadsOf(alice2) != "" {
				t.Fatalf("take-back at the second host: uploads %q\n%s", uploadsOf(alice2), alice2.out.String())
			}
			if st, _ := b.serves(t, roots, hash); st != 404 {
				t.Fatalf("the second host answers %d after the take-back", st)
			}
		})
	}
}

// onRecord writes one line of uploads by hand, with a new key, and gives
// the public half of that key, as a delete carries it. With no host the
// line has five fields, as a build before v0.1.2 wrote it.
func onRecord(t *testing.T, p *person, hash, host string, at time.Time) string {
	t.Helper()
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	line := hash + " sha256:" + goodHash + " peer " + sk + " " + strconv.FormatInt(at.Unix(), 10)
	if host != "" {
		line += " " + host
	}
	if err := appendLine(filepath.Join(p.dir, uploadsFile), line); err != nil {
		t.Fatal(err)
	}
	return pk
}

const otherHost = "https://other.example"

// TestUploadsHost holds the record and the take-back (test 2 of the
// gate). The host that the folder dials is a stand-in that logs each
// request. A line gets a delete only when it names the host on record.
func TestUploadsHost(t *testing.T) {
	hash := strings.Repeat("c4", 32)
	t0 := time.Date(2026, 12, 5, 15, 30, 0, 0, time.UTC).Local()
	// folder is a sender at a stand-in, with a clock.
	folder := func(t *testing.T) (*standIn, *person, string) {
		si := newStandIn(t)
		p := sender(t, si)
		p.clock = func() time.Time { return t0.Add(time.Hour) }
		return si, p, filepath.Join(p.dir, uploadsFile)
	}
	// quiet runs a take-back that must ask nothing, send nothing, change
	// nothing and exit 1, and gives what it said.
	quiet := func(t *testing.T, si *standIn, p *person, hash string) string {
		t.Helper()
		was, asked, mark := uploadsOf(p), len(p.asked), p.out.Len()
		if code := p.run(nil, "take-back", hash); code != 1 {
			t.Fatalf("exit %d:\n%s", code, after(p, mark))
		}
		if len(p.asked) != asked || si.logged("") != 0 || uploadsOf(p) != was {
			t.Fatalf("take-back asked, reached the host %v, or changed uploads %q:\n%s", si.log, uploadsOf(p), after(p, mark))
		}
		return after(p, mark)
	}
	noHint := func(t *testing.T, said, hash string) {
		t.Helper()
		for _, no := range []string{"This tries again, later:", " take-back " + hash, "moves the file host away", "\ntaken back"} {
			if strings.Contains(said, no) || strings.HasPrefix(said, "taken back") {
				t.Fatalf("the outcome says %q:\n%s", no, said)
			}
		}
	}

	t.Run("a line of this build", func(t *testing.T) {
		si, p, _ := folder(t)
		f, hash := pkgFile(t, 5000)
		mark := p.out.Len()
		p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
		ups := uploadsRead(t, p)
		if len(ups) != 1 || len(fields(ups[0].line)) != 6 || ups[0].host != si.s.URL {
			t.Fatalf("uploads after a send: %q", uploadsOf(p))
		}
		if !strings.Contains(after(p, mark), ". This takes back each upload of that hash that names this host, an earlier send's too:\n  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
			t.Fatalf("send:\n%s", after(p, mark))
		}
		mark = p.out.Len()
		p.must([]string{testPass}, "take-back", hash)
		if !strings.HasPrefix(after(p, mark), "taken back: the host answers 404 for "+hash+"\n  the delete with the key of line 1 of uploads, at ") || uploadsOf(p) != "" {
			t.Fatalf("uploads %q:\n%s", uploadsOf(p), after(p, mark))
		}
	})

	t.Run("a line that names another host", func(t *testing.T) {
		si, p, path := folder(t)
		onRecord(t, p, hash, otherHost, t0)
		said := quiet(t, si, p, hash)
		want := "take-back: NOT taken back: line 1 of " + path + " names another host\n" +
			"  line 1 of " + path + " names " + otherHost + ". No delete was sent for it, and its key stays.\n" +
			"  If a folder that the person keeps for that host has this upload on record, they run take-back there.\n" +
			"  Else they move " + filepath.Join(p.dir, hostFile) + " away under another name, and put that host's file back in its place.\n" +
			"  With no such file, or after a new secret there, they store its current address with bean-deliver host.\n" +
			"  Then they run take-back again. They move that file away under a name that is not yet used, and put this folder's host file back.\n" +
			"  They run no other command of the client meanwhile.\n" +
			"  If that server only has a new name, the person changes the end of line 1 by hand. So too if its port is written in one place and not in the other.\n" +
			"  To give the line up, the person removes line 1 by hand. Its key is then lost, and nothing takes that upload back.\n" +
			"  The person runs no command of the client during an edit of uploads. After each edit they run take-back again: the numbers of the lines change.\n"
		if said != want {
			t.Fatalf("the outcome:\n%s\nwant:\n%s", said, want)
		}
	})

	t.Run("two lines, one at each host", func(t *testing.T) {
		si, p, path := folder(t)
		there := onRecord(t, p, hash, otherHost, t0)
		here := onRecord(t, p, hash, si.s.URL, t0)
		si.hold(hash, here)
		kept := strings.SplitAfter(uploadsOf(p), "\n")[0]
		mark := p.out.Len()
		p.refused("take-back: NOT taken back: 1 of 2 uploads of "+hash+" names another host\n"+
			"  "+si.s.URL+"/… answers 404 for "+hash+". Line 2 of "+path+", as it was, got its request, and is gone.\n"+
			"  the delete with the key of line 2 of uploads, at "+stamp(t0)+", to peer, a share or reply whose id starts "+goodHash[:12]+": the host answered 200\n"+
			"  Each number of a line below is of "+path+" as it is now.\n"+
			"  line 1 of "+path+" names "+otherHost+". No delete was sent for it, and its key stays.\n", []string{testPass}, "take-back", hash)
		noHint(t, after(p, mark), hash)
		if uploadsOf(p) != kept || si.logged("DELETE "+hash+" "+here) != 1 || si.logged("DELETE "+hash+" "+there) != 0 {
			t.Fatalf("uploads %q, requests %v", uploadsOf(p), si.log)
		}
	})

	t.Run("a line of five fields", func(t *testing.T) {
		si, p, path := folder(t)
		pk := onRecord(t, p, hash, "", t0)
		si.hold(hash, pk)
		said := quiet(t, si, p, hash)
		want := "take-back: NOT taken back: line 1 of " + path + " names no host\n" +
			"  This build sends a delete only to the host that a line names, and it guesses none. No delete was sent for line 1, which names no host, and its key stays.\n" +
			"  Line 1 is of " + stamp(t0) + ". Its 7 days by the host's stated rule end about " + stamp(t0.Add(keep)) + ".\n" +
			"  The person who knows where line 1 was sent adds that host to the end of the line, after one space.\n" +
			"  A host is written as the first line of its host file is: https:// and a name. It has no path, and no /… at its end.\n" +
			"  The host on record now may not be that host: the host of a folder can change. Then they run take-back again.\n" +
			"  Or the build before this one, v0.1.1, takes it back, with that host on record.\n" +
			"  Or the person removes line 1 by hand. Its key is then lost. Before its 7 days are over, nothing then takes that upload back.\n" +
			"  The person runs no command of the client during an edit of uploads. After each edit they run take-back again: the numbers of the lines change.\n" +
			"  An assistant does not make that edit, does not say which host to write, and does not run another build.\n"
		if said != want {
			t.Fatalf("the outcome:\n%s\nwant:\n%s", said, want)
		}
		// It holds no text of any host: the client knows none for the line.
		if strings.Contains(said, strings.TrimPrefix(si.s.URL, "https://")) {
			t.Fatalf("the outcome names the host on record:\n%s", said)
		}
		// Past its 7 days the line stays, and the words say that it ended.
		p.clock = func() time.Time { return t0.Add(keep + time.Hour) }
		if said := quiet(t, si, p, hash); !strings.Contains(said, "Its 7 days by the host's stated rule ended about "+stamp(t0.Add(keep))+".\n") {
			t.Fatalf("past its 7 days:\n%s", said)
		}
		// With a line that does not read, for the same hash: named, as today.
		os.WriteFile(path, []byte(uploadsOf(p)+hash+" a line of another form\n"), 0o600)
		if said := quiet(t, si, p, hash); !strings.HasSuffix(said, "  Line 2 of "+path+" does not read. It may hold the key of an upload, which no command can use. The person looks at it. A line has five fields, or six: the sixth is its host, as https:// and a name, with no path. A public store has store= before the origin.\n") {
			t.Fatalf("a line that does not read:\n%s", said)
		}
		// The person adds the host on record to the line, by hand: the
		// take-back then ends as for a line of this build.
		os.WriteFile(path, []byte(strings.TrimSuffix(strings.SplitAfter(uploadsOf(p), "\n")[0], "\n")+" "+si.s.URL+"\n"), 0o600)
		mark := p.out.Len()
		p.must([]string{testPass}, "take-back", hash)
		if !strings.HasPrefix(after(p, mark), "taken back: the host answers 404 for "+hash+"\n") || uploadsOf(p) != "" || si.logged("DELETE "+hash+" "+pk) != 1 {
			t.Fatalf("uploads %q, requests %v:\n%s", uploadsOf(p), si.log, after(p, mark))
		}
	})

	t.Run("a sixth field of another form", func(t *testing.T) {
		for _, sixth := range []string{" " + otherHost, otherHost + "/", otherHost + "/path", "https://Other.example", "http://other.example", "other.example"} {
			si, p, path := folder(t)
			onRecord(t, p, hash, sixth, t0)
			said := quiet(t, si, p, hash)
			if !strings.HasPrefix(said, "take-back: no upload of "+hash+" is on record in "+path+".") || !strings.Contains(said, "\n  Line 1 of "+path+" does not read.") {
				t.Fatalf("a sixth field %q:\n%s", sixth, said)
			}
		}
	})

	t.Run("a new secret at the same name", func(t *testing.T) {
		si, p, _ := folder(t)
		f, hash := pkgFile(t, 5000)
		p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
		si.secret = "zyxwvutsrqponmlkjihgfedcba"
		p.secrets = []string{si.secret}
		p.refused("The address on record may not be current. The person asks the operator for the current one, moves the file host away under another name, and runs bean-deliver host at their own terminal\n", []string{testPass}, "take-back", hash)
		os.Rename(filepath.Join(p.dir, hostFile), filepath.Join(p.dir, "host-before"))
		p.must([]string{si.address(), testPass}, "host")
		p.must([]string{testPass}, "take-back", hash)
		if uploadsOf(p) != "" {
			t.Fatalf("uploads after a new secret: %q", uploadsOf(p))
		}
	})

	// One hash with a line of five fields and a line of six, both at the
	// host on record.
	both := func(t *testing.T) (*standIn, *person, string, string, string) {
		si, p, path := folder(t)
		five := onRecord(t, p, hash, "", t0)
		six := onRecord(t, p, hash, si.s.URL, t0)
		si.hold(hash, five, six)
		return si, p, path, five, six
	}
	t.Run("five fields and six: the host answers 200", func(t *testing.T) {
		si, p, path, five, six := both(t)
		was, mark := uploadsOf(p), p.out.Len()
		p.refused("take-back: NOT taken back: the host answers 200 for "+hash+"\n"+
			"  the delete with the key of line 2 of uploads, at "+stamp(t0)+", to peer, a share or reply whose id starts "+goodHash[:12]+": the host answered 200\n"+
			"  The keys of its uploads stay in "+path+".\n"+
			"  This build sends a delete only to the host that a line names, and it guesses none. No delete was sent for line 1, which names no host, and its key stays.\n", []string{testPass}, "take-back", hash)
		noHint(t, after(p, mark), hash)
		if uploadsOf(p) != was || si.logged("DELETE "+hash+" "+six) != 1 || si.logged("DELETE "+hash+" "+five) != 0 {
			t.Fatalf("uploads %q, requests %v", uploadsOf(p), si.log)
		}
	})
	t.Run("five fields and six: the host answers 403", func(t *testing.T) {
		si, p, path, _, _ := both(t)
		gate := func(w http.ResponseWriter, r *http.Request) bool { playAnswer(t, w, "gate-403"); return true }
		si.hook["GET"], si.hook["DELETE"] = gate, gate
		was, mark := uploadsOf(p), p.out.Len()
		p.refused("take-back: NOT taken back: the host answered 403 (it said: not this address, ask the operator for the current one). The address on record may not be current\n"+
			"  the delete with the key of line 2 of uploads", []string{testPass}, "take-back", hash)
		noHint(t, after(p, mark), hash)
		if !strings.Contains(after(p, mark), "\n  The keys of its uploads stay in "+path+".\n  This build sends a delete only") || uploadsOf(p) != was {
			t.Fatalf("uploads %q:\n%s", uploadsOf(p), after(p, mark))
		}
	})
	t.Run("five fields and six: the host does not answer", func(t *testing.T) {
		si, p, path, _, _ := both(t)
		si.s.Close()
		was, mark := uploadsOf(p), p.out.Len()
		p.refused("take-back: NOT taken back: the host answers nothing for "+hash+"\n", []string{testPass}, "take-back", hash)
		noHint(t, after(p, mark), hash)
		if !strings.Contains(after(p, mark), "\n  The keys of its uploads stay in "+path+".\n  This build sends a delete only") || uploadsOf(p) != was {
			t.Fatalf("uploads %q:\n%s", uploadsOf(p), after(p, mark))
		}
	})
	t.Run("five fields and six: the host answers 404", func(t *testing.T) {
		si, p, path, five, six := both(t)
		si.hold(hash, six)
		kept, mark := strings.SplitAfter(uploadsOf(p), "\n")[0], p.out.Len()
		p.refused("take-back: NOT taken back: 1 of 2 uploads of "+hash+" names no host\n"+
			"  "+si.s.URL+"/… answers 404 for "+hash+". Line 2 of "+path+", as it was, got its request, and is gone.\n", []string{testPass}, "take-back", hash)
		noHint(t, after(p, mark), hash)
		if uploadsOf(p) != kept || si.logged("DELETE "+hash+" "+five) != 0 {
			t.Fatalf("uploads %q, requests %v", uploadsOf(p), si.log)
		}
	})

	t.Run("lines of each kind, two of each", func(t *testing.T) {
		si, p, path := folder(t)
		var here []string
		for i, h := range []string{otherHost, "https://third.example:8443", "", "", si.s.URL, si.s.URL} {
			at := t0
			if i == 2 {
				// The first line with no host is 30 hours later.
				at = t0.Add(30 * time.Hour)
			}
			pk := onRecord(t, p, hash, h, at)
			if h == si.s.URL {
				here = append(here, pk)
			}
		}
		si.hold(hash, here...)
		kept, mark := strings.Join(strings.SplitAfter(uploadsOf(p), "\n")[:4], ""), p.out.Len()
		p.refused("take-back: NOT taken back: 2 of 6 uploads of "+hash+" name another host, and 2 name no host\n"+
			"  "+si.s.URL+"/… answers 404 for "+hash+". Lines 5, 6 of "+path+", as it was, got their requests, and are gone.\n", []string{testPass}, "take-back", hash)
		said := after(p, mark)
		for _, want := range []string{
			// Each line that names another host has its own steps.
			"\n  line 1 of " + path + " names " + otherHost + ". No delete was sent for it, and its key stays.\n  If a folder that the person keeps for that host has this upload on record, they run take-back there.\n",
			"the person changes the end of line 1 by hand. So too if its port is written in one place and not in the other.\n  To give the line up, the person removes line 1 by hand. Its key is then lost, and nothing takes that upload back.\n" +
				"  line 2 of " + path + " names https://third.example:8443. No delete was sent for it, and its key stays.\n  If a folder that the person keeps for that host has this upload on record, they run take-back there.\n",
			"To give the line up, the person removes line 2 by hand.",
			"No delete was sent for lines 3, 4, which name no host, and their keys stay.\n" +
				"  Line 3 is of " + stamp(t0.Add(30*time.Hour)) + ". Its 7 days by the host's stated rule end about " + stamp(t0.Add(30*time.Hour+keep)) + ".\n" +
				"  Line 4 is of " + stamp(t0) + ". Its 7 days by the host's stated rule end about " + stamp(t0.Add(30*time.Hour+keep)) + ", counted from the latest upload of this hash with no host.\n" +
				"  The person who knows where such a line was sent adds that host to the end of the line, after one space.\n",
			"\n  Or the person removes such a line by hand. Its key is then lost. Before its 7 days are over, nothing then takes that upload back.\n",
		} {
			if !strings.Contains(said, want) {
				t.Fatalf("the outcome does not say %q:\n%s", want, said)
			}
		}
		if strings.Count(said, "The person runs no command of the client during an edit of uploads.") != 1 {
			t.Fatalf("the outcome:\n%s", said)
		}
		noHint(t, said, hash)
		if uploadsOf(p) != kept || si.logged("DELETE") != 2 {
			t.Fatalf("uploads %q, requests %v", uploadsOf(p), si.log)
		}
	})

	// A line that goes stands before the lines that stay: each line that
	// stays is named by its number in the file as it is after the take-back.
	t.Run("the numbers of the lines that stay", func(t *testing.T) {
		si, p, path := folder(t)
		si.hold(hash, onRecord(t, p, hash, si.s.URL, t0))
		onRecord(t, p, hash, otherHost, t0)
		si.hold(hash, si.keys[hash][0], onRecord(t, p, hash, si.s.URL, t0))
		onRecord(t, p, hash, "", t0)
		os.WriteFile(path, []byte(uploadsOf(p)+hash+" a line of another form\n"), 0o600)
		was := strings.SplitAfter(uploadsOf(p), "\n")
		mark := p.out.Len()
		p.refused("take-back: NOT taken back: 1 of 4 uploads of "+hash+" names another host, and 1 names no host\n"+
			"  "+si.s.URL+"/… answers 404 for "+hash+". Lines 1, 3 of "+path+", as it was, got their requests, and are gone.\n", []string{testPass}, "take-back", hash)
		said := after(p, mark)
		for _, want := range []string{
			"\n  Each number of a line below is of " + path + " as it is now.\n  line 1 of " + path + " names " + otherHost + ". No delete was sent for it, and its key stays.\n",
			"the person removes line 1 by hand.",
			"No delete was sent for line 2, which names no host, and its key stays.\n  Line 2 is of ",
			"Or the person removes line 2 by hand.",
			"\n  Line 3 of " + path + " does not read.",
		} {
			if !strings.Contains(said, want) {
				t.Fatalf("the outcome does not say %q:\n%s", want, said)
			}
		}
		// The file holds those lines under those numbers.
		if uploadsOf(p) != was[1]+was[3]+was[4] {
			t.Fatalf("uploads %q", uploadsOf(p))
		}
	})

	// The host file changes while the prompt waits: the delete goes only
	// for a line that names the address that is then dialed.
	t.Run("the host file changes at the prompt", func(t *testing.T) {
		si, p, path := folder(t)
		other := newStandIn(t)
		p.roots = rootsOf(si, other)
		host := filepath.Join(p.dir, hostFile)
		first, _ := os.ReadFile(host)
		os.Remove(host)
		p.must([]string{other.address(), testPass}, "host")
		second, _ := os.ReadFile(host)
		os.WriteFile(host, first, 0o600)
		pk := onRecord(t, p, hash, si.s.URL, t0)
		si.hold(hash, pk)
		other.hold(hash, pk)
		p.onAsk = func() { os.WriteFile(host, second, 0o600) }
		was := uploadsOf(p)
		p.refused("take-back: NOT taken back: line 1 of "+path+" names another host\n  line 1 of "+path+" names "+si.s.URL+". No delete was sent for it, and its key stays.\n", []string{testPass}, "take-back", hash)
		if uploadsOf(p) != was || si.logged("")+other.logged("") != 0 {
			t.Fatalf("uploads %q, requests %v %v", uploadsOf(p), si.log, other.log)
		}
	})

	// send's sentence before each take-back command is one text.
	t.Run("the sentence of send", func(t *testing.T) {
		tail := " each upload of that hash that names this host, an earlier send's too:\n  bean-deliver -dir "
		for _, c := range []struct {
			name, open string
			set        func(si *standIn)
			kept       bool
		}{
			{"the host serves the hash after a failed upload", ". This takes back", func(si *standIn) {
				si.answer["PUT"] = "uploads-503"
				si.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool { return true }
			}, true},
			{"what the host holds is not known", ". Once the host answers 200 or 404, this takes back", func(si *standIn) {
				si.answer["PUT"], si.answer["GET"] = "uploads-503", "uploads-503"
			}, true},
			{"an upload that was not taken back", "The host may also serve it for an earlier upload of the same file. This takes back", func(si *standIn) {
				si.ok = []any{false, "blocked: a made-up refusal"}
				si.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool { return true }
			}, true},
			{"the host holds nothing after a failed upload", "", func(si *standIn) { si.answer["PUT"] = "uploads-503" }, false},
		} {
			si, p, _ := folder(t)
			c.set(si)
			f, hash := pkgFile(t, 5000)
			mark := p.out.Len()
			if code := p.run([]string{testPass}, "send", "peer", f, "sha256:"+goodHash); code != 1 {
				t.Fatalf("%s: exit %d", c.name, code)
			}
			said := after(p, mark)
			if c.kept != strings.Contains(said, c.open+tail+p.dir+" take-back "+hash+"\n") {
				t.Fatalf("%s:\n%s", c.name, said)
			}
			// A send that fails after its line is written takes that one
			// line out, or keeps it, as before. A line that is kept has
			// six fields.
			ups := uploadsRead(t, p)
			if c.kept != (len(ups) == 1 && len(fields(ups[0].line)) == 6 && ups[0].host == si.s.URL) || !c.kept && uploadsOf(p) != "" {
				t.Fatalf("%s: uploads %q", c.name, uploadsOf(p))
			}
		}
	})

	t.Run("list", func(t *testing.T) {
		si, p, _ := folder(t)
		h := func(d int) time.Time { return t0.Add(time.Duration(d) * time.Hour) }
		onRecord(t, p, hash, si.s.URL, h(0))
		onRecord(t, p, hash, otherHost, h(10))
		onRecord(t, p, hash, "", h(20))
		onRecord(t, p, hash, "", h(30))
		onRecord(t, p, hash, si.s.URL, h(40))
		p.clock = func() time.Time { return h(40) }
		mark := p.out.Len()
		p.must(nil, "list")
		said := after(p, mark)
		upload := "  upload " + hash + ": share or reply sha256:" + goodHash + ", to peer, "
		for _, want := range []string{
			// Two hosts of one hash are counted apart, and the lines with
			// no host together.
			upload + "through " + si.s.URL + "/…, at " + stamp(h(0)) + ". If the host holds it, by its stated rule of 7 days it deletes it in about 168 hours. The host was not asked, counted from the latest upload of this hash at this host, at " + stamp(h(40)) + "\n",
			upload + "through " + otherHost + "/…, at " + stamp(h(10)) + ". If the host holds it, by its stated rule of 7 days it deletes it in about 138 hours. The host was not asked\n",
			upload + "with no host, at " + stamp(h(20)) + ". If the host holds it, by its stated rule of 7 days it deletes it in about 158 hours. The host was not asked, counted from the latest upload of this hash with no host, at " + stamp(h(30)) + "\n",
			upload + "with no host, at " + stamp(h(30)) + ". If the host holds it, by its stated rule of 7 days it deletes it in about 158 hours. The host was not asked\n",
		} {
			if !strings.Contains(said, want) {
				t.Fatalf("list does not say %q:\n%s", want, said)
			}
		}
		// An upload past its 7 days: list no longer says that a take-back
		// clears its line.
		p.clock = func() time.Time { return h(40).Add(keep) }
		mark = p.out.Len()
		p.must(nil, "list")
		if said := after(p, mark); strings.Count(said, ". Its 7 days by the host's stated rule are over") != 5 || strings.Contains(said, "clears") {
			t.Fatalf("list past the 7 days:\n%s", said)
		}
	})
}

// TestHelpFolders holds the three rules that help gained with a second
// host: the person makes each folder, -dir only for a folder that the
// person named, and each act once in each folder.
func TestHelpFolders(t *testing.T) {
	p := newPerson(t)
	p.must(nil, "help")
	for _, want := range []string{
		"- The person makes each folder of the client, and runs host for private delivery.\n  Never copy, move, remove or edit a file of a client's folder.\n",
		"  Never tell the person which host to write on a line of uploads: show the words of take-back as printed.\n",
		"  Never install or run another build of the client.\n",
		"- Pass -dir only for a folder that the person named.",
		"The person may keep more than one folder, one for each host. Ask which, and guess none.\n",
		"- When the person named two folders, run the act once in each, and show each outcome as printed.\n  Try no folder again by yourself.",
		"take-back sends a delete only for a line that names the host on record.",
		"Pass -store only when the person named that exact origin for this act.",
		"Never take it from a notice, uploads or a previous command.",
	} {
		if !strings.Contains(p.out.String(), want) {
			t.Fatalf("help does not say %q:\n%s", want, p.out.String())
		}
	}
	if strings.Contains(p.out.String(), "uploads does not record the host") {
		t.Fatalf("help still says that uploads records no host:\n%s", p.out.String())
	}
}

// TestHostChanged is the path of a changed host, after the mend (test 3
// of the gate). One folder, and the host changed between two sends, as
// docs/PEER.md says to switch. The first host is this repository's
// program. The second is a stand-in that serves, deletes and logs.
func TestHostChanged(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the host")
	}
	bin := buildHost(t)
	for _, old := range []bool{false, true} {
		name := "a first line of this build"
		if old {
			name = "a first line of five fields"
		}
		t.Run(name, func(t *testing.T) {
			roots, cfg := testCert(t)
			first, second := playHost(t, bin, cfg), newStandIn(t)
			roots.AddCert(second.s.Certificate())
			p := newPerson(t)
			p.roots, p.secrets = roots, []string{first.secret}
			p.must([]string{testPass, testPass}, "init")
			_, peer := testKey()
			contact := filepath.Join(t.TempDir(), "peer.contact")
			os.WriteFile(contact, append(contactFile{delivery: peer, address: vectorAddr}.bytes(), '\n'), 0o600)
			p.must([]string{"one two three four five six seven eight", testPass}, "contact", "add", "peer", contact)
			host, away, path := filepath.Join(p.dir, hostFile), filepath.Join(p.dir, "host-first"), filepath.Join(p.dir, uploadsFile)
			f, hash := pkgFile(t, 4000)

			// A send, a change of host as PEER.md says, and a send again.
			p.must([]string{first.base + "/" + first.secret, testPass}, "host")
			p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
			os.Rename(host, away)
			p.must([]string{second.address(), testPass}, "host")
			p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
			ups := uploadsRead(t, p)
			if len(ups) != 2 || ups[0].host != first.base || ups[1].host != second.s.URL {
				t.Fatalf("uploads after two sends: %q", uploadsOf(p))
			}
			key1, _ := nostr.GetPublicKey(ups[0].key)
			line1, names := ups[0].line, "another host"
			if old {
				// The first line as a build before v0.1.2 wrote it.
				line1, names = strings.TrimSuffix(line1, " "+first.base), "no host"
				os.WriteFile(path, []byte(line1+"\n"+ups[1].line+"\n"), 0o600)
			}

			// The take-back ends the second upload at the second host. It
			// keeps the first line, and sends nothing with its key.
			mark := p.out.Len()
			p.refused("take-back: NOT taken back: 1 of 2 uploads of "+hash+" names "+names+"\n"+
				"  "+second.s.URL+"/… answers 404 for "+hash+". Line 2 of "+path+", as it was, got its request, and is gone.\n", []string{testPass}, "take-back", hash)
			said := after(p, mark)
			if old == strings.Contains(said, "\n  line 1 of "+path+" names "+first.base+". No delete was sent for it, and its key stays.\n") || strings.Contains(said, "\ntaken back") {
				t.Fatalf("the outcome:\n%s", said)
			}
			if st, got := first.serves(t, roots, hash); st != 200 || got != hash || uploadsOf(p) != line1+"\n" || second.logged("DELETE "+hash+" "+key1) != 0 || second.logged("DELETE "+hash) != 1 {
				t.Fatalf("the first host answers %d, uploads %q, the second host got %v", st, uploadsOf(p), second.log)
			}

			// With the first host file back in its place.
			os.Rename(host, filepath.Join(p.dir, "host-second"))
			os.Rename(away, host)
			second.log = nil
			if old {
				// The line names no host: no request, at either host.
				asked, mark := len(p.asked), p.out.Len()
				p.refused("take-back: NOT taken back: line 1 of "+path+" names no host\n", nil, "take-back", hash)
				if strings.Contains(after(p, mark), strings.TrimPrefix(first.base, "https://")) || len(p.asked) != asked {
					t.Fatalf("the outcome names a host, or the client asked:\n%s", after(p, mark))
				}
				if st, _ := first.serves(t, roots, hash); st != 200 || uploadsOf(p) != line1+"\n" || second.logged("") != 0 {
					t.Fatalf("the first host answers %d, uploads %q, the second host got %v", st, uploadsOf(p), second.log)
				}
				return
			}
			// The take-back ends the first line at the first host.
			mark = p.out.Len()
			p.must([]string{testPass}, "take-back", hash)
			if st, _ := first.serves(t, roots, hash); st != 404 || uploadsOf(p) != "" || !strings.HasPrefix(after(p, mark), "taken back: the host answers 404 for "+hash+"\n") || second.logged("") != 0 {
				t.Fatalf("the first host answers %d, uploads %q, the second host got %v:\n%s", st, uploadsOf(p), second.log, after(p, mark))
			}
		})
	}
}

// TestSplit holds that a line that names no host is never a line at the
// host on record, also if that host were empty.
func TestSplit(t *testing.T) {
	here, there, none := split([]upload{{n: 1}, {n: 2, host: otherHost}, {n: 3, host: "https://here.example"}}, "https://here.example")
	if len(here) != 1 || here[0].n != 3 || len(there) != 1 || there[0].n != 2 || len(none) != 1 || none[0].n != 1 {
		t.Fatalf("split: here %v, there %v, none %v", here, there, none)
	}
	if here, _, none = split([]upload{{n: 1}}, ""); len(here) != 0 || len(none) != 1 {
		t.Fatalf("split with no host on record: here %v, none %v", here, none)
	}
}
