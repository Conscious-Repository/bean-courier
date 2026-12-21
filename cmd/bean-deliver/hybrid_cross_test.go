//go:build cross

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestHybridExchange runs the two programs on opposite sides of a sealed
// file. Bean gets only test logs and made-up readings. The courier gets
// public contacts, ciphertext and record IDs. No live relay is involved.
func TestHybridExchange(t *testing.T) {
	binary := os.Getenv("BEAN")
	if binary == "" {
		t.Skip("set BEAN to a hybrid Bean binary")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	bin := buildHost(t)
	t.Run("private", func(t *testing.T) { hybridExchange(t, binary, bin, false, false) })
	t.Run("separate stores", func(t *testing.T) { hybridExchange(t, binary, bin, true, false) })
	t.Run("signed routes", func(t *testing.T) { hybridExchange(t, binary, "", true, true) })
	t.Run("open host", func(t *testing.T) { hybridExchange(t, binary, bin, true, true) })
}

func hybridExchange(t *testing.T, binary, bin string, named, routed bool) {
	roots, cfg := testCert(t)
	open := routed && bin != ""
	var host played
	var cards *standCards
	if routed {
		cards = newStandCards(t)
		roots.AddCert(cards.s.Certificate())
	} else {
		host = playHost(t, bin, cfg)
	}
	type peer struct {
		*person
		home, name, words, key, addr, confirm, contact, inbox string
	}
	bean := func(p *peer, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"-dir", filepath.Join(p.home, "log")}, args...)...)
		cmd.Dir = p.home
		cmd.Env = []string{"HOME=" + p.home, "PATH=" + os.Getenv("PATH")}
		out, err := cmd.CombinedOutput()
		// A key-sealed reply must check out, then stop before writing when
		// the test gives it no terminal. Never supply consent for the reader.
		if args[0] == "accept" {
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 ||
				!bytes.Contains(out, []byte("nothing was taken: bean accept asks before it writes")) {
				t.Fatal("expected the checked reply to wait for the reader")
			}
		} else if err != nil {
			t.Fatalf("bean %s: %v", args[0], err)
		}
		return string(out)
	}
	field := func(out, prefix string) string {
		t.Helper()
		s := strings.TrimPrefix(lineOf(out, prefix), prefix)
		if s == "" {
			t.Fatalf("missing Bean field %q", prefix)
		}
		return s
	}
	start := func(name string) *peer {
		p := &peer{person: newPerson(t), home: t.TempDir(), name: name}
		bean(p, "init")
		p.words = field(bean(p, "whoami"), "identity words ")
		p.key = filepath.Join(p.home, "test.key")
		a := bean(p, "address", "-out", p.key, "-plain")
		p.addr = field(a, "address ")
		p.confirm = field(a, "address words ")
		if !strings.HasPrefix(p.addr, "age1pq1") {
			t.Fatal("expected a hybrid reader address")
		}
		p.roots = roots
		p.must([]string{testPass, testPass}, "init")
		if routed {
			if open && name == "bob" {
				host = playMode(t, bin, cfg, p.pub())
				p.inbox = "wss://" + strings.TrimPrefix(host.base, "https://")
				p.secrets = []string{host.secret}
			} else {
				r := publicInbox(t)
				roots.AddCert(r.s.Certificate())
				p.inbox = inboxURL(r)
			}
			p.writeRelays(cards.line())
			p.must([]string{"publish", testPass}, "card", "publish", "-address", p.addr, "-inbox", p.inbox)
		} else {
			p.secrets = []string{host.secret}
			p.must([]string{host.base + "/" + host.secret, testPass}, "host")
			p.contact, _ = contactOf(t, p.person, p.addr)
		}
		return p
	}
	pinPeer := func(p, other *peer) {
		file := other.contact
		if routed {
			file = filepath.Join(p.home, "peer.contact")
			p.must([]string{other.pub()[:16]}, "card", "find", "-out", file)
		}
		p.must([]string{other.words, testPass}, "contact", "add", other.name, file)
	}
	transfer := func(sender, reader *peer, file, id string) string {
		t.Helper()
		sealed, kind, err := readPackage(file)
		if err != nil || kind != "hybrid" {
			t.Fatal("expected a hybrid package")
		}
		var opt []string
		ownStore := open && sender.name == "bob"
		if ownStore {
			opt = []string{"-inbox", reader.inbox, "-store", host.base}
		} else if named {
			s := publicStore(t) // a different origin in each direction
			roots.AddCert(s.s.Certificate())
			opt = []string{"-store", s.s.URL}
			if routed {
				opt = append([]string{"-inbox", reader.inbox}, opt...)
			}
			defer s.s.Close()
			defer func() {
				if s.logged("PUT") != 1 || s.logged("GET "+hashOf(sealed)) != 2 {
					t.Error("expected upload, read-back and receipt on the chosen store")
				}
			}()
		}
		sent := sender.out.Len()
		send, answers := []string{"send"}, []string{testPass}
		if ownStore {
			send = append(send, "-write")
			answers = append(answers, host.base+" "+host.secret)
		}
		send = append(send, opt...)
		sender.must(answers, append(send, reader.name, file, id)...)
		if !strings.Contains(sender.out.String()[sent:], "share or reply id "+id) {
			t.Fatal("send did not show the expected record id")
		}
		inbox := t.TempDir()
		receive := append([]string{"receive"}, opt...)
		if routed && sender.name == "alice" {
			// Bob has no pin yet. Even pinning Alice must not lift his block.
			mark := reader.out.Len()
			reader.must([]string{testPass}, "requests", "-inbox", reader.inbox)
			if !strings.Contains(reader.out.String()[mark:], sender.pub()+"  1 distinct wrap") {
				t.Fatal("missing request from Alice")
			}
			choice := []string{testPass, sender.pub()}
			reader.must(choice, "block", "add")
			pinPeer(reader, sender)
			reader.must([]string{testPass}, append(receive, "-out", inbox)...)
			if entries, err := os.ReadDir(inbox); err != nil || len(entries) != 0 {
				t.Fatal("block failed after pin")
			}
			reader.must(choice, "block", "remove")
		}
		received := reader.out.Len()
		reader.must([]string{testPass}, append(receive, "-out", inbox)...)
		said := reader.out.String()[received:]
		if !strings.Contains(said, "share or reply whose id starts "+id[7:19]) || strings.Contains(said, id) {
			t.Fatal("receive must show only the prefix of the notice's record id")
		}
		path := filepath.Join(inbox, hashOf(sealed)+".bean")
		if !bytes.Equal(sealedFile(t, path), sealed) {
			t.Fatal("courier changed the sealed bytes")
		}
		if ownStore {
			sender.must([]string{testPass}, "take-back", "-store", host.base, hashOf(sealed))
			host.stop()
		}
		return path
	}

	alice, bob := start("alice"), start("bob")
	pinPeer(alice, bob)
	if !routed {
		pinPeer(bob, alice)
	}
	bean(alice, "add", "lab.hdl-cholesterol", "61", "-unit", "mg/dL")
	var reading struct{ ID string }
	if json.Unmarshal([]byte(bean(alice, "ls", "-json", "-type", "lab.hdl-cholesterol")), &reading) != nil || reading.ID == "" {
		t.Fatal("missing synthetic reading")
	}
	share := filepath.Join(alice.home, "share.bean")
	sid := field(bean(alice, "share", "-yes", "-for", bob.addr, "-address-words", bob.confirm, "-out", share, reading.ID), "share record ")
	got := transfer(alice, bob, share, sid)
	bean(bob, "check-bundle", "-key", bob.key, "-signer", alice.words, "-share", sid, got)
	reply := filepath.Join(bob.home, "reply.bean")
	rid := field(bean(bob, "reply", "-to", got, "-key", bob.key, "-for", alice.addr, "-address-words", alice.confirm, "-yes", "-out", reply, reading.ID, "synthetic reply"), "reply record ")
	back := transfer(bob, alice, reply, rid)
	if !routed {
		host.stop()
	}
	before := bean(alice, "ls", "-all", "-json")
	out := bean(alice, "accept", "-key", alice.key, "-label", bob.name, "-signer", bob.words, "-reply", rid, back)
	if !strings.Contains(out, "-reply: this is the reply whose whole id you gave.") || !strings.Contains(out, "synthetic reply") ||
		bean(alice, "ls", "-all", "-json") != before {
		t.Fatal("reply was not checked or the log changed without consent")
	}
}
