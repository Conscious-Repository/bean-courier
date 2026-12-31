package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// cmdReceive fetches each new package of a pinned contact (3.5). The
// order is the order of the rows R1 to R31, but for the first half of
// R28, which comes before the fetch. A wrap goes on seen-wraps only at an
// end that no later run can change: refused for what it is, a file of
// those bytes that is there, and a package written.
//
// It exits 0 when each notice ended as a package written, one seen
// before, locally blocked, or already on disk. Other ends exit 1, after
// the count of each class.
func cmdReceive(e *env, args []string) error {
	inbox, store, args, err := deliveryOptions(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("receive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flagOut := fs.String("out", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *flagOut == "" {
		return useErr("receive [-inbox <wss origin>] [-store <https origin>] -out <folder>")
	}
	// R1: the name goes into the command that the person pastes. The
	// name as given and the name cleaned both hold to the rule, and the
	// cleaned one is used from here on.
	out := filepath.Clean(*flagOut)
	if !outForm.MatchString(*flagOut) || !outForm.MatchString(out) {
		return useErr("name the out folder with letters, digits and . _ / + @ - only, and not with - first, so that the printed command is safe to copy. Or go into the folder, and name it as a dot. Nothing was fetched")
	}
	// A .. is cleaned by its letters, and lands elsewhere when the part
	// before it is a link.
	for _, part := range strings.Split(*flagOut, "/") {
		if part == ".." {
			return useErr("name the out folder with no .. in it: go to the folder first, or name it from the top. Nothing was fetched")
		}
	}
	if fi, err := os.Stat(out); err != nil || !fi.IsDir() {
		return useErr("%s is not a folder. Nothing was fetched", out)
	}
	return e.readInbox(inbox, store, out)
}

// requests never takes a store or output folder. Only receive has a
// nonempty output folder, checked before opening the delivery key.
func cmdRequests(e *env, args []string) error {
	var inbox address
	if len(args) != 0 {
		if len(args) != 2 || args[0] != "-inbox" {
			return useErr("requests [-inbox <wss origin>]")
		}
		var ok bool
		inbox, ok = parseInbox(args[1])
		if !ok {
			return useErr(inboxUse)
		}
	}
	return e.readInbox(inbox, address{}, "")
}

func (e *env) readInbox(inbox, store address, out string) error {
	preview := out == ""
	if err := e.needKey(); err != nil {
		return err
	}
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	// Before the prompt, and before the relay is dialed.
	wrapLines, err := e.readLines(seenWraps, "Nothing was "+e.verb)
	if err != nil {
		return err
	}
	var shares map[string]shareLine
	var nShares int
	if !preview {
		shares, nShares, err = e.seenShares()
		if err != nil {
			return err
		}
	}
	shown, err := e.relayName(inbox, e.verb)
	if err != nil {
		return err
	}
	if err := e.needPins(); err != nil {
		return err
	}
	if preview {
		e.p.line("requests: AUTH links your delivery key, network address and timing at %s.", shown)
		e.p.line("  This lists unpinned sender keys from one answer. No files will be fetched. Never pin a key from a notice.")
		if e.p.err != nil {
			return e.p.err
		}
	} else if inbox.base != "" {
		e.p.line("receive: AUTH links your delivery key, network address and timing at %s.", shown)
		e.p.line("  Pins record entered identity words. They cannot prove who holds a key.")
		if store.base == "" {
			e.p.line("  Show store claims only. No file will be fetched.")
		} else {
			e.p.line("  Allow %s for all unblocked pinned contacts this run. Skip notices without a store.", store.base)
		}
	} else if store.base != "" {
		e.p.line("receive: for this run, allow %s for all unblocked pinned contacts. Older notices still use the private host.", store.base)
	}
	var approved *link
	if store.base != "" {
		approved = e.link(store)
	}
	sk, pk, err := e.openKey(e.passPrompt(shown))
	if err != nil {
		return err
	}
	blocks, err := e.openBlocks(sk, pk)
	if err != nil {
		return err
	}
	a, err := e.openRelay(inbox, sk, pk)
	if err != nil {
		return err
	}
	e.p.secret = a.secret
	pins, err := openPins(e, sk, pk)
	if err != nil {
		return err
	}
	byKey := map[string]pin{}
	for _, p := range pins {
		byKey[p.delivery] = p
	}
	now := e.now()
	seen, err := e.seenWraps(wrapLines, now, !preview)
	if err != nil {
		return err
	}
	l := e.link(a)
	ctx := context.Background()
	raws, full, err := l.fetchWraps(ctx, sk, pk, now)
	if err != nil {
		if preview {
			return errors.New("the relay did not give a complete authenticated answer. No requests were listed")
		}
		return fmt.Errorf("%s. Nothing was fetched", err)
	}
	now = e.now() // A notice may have expired while waiting for the relay.
	if !preview {
		e.p.line("receive: the relay gave %s", count(len(raws), "notice", "notices"))
	}
	requests := map[string]int{}
	blocked := 0

	r := &reading{e: e, out: out, shares: shares, nShares: nShares, count: map[refusal]int{}, verified: map[string]int64{}}
	type todo struct {
		o    opened
		p    pin
		from *link
	}
	var todos []todo
	var size int64
	conflict := false
	waits := map[string]int64{} // R23 counts a package once, by its hash
	met := map[string]bool{}    // R14 within one answer too
	for _, raw := range raws {
		w, exp, err := checkWrap(raw, pk, now.Unix())
		if err != nil {
			r.refuse(err, opened{})
			continue
		}
		if seen[w.ID] || met[w.ID] {
			r.skipped++
			continue
		}
		met[w.ID] = true
		o, err := openLayers(w, exp, sk)
		if err != nil {
			if !preview {
				r.refuse(err, o) // can record an unreadable wrap
			}
			continue
		}
		// Only the verified seal identifies the sender. Stop before
		// revealing a store or accepting even a matching local file.
		if _, stop := slices.BinarySearch(blocks, o.sender); stop {
			blocked++
			continue
		}
		// R19: only a pinned key causes a fetch. The wrap stays off the
		// list, so that a pin put right later finds it.
		p, ok := byKey[o.sender]
		if preview {
			if !ok {
				requests[o.sender]++
			}
			continue
		}
		if !ok {
			r.refuse(rStranger, opened{})
			continue
		}
		// A pin authenticates the claim. Only the local option supplies a
		// public destination. Leave an unapproved wrap available for retry.
		from := l
		if inbox.base != "" && o.n.store == "" {
			e.p.line("  The key pinned as %s named no store. Skipped. A public inbox supplies no private host.", p.name)
			r.count[rStore]++
			continue
		}
		if o.n.store != "" {
			if o.n.store != store.base {
				e.p.line("  The key pinned as %s names %s. Skipped. Choose a store independently before using -store.", p.name, o.n.store)
				r.count[rStore]++
				continue
			}
			from = approved
		}
		if r.seenShare(p, o) {
			continue
		}
		todos = append(todos, todo{o, p, from})
		// By its hash, once, and only what will be fetched: a file of
		// that name is there already, whatever its bytes.
		if _, err := os.Lstat(filepath.Join(out, o.n.sha256+".bean")); waits[o.n.sha256] == 0 && os.IsNotExist(err) {
			waits[o.n.sha256] = o.n.size
			size += o.n.size
		} else if prior := waits[o.n.sha256]; prior != 0 && prior != o.n.size {
			conflict = true
		}
	}
	if preview {
		e.p.line("requests: %s. A key does not identify a person. Different wraps can carry the same notice.", count(len(requests), "unpinned key", "unpinned keys"))
		for _, key := range slices.Sorted(maps.Keys(requests)) {
			e.p.line("  %s  %s", key, count(requests[key], "distinct wrap", "distinct wraps"))
		}
		e.p.line("  A relay can hide notices. Blocks apply only to the chosen keys in this client folder.")
		if full {
			e.p.line("  The answer reached %d notices. More may wait.", len(raws))
		}
		return e.p.err
	}
	if blocked > 0 {
		e.p.line("  Skipped by local block: %s.", count(blocked, "notice", "notices"))
	}
	// R23: what waits, before the first fetch. It asks nothing.
	if conflict {
		e.p.line("receive: the notices give different sizes for one hash. The total size is unknown.")
	} else if len(waits) > 0 {
		verb := "wait"
		if len(waits) == 1 {
			verb = "waits"
		}
		// What the notices name, not what the host holds.
		e.p.line("receive: %s %s, %d bytes in all, as the notices name them", count(len(waits), "package", "packages"), verb, size)
	}
	for _, t := range todos {
		r.take(ctx, t.from, t.o, t.p)
	}
	return r.end(len(raws), full, a.secret == "")
}

// outForm is trial 1's rule for the name of the out folder (R1).
var outForm = regexp.MustCompile(`^[A-Za-z0-9._/+@][A-Za-z0-9._/+@-]*$`)

// reading is one run of receive: its counts, and the shares written.
type reading struct {
	e        *env
	out      string
	shares   map[string]shareLine
	nShares  int              // the lines of seen-shares
	verified map[string]int64 // length for each verified digest, zero for a mismatch
	count    map[refusal]int
	got      int
	skipped  int
	already  int
}

// refuse counts a refusal. A wrap whose id holds goes on seen-wraps when
// its class is an end.
func (r *reading) refuse(err error, o opened) {
	var c refusal
	if !errors.As(err, &c) {
		c = rForm
	}
	r.count[c]++
	if o.id != "" && (c == rForm || c == rNoOpen || c == rForged) {
		r.end1(o)
	}
}

// end1 puts a wrap on seen-wraps. A line that is not written costs a
// second look at the next run, and no more: R28 finds the file.
func (r *reading) end1(o opened) {
	if appendLine(r.e.path(seenWraps), fmt.Sprintf("%s %d %d", o.id, o.exp, r.e.now().Unix())) != nil {
		r.e.p.line("  %s could not be written. The next run looks at this notice again.", r.e.path(seenWraps))
	}
}

// seenShare is R22: a notice whose contact and share id are on
// seen-shares. If that line names the notice's hash, and the file of
// that hash in the out folder holds those bytes, the package is in the
// folder already: an end, and no refusal. Else nothing is fetched, the
// wrap stays off seen-wraps, and the words name the line to remove.
func (r *reading) seenShare(p pin, o opened) bool {
	s, ok := r.shares[p.name+" "+o.n.share]
	if !ok {
		return false
	}
	f := filepath.Join(r.out, o.n.sha256+".bean")
	if s.hash == o.n.sha256 && r.localFile(f, o, p, &s) {
		return true
	}
	r.count[rShareSeen]++
	r.e.p.line("  an id seen before from the key pinned as %s. The earlier package arrived at %s as %s.bean.", p.name, stamp(time.Unix(s.at, 0)), s.hash)
	r.e.p.line("  To take it again, the person removes line %d of %s, and runs receive again.", s.n, r.e.path(seenShares))
	return true
}

// take fetches one package by its hash (R24 to R27), checks its size and
// hash, and writes it as a new file over no file (R28, R29). Only then
// does the wrap go on seen-wraps, and the share on seen-shares.
func (r *reading) take(ctx context.Context, l *link, o opened, p pin) {
	if r.seenShare(p, o) { // one written earlier in this run
		return
	}
	f := filepath.Join(r.out, o.n.sha256+".bean")
	// R28, first half: no request for a name that is taken.
	if r.there(f, o, p) {
		return
	}
	b, st, err := l.fetch(ctx, o.n.sha256, o.n.size)
	switch {
	case err != nil && o.n.store != "":
		r.e.p.line("  %s answered %s for the file named by the key pinned as %s.", l.a.base, answered(st), p.name)
		r.count[rStoreFailed]++
		return
	case st == 404:
		r.count[rGone]++
		return
	case st == noAnswer || st == noRequest:
		r.count[rNoAnswer]++
		return
	case err != nil:
		r.count[rHostRefused]++
		return
	case int64(len(b)) > o.n.size:
		// At the read cap we may have only a prefix, not a full file.
		r.e.p.line("  The response from %s exceeded the %d bytes named by the key pinned as %s. The read stopped before checking the full digest.", l.a.shown(), o.n.size, p.name)
		r.count[rOversize]++
		return
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != o.n.sha256 {
		if l.a.secret == "" {
			r.e.p.line("  %s served other bytes than the key pinned as %s named.", l.a.base, p.name)
			r.count[rStoreFailed]++
			return
		}
		r.count[rOtherBytes]++
		return
	}
	if int64(len(b)) != o.n.size {
		r.count[rSize]++
		r.e.p.line("  The bytes from %s match the hash and have length %d. The key pinned as %s named %d. Nothing was written.", l.a.shown(), len(b), p.name, o.n.size)
		return
	}
	if err := writeLinked(f, b); err != nil {
		clear(r.verified) // a file came since the look: look again
		if errors.Is(err, fs.ErrExist) && r.there(f, o, p) {
			return
		}
		r.count[rUnwritten]++
		return
	}
	r.verified[o.n.sha256] = o.n.size
	r.end1(o)
	r.got++
	r.e.p.line("received: %s", f)
	r.e.p.line("  %d bytes from %s, SHA-256 %s, from the key pinned as %s", o.n.size, l.a.shown(), o.n.sha256, p.name)
	r.remember(o, p)
	r.check(f, o, p)
}

// remember puts the share of a package fetched on seen-shares. A package
// that was in the folder already, and was not fetched, goes on no line.
func (r *reading) remember(o opened, p pin) {
	now := r.e.now().Unix()
	if appendLine(r.e.path(seenShares), fmt.Sprintf("%s %s %s %d", p.name, o.n.share, o.n.sha256, now)) != nil {
		r.e.p.line("  %s could not be written.", r.e.path(seenShares))
	} else {
		r.nShares++
		r.shares[p.name+" "+o.n.share] = shareLine{n: r.nShares, hash: o.n.sha256, at: now}
	}
}

// check prints the check that the person runs.
func (r *reading) check(f string, o opened, p pin) {
	e := r.e
	e.p.line("  The notice names a share or reply whose id starts %s. That shows only what the key pinned as %s named.", o.n.share[7:19], p.name)
	e.p.line("  Run this at your own terminal. An assistant does not run it for you.")
	e.p.line(`  bean check-bundle -key <your key file> -signer "%s" -share <the share id from the sender> "%s"`, p.words, f)
	e.p.line("  If this package is a reply to a share of yours, run instead:")
	e.p.line(`  bean accept -key <your key file> -signer "%s" -reply <the reply id from the sender> -label=%s "%s"`, p.words, p.name, f)
}

// there looks at the name of a package in the out folder (R28). A file
// of the notice's bytes is an end: the package is there, and the check
// is printed as for a package received. A file of other bytes, or a
// name that is no file, is not: it may be a file cut by a stop, which
// the person moves away.
func (r *reading) there(f string, o opened, p pin) bool {
	if _, err := os.Lstat(f); os.IsNotExist(err) {
		return false
	}
	if r.localFile(f, o, p, nil) {
		return true
	}
	r.count[rThereOther]++
	r.e.p.line("  %s is there with other bytes, or is no file. The person moves it away, and runs receive again.", f)
	return true
}

// localFile handles a file whose bytes match the digest. Cache the
// verified length independently of any sender's claim. A conflicting
// notice cannot be fixed by moving the file or removing a receipt.
func (r *reading) localFile(f string, o opened, p pin, prior *shareLine) bool {
	n := o.n
	size, known := r.verified[n.sha256]
	if !known {
		fi, err := os.Lstat(f)
		if err == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() <= maxBlob && hashFile(f, fi.Size()) == n.sha256 {
			size = fi.Size()
		}
		r.verified[n.sha256] = size
	}
	if size == 0 {
		return false
	}
	if size != n.size {
		r.count[rSize]++
		r.e.p.line("  %s matches the hash and has %d bytes. The key pinned as %s named %d. Keep the file and receipt. Ask the sender to check the size.", f, size, p.name, n.size)
		return true
	}
	r.already++
	r.end1(o)
	if prior != nil {
		r.e.p.line("  %s is there already, from a package received at %s. Nothing was written.", f, stamp(time.Unix(prior.at, 0)))
	} else {
		r.e.p.line("  %s is there already, with the bytes that the key pinned as %s named. Nothing was written.", f, p.name)
		r.check(f, o, p)
	}
	return true
}

// Bound the read even if the local file grows after the size check.
func hashFile(f string, size int64) string {
	h, err := os.Open(f)
	if err != nil {
		return ""
	}
	defer h.Close()
	s := sha256.New()
	if n, err := io.Copy(s, io.LimitReader(h, size+1)); err != nil || n != size {
		return ""
	}
	return hex.EncodeToString(s.Sum(nil))
}

// The words of each class, in the order of the count.
var classWords = []struct {
	c refusal
	w string
}{
	{rForm, "not well formed"},
	{rExpired, "expired, by this machine's clock"},
	{rNotMine, "not for this delivery key"},
	{rNoOpen, "do not open with this delivery key"},
	{rForged, "forged: the seal's signer is not the key that the notice names"},
	{rStranger, "from a key that is not pinned, and the next run looks again"},
	{rShareSeen, "an id seen before, as the lines above say"},
	{rStore, "named no store or one you did not choose for this run. No fetch was made for those notices"},
	{rStoreFailed, "the chosen store did not deliver the stated bytes. Retry with the same -store choice"},
	{rSize, "the stated size disagrees with a file of the stated hash. Ask for a corrected notice"},
	{rOversize, "the response exceeded the stated size. Check the size with the sender before retrying"},
	{rGone, "the host has no blob under that hash. It may have been taken back, or its 7 days by the host's stated rule are over. The person asks the sender to share again"},
	{rNoAnswer, "the host did not answer, and the next run tries again"},
	{rHostRefused, "the host did not serve the blob, and the next run tries again"},
	{rOtherBytes, "the host served other bytes than the notice names, and the next run tries again"},
	{rThereOther, "a file of that name is there with other bytes, or is no file. The person moves it away, and the next run tries again"},
	{rUnwritten, "could not be written in the out folder, and the next run tries again"},
}

// end prints the count of each class (R30), and gives the exit.
func (r *reading) end(total int, full, public bool) error {
	e := r.e
	e.p.line("receive: notices from the relay: %d. Packages received: %d. Seen before, and skipped: %d. In the folder already: %d.", total, r.got, r.skipped, r.already)
	if full {
		if !public {
			e.p.line("  The relay's answer holds 1000 notices, the most of one answer. More may wait, and this client does not ask for them.")
		} else {
			e.p.line("  More may wait at the relay than this client asks for. If a package is missing, use another inbox and a new card.")
		}
	}
	n := 0
	for _, c := range r.count {
		n += c
	}
	if n == 0 {
		return nil
	}
	if r.count[rStore]+r.count[rStoreFailed]+r.count[rSize]+r.count[rOversize] > 0 {
		e.p.line("  refused or not fetched:")
	} else {
		e.p.line("  refused or not fetched, and nothing of them is shown:")
	}
	for _, cw := range classWords {
		if k := r.count[cw.c]; k > 0 {
			e.p.line("  %d %s", k, cw.w)
		}
	}
	if r.count[rForm]+r.count[rNotMine]+r.count[rNoOpen]+r.count[rForged]+r.count[rExpired] > 0 {
		e.p.line("  If a refused one should have come from the person's contact, the person asks them by another way to send again. For an expired one, the person checks this machine's clock too.")
	}
	if r.count[rStranger] > 0 {
		e.p.line("  For a key that is not pinned: the person checks their contact's delivery key by another way, and never pins a key from a notice.")
	}
	return fmt.Errorf("%d of %d notices were refused or not fetched", n, total)
}

// writeLinked writes a temporary file in the out folder, then links it to
// its name. A link fails when the name is taken, so no file is written
// over. In a folder with no hard links it writes a new file of that name,
// over no file.
func writeLinked(f string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(f), ".receive-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if hardLink(tmp.Name(), f) == nil {
		return nil
	}
	// The name is taken, or the folder takes no hard link: O_EXCL
	// refuses a name that is taken too.
	return writeNew(f, b)
}

// hardLink is os.Link. A test plays a folder that takes no hard link.
var hardLink = os.Link

// seenWraps reads the ids of seen-wraps. A line goes at its expiration,
// or 8 days after it was added, whichever is first (3.2). The file is
// written again only when a line goes.
func (e *env) seenWraps(ls []string, now time.Time, prune bool) (map[string]bool, error) {
	m := map[string]bool{}
	var keep []string
	for _, l := range ls {
		f := fields(l)
		if len(f) != 3 || !hex64.MatchString(f[0]) {
			continue
		}
		// A time that does not read is 0, which the bounds below drop.
		exp, _ := parseWhole(f[1])
		added, _ := parseWhole(f[2])
		if exp <= now.Unix() || added+8*24*3600 <= now.Unix() {
			continue
		}
		m[f[0]] = true
		keep = append(keep, l)
	}
	if prune && len(keep) != len(ls) {
		if err := writeLines(e.path(seenWraps), keep); err != nil {
			return nil, fmt.Errorf("%s could not be written. Nothing was fetched", e.path(seenWraps))
		}
	}
	return m, nil
}

// shareLine is one line of seen-shares: its number, the hash and the
// time.
type shareLine struct {
	n    int
	hash string
	at   int64
}

// seenShares reads seen-shares by its contact and share id (3.10). It is
// never pruned.
func (e *env) seenShares() (map[string]shareLine, int, error) {
	ls, err := e.readLines(seenShares, "Nothing was fetched")
	if err != nil {
		return nil, 0, err
	}
	m := map[string]shareLine{}
	for i, l := range ls {
		f := fields(l)
		// A name or a share id of another form is held to no form here: it
		// can never meet a pin and a notice, which hold to theirs.
		if len(f) != 4 || !hex64.MatchString(f[2]) {
			continue
		}
		at, ok := parseWhole(f[3])
		if !ok {
			continue
		}
		if _, dup := m[f[0]+" "+f[1]]; !dup {
			m[f[0]+" "+f[1]] = shareLine{n: i + 1, hash: f[2], at: at}
		}
	}
	return m, len(ls), nil
}

// count says a number with the word that goes with it.
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
