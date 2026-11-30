package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// cmdReceive fetches each new package of a pinned contact (3.5).
//
// The name of the out folder is safe to copy (R1), before any prompt.
//
// Lap two holds each row of 3.5 with its test: the words for a 403, a refused AUTH and a close (R3, R5,
// R6), an answer of 1000 (R8), a count for each class of refusal (R30),
// the list of shares seen before (R22), the line before the first fetch
// (R23), and the check for a file before the fetch (R28). Lap one
// refuses what does not hold, and gives one count for all. A torn line of
// seen-wraps stops it before the prompt.
func cmdReceive(e *env, args []string) error {
	fs := flag.NewFlagSet("receive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flagOut := fs.String("out", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *flagOut == "" {
		return useErr("receive -out <folder>")
	}
	// R1: the name goes into the command that the person pastes. The
	// name as given and the name cleaned both hold to the rule, and the
	// cleaned one is used from here on.
	out := filepath.Clean(*flagOut)
	if !outForm.MatchString(*flagOut) || !outForm.MatchString(out) {
		return useErr("name the out folder with letters, digits and . _ / + @ - only, and not with - first, so that the printed command is safe to copy. Or go into the folder, and name it as a dot. Nothing was fetched")
	}
	if fi, err := os.Stat(out); err != nil || !fi.IsDir() {
		return useErr("%s is not a folder. Nothing was fetched", out)
	}
	if err := e.needKey(); err != nil {
		return err
	}
	// Before the prompt, and before the relay is dialed.
	seen, err := seenIDs(e)
	if err != nil {
		return err
	}
	if err := e.needHost("fetched"); err != nil {
		return err
	}
	sk, pk, err := e.openKey(e.passPrompt(hostName(e)))
	if err != nil {
		return err
	}
	a, err := openHost(e, sk, pk)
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
	c := newClient(e.roots)
	ctx := context.Background()
	raws, err := fetchWraps(ctx, c, a.relay(), sk, pk, now)
	if err != nil {
		return fmt.Errorf("%s. Nothing was fetched", err)
	}
	var got, skipped, refused int
	for _, raw := range raws {
		o, err := openWrap(raw, sk, pk, now.Unix())
		if err != nil {
			refused++
			continue
		}
		if seen[o.id] {
			skipped++
			continue
		}
		// R19: only a pinned key causes a fetch.
		p, ok := byKey[o.sender]
		if !ok {
			refused++
			continue
		}
		f, err := e.take(ctx, c, a, o, p.name, out)
		if err != nil {
			refused++
			continue
		}
		got++
		e.p.line("received %s", f)
		e.p.line("  %d bytes from %s, SHA-256 %s, from the key pinned as %s", o.n.size, a.shown(), o.n.sha256, p.name)
		e.p.line("  The notice names a share whose id starts %s. That shows only what the key pinned as %s named.", o.n.share[7:19], p.name)
		e.p.line("  Run this at your own terminal. An assistant does not run it for you.")
		e.p.line(`  bean check-bundle -key <your key file> -signer "%s" -share <the share id from the sender> "%s"`, p.words, f)
	}
	e.p.line("receive: notices from the relay: %d. Packages received: %d. Seen before, and skipped: %d. Refused or not fetched, and nothing of them is shown: %d.", len(raws), got, skipped, refused)
	return nil
}

// outForm is trial 1's rule for the name of the out folder (R1).
var outForm = regexp.MustCompile(`^[A-Za-z0-9._/+@][A-Za-z0-9._/+@-]*$`)

// take fetches one package by its hash, checks its size and hash, and
// writes it as a new file over no file. Only then does the wrap go on
// seen-wraps, and the share on seen-shares.
func (e *env) take(ctx context.Context, c *http.Client, a address, o opened, from, out string) (string, error) {
	b, _, err := fetch(ctx, c, a, o.n.sha256, o.n.size)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	if int64(len(b)) != o.n.size || hex.EncodeToString(sum[:]) != o.n.sha256 {
		return "", errForm
	}
	f := filepath.Join(out, o.n.sha256+".bean")
	if err := writeLinked(f, b); err != nil {
		return "", err
	}
	now := e.now().Unix()
	if err := appendLine(e.path(seenWraps), fmt.Sprintf("%s %d %d", o.id, o.exp, now)); err != nil {
		return "", err
	}
	if err := appendLine(e.path(seenShares), fmt.Sprintf("%s %s %s %d", from, o.n.share, o.n.sha256, now)); err != nil {
		return "", err
	}
	return f, nil
}

// writeLinked writes a temporary file in the out folder, then links it to
// its name. A link fails when the name is taken, so no file is written
// over.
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
	return os.Link(tmp.Name(), f)
}

// seenIDs reads the ids of seen-wraps. A file that is not there is an
// empty list. A file that does not read as whole lines is refused, not
// guessed at: the next line would join a torn one.
func seenIDs(e *env) (map[string]bool, error) {
	m := map[string]bool{}
	ls, err := lines(e.path(seenWraps), 16<<20)
	switch {
	case os.IsNotExist(err):
		return m, nil
	case errors.Is(err, errNoEnd):
		return nil, fmt.Errorf("%s does not read as whole lines: its last line has no end. Remove that last line. Nothing was fetched", e.path(seenWraps))
	case err != nil:
		return nil, fmt.Errorf("%s could not be read. Nothing was fetched", e.path(seenWraps))
	}
	for _, l := range ls {
		if id, _, ok := strings.Cut(l, " "); ok {
			m[id] = true
		}
	}
	return m, nil
}
