package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestListShares holds that list shows the first 12 digits of a share's
// id, as receive does: the whole id for check-bundle comes from the
// sender, by another way.
func TestListShares(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	a := recording(t, "a")
	p.must([]string{testPass}, "receive", "-out", out)
	before := p.out.Len()
	p.must(nil, "list")
	said := p.out.String()[before:]
	if strings.Contains(said, a.share) || !strings.Contains(said, "package received, line ") || !strings.Contains(said, ". The notice named an id starting "+a.share[7:19]+"\n") || !strings.Contains(said, "The person takes the whole id from the sender, by another way than the host.") {
		t.Fatalf("list:\n%s", said)
	}
}

// TestTornUploadsWords holds the words for a torn uploads: its last line
// may be whole, with the only key that deletes. list says what it did
// not show.
func TestTornUploadsWords(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	os.WriteFile(filepath.Join(p.dir, uploadsFile), []byte("abc def"), 0o600)
	p.refused("list: 1 thing on record does not read", nil, "list")
	if !strings.Contains(p.out.String(), "The person looks at that line. If it has its five or six fields, they add a line end. They remove it only if it is cut short, and its key is then lost. Its lines are not shown\n") {
		t.Fatalf("list:\n%s", p.out.String())
	}
}

// TestPublicHalf holds the words for a key with no delivery.pub: list
// counts it as a fault, and me names the true next step.
func TestPublicHalf(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	os.Remove(filepath.Join(p.dir, pubFile))
	p.refused("  its public half: "+filepath.Join(p.dir, pubFile)+" could not be read. The person writes it again from the delivery key, as the client's README says under delivery.pub\n", nil, "list")
	os.WriteFile(filepath.Join(p.dir, pubFile), []byte("x\n"), 0o600)
	p.refused("me: "+filepath.Join(p.dir, pubFile)+" is not a public key. The person writes it again from the delivery key, as the client's README says under delivery.pub. Nothing was written\n", nil, "me", "-address", "age1madeup", "-out", p.dir+"/me.contact")
	q := newPerson(t)
	q.refused("me: there is no delivery key in "+q.dir+". The person runs bean-deliver init first", nil, "me", "-address", "age1madeup", "-out", q.dir+"/me.contact")
}

// TestShortFrames holds that an OK or an AUTH of too few members is not
// read as the answer, and does not stop the client.
func TestShortFrames(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	si.frames = "ok-short.frames"
	f, _ := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	q, _, out := inbox(t, "auth-short.frames")
	q.must([]string{testPass}, "receive", "-out", out)
	if !strings.Contains(q.out.String(), "Packages received: 1.") {
		t.Fatalf("receive:\n%s", q.out.String())
	}
}

// TestSeenSharesLines holds the lines of seen-shares that count: a line
// of another hash form, of five fields, or of a time that does not read
// is no share seen. Of two lines of one share, the first is named.
func TestSeenSharesLines(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	a := recording(t, "a")
	path := filepath.Join(p.dir, seenShares)
	os.WriteFile(path, []byte(strings.Join([]string{
		"sender " + a.share + " nothex 1700000000",
		"sender " + a.share + " " + a.hash + " 1700000000 a-fifth",
		"sender " + a.share + " " + a.hash + " 17e8",
	}, "\n")+"\n"), 0o600)
	p.must([]string{testPass}, "receive", "-out", out)
	os.Remove(filepath.Join(out, a.hash+".bean"))
	os.WriteFile(path, []byte("sender "+a.share+" "+a.hash+" 1700000000\nsender "+a.share+" "+a.hash+" 1700000001\n"), 0o600)
	os.Remove(filepath.Join(p.dir, seenWraps))
	before := p.out.Len()
	p.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", out)
	if !strings.Contains(p.out.String()[before:], "  To take it again, the person removes line 1 of "+path+", and runs receive again.\n") {
		t.Fatalf("receive:\n%s", p.out.String()[before:])
	}
}

// TestSeenWrapsLines holds the lines of seen-wraps that count: an id of
// another form, two fields or four, is no wrap seen.
func TestSeenWrapsLines(t *testing.T) {
	p := newPerson(t)
	now := time.Now().Unix()
	t1, t2 := strconv.FormatInt(now+3600, 10), strconv.FormatInt(now-60, 10)
	id := strings.Repeat("a", 64)
	os.MkdirAll(p.dir, 0o700)
	os.WriteFile(filepath.Join(p.dir, seenWraps), []byte(strings.Join([]string{
		strings.Repeat("z", 64) + " " + t1 + " " + t2,
		id + " " + t1,
		strings.Repeat("b", 64) + " " + t1 + " " + t2 + " a-fourth",
	}, "\n")+"\n"), 0o600)
	e := &env{dir: p.dir}
	ls, err := e.readLines(seenWraps, "")
	if err != nil {
		t.Fatal(err)
	}
	m, err := e.seenWraps(ls, time.Unix(now, 0), true)
	if err != nil || len(m) != 0 {
		t.Fatalf("seen-wraps: %v %v", m, err)
	}
}

// TestTakeBackNamesLines holds that a take-back that ends well still
// names the lines of uploads that do not read.
func TestTakeBackNamesLines(t *testing.T) {
	si := newStandIn(t)
	p := sender(t, si)
	f, hash := pkgFile(t, 5000)
	p.must([]string{testPass}, "send", "peer", f, "sha256:"+goodHash)
	path := filepath.Join(p.dir, uploadsFile)
	os.WriteFile(path, []byte(uploadsOf(p)+"a line of another form\n"), 0o600)
	p.must([]string{testPass}, "take-back", hash)
	if !strings.Contains(p.out.String(), "taken back: the host answers 404 for "+hash) || !strings.Contains(p.out.String(), "  Line 1 of "+path+" does not read.") {
		t.Fatalf("take-back:\n%s", p.out.String())
	}
}

// TestOutDots holds that an out folder with a .. in its name is refused:
// a link before it would move the folder.
func TestOutDots(t *testing.T) {
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	p.ends(2, "receive: name the out folder with no .. in it: go to the folder first, or name it from the top. Nothing was fetched", nil, "receive", "-out", "x/../y")
}

// TestNotFetchedNotRemembered holds that a package that was in the folder
// already, and was not fetched, goes on no line of seen-shares.
func TestNotFetchedNotRemembered(t *testing.T) {
	p, _, out := inbox(t, "two.frames")
	a := recording(t, "a")
	os.WriteFile(filepath.Join(out, a.hash+".bean"), a.body, 0o600)
	p.must([]string{testPass}, "receive", "-out", out)
	b, _ := os.ReadFile(filepath.Join(p.dir, seenShares))
	if strings.Contains(string(b), a.hash) || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("seen-shares: %q", b)
	}
}
