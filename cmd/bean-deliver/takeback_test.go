package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// twice sends one file twice, so that two uploads of it are on record,
// each with its own key.
func twice(t *testing.T, si *standIn) (*person, string, []string) {
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	var keys []string
	for _, l := range strings.Split(strings.TrimSpace(uploadsOf(p)), "\n") {
		pk, _ := nostr.GetPublicKey(fields(l)[3])
		keys = append(keys, pk)
	}
	return p, hash, keys
}

// TestTakeBack holds T1 to T6.
func TestTakeBack(t *testing.T) {
	si := newStandIn(t)
	p, hash, keys := twice(t, si)
	// T1 and T2: before any prompt.
	asked := len(p.asked)
	p.ends(2, "take-back: a hash is 64 hex digits in lower case, as send printed it. Nothing was taken back\n", nil, "take-back", hash[:63])
	p.refused("take-back: no upload of "+goodHash+" is on record in "+filepath.Join(p.dir, uploadsFile)+". bean-deliver list shows the uploads that are. Nothing was taken back\n", nil, "take-back", goodHash)
	if len(p.asked) != asked {
		t.Fatal("take-back asked before it refused")
	}
	was := uploadsOf(p)

	// T4: a host that answers 200 to each delete and to the fetch. The
	// lines stay.
	si.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool { return true }
	p.refused("take-back: NOT taken back: the host answers 200 for "+hash+"\n  the delete with the key of line 1 of uploads, at ", []string{testPass}, "take-back", hash)
	// Each delete is told apart, and a 200 carries no words.
	if !strings.Contains(p.out.String(), ", to peer, a share or reply whose id starts "+goodHash[:12]+": the host answered 200\n  the delete with the key of line 2 of uploads") {
		t.Fatalf("take-back:\n%s", p.out.String())
	}
	if !strings.Contains(p.out.String(), ": the host answered 200\n  The keys of its uploads stay in "+filepath.Join(p.dir, uploadsFile)+". This tries again, later:\n  bean-deliver -dir "+p.dir+" take-back "+hash+"\n") {
		t.Fatalf("take-back:\n%s", p.out.String())
	}
	if uploadsOf(p) != was {
		t.Fatalf("uploads changed: %q", uploadsOf(p))
	}
	// T5: a host that refuses each delete. The keys stay.
	si.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool { playAnswer(t, w, "refused-403"); return true }
	before := p.out.Len()
	p.refused("take-back: NOT taken back: the host answers 200 for "+hash, []string{testPass}, "take-back", hash)
	if strings.Count(p.out.String()[before:], ": the host answered 403 (it said: only a key that uploaded this blob can delete it)\n") != 2 || uploadsOf(p) != was {
		t.Fatalf("each delete refused:\n%s\nuploads %q", p.out.String()[before:], uploadsOf(p))
	}
	// T6: the gate's 403 on the fetch.
	delete(si.hook, "DELETE")
	si.hook["GET"] = func(w http.ResponseWriter, r *http.Request) bool { playAnswer(t, w, "gate-403"); return true }
	si.hook["DELETE"] = si.hook["GET"]
	p.refused("take-back: NOT taken back: the host answered 403 (it said: not this address, ask the operator for the current one). The address on record may not be current. The person asks the operator for the current one, moves the file host away under another name, and runs bean-deliver host at their own terminal\n", []string{testPass}, "take-back", hash)
	if uploadsOf(p) != was {
		t.Fatalf("uploads changed: %q", uploadsOf(p))
	}
	// T3: a delete with the key of each upload, and then the host answers
	// 404: the lines go.
	delete(si.hook, "GET")
	delete(si.hook, "DELETE")
	si.log = nil
	p.must([]string{testPass}, "take-back", hash)
	for _, k := range keys {
		if si.logged("DELETE "+hash+" "+k) != 1 {
			t.Fatalf("no delete with the key %s: %v", k, si.log)
		}
	}
	if !strings.Contains(p.out.String(), "taken back: the host answers 404 for "+hash+"\n") || uploadsOf(p) != "" {
		t.Fatalf("uploads %q:\n%s", uploadsOf(p), p.out.String())
	}
}

// TestTakeBackKeepsOthers holds that a take-back drops only the lines of
// its own hash, and that a line of another form stays.
func TestTakeBackKeepsOthers(t *testing.T) {
	si := newStandIn(t)
	p, hash, _ := twice(t, si)
	f, other := pkgFile(t, 6000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	os.WriteFile(filepath.Join(p.dir, uploadsFile), []byte(uploadsOf(p)+"a line of another form\n"), 0o600)
	p.must([]string{testPass}, "take-back", hash)
	if got := uploadsOf(p); strings.Contains(got, hash) || !strings.Contains(got, other) || !strings.Contains(got, "a line of another form\n") {
		t.Fatalf("uploads: %q", got)
	}
}
