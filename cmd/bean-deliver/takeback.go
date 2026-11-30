package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// upload is one line of uploads: hash, share id, contact, the upload's
// key, time.
type upload struct {
	line  string
	hash  string
	share string
	name  string
	key   string
	at    int64
}

// readUploads reads uploads. A line that is not of its form is skipped,
// and stays in the file. A file that is not there is no upload.
func readUploads(e *env, verb string) ([]upload, error) {
	ls, err := e.readLines(uploadsFile, verb)
	if err != nil {
		return nil, err
	}
	var out []upload
	for _, l := range ls {
		f := fields(l)
		if len(f) != 5 || !hex64.MatchString(f[0]) || !shareForm.MatchString(f[1]) || !nameForm.MatchString(f[2]) || !hex64.MatchString(f[3]) || !wholeForm.MatchString(f[4]) {
			continue
		}
		at, _ := parseWhole(f[4])
		out = append(out, upload{line: l, hash: f[0], share: f[1], name: f[2], key: f[3], at: at})
	}
	return out, nil
}

// cmdTakeBack deletes a package of the person's own from the host (3.6),
// with the key of each upload of it on record. Only a later fetch that
// the host answers with 404 ends it, and only then do those lines go.
func cmdTakeBack(e *env, args []string) error {
	if len(args) != 1 {
		return useErr("take-back <sha256>")
	}
	hash := args[0]
	// T1
	if !hex64.MatchString(hash) {
		return useErr("a hash is 64 hex digits in lower case, as send printed it. Nothing was taken back")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	// T2: before any prompt.
	ups, err := readUploads(e, "taken back")
	if err != nil {
		return err
	}
	var mine []upload
	for _, u := range ups {
		if u.hash == hash {
			mine = append(mine, u)
		}
	}
	if len(mine) == 0 {
		return fmt.Errorf("no upload of %s is on record in %s. bean-deliver list shows the uploads that are. Nothing was taken back", hash, e.path(uploadsFile))
	}
	if err := e.needHost("taken back"); err != nil {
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
	l := e.link(a)
	ctx := context.Background()
	// T3: a delete with the key of each upload on record. Each answer is
	// shown, and none ends it.
	for _, u := range mine {
		st, why := l.remove(ctx, hash, u.key, e.now())
		e.p.line("  the delete with the key of the upload at %s: the host answered %s (it said: %s)", stamp(time.Unix(u.at, 0)), answered(st), why)
	}
	// T4, T5, T6
	_, st, ferr := l.fetch(ctx, hash, 1)
	switch {
	case st == 404:
		var drop []string
		for _, u := range mine {
			drop = append(drop, u.line)
		}
		if err := dropLines(e.path(uploadsFile), drop); err != nil {
			return fmt.Errorf("the host answers 404 for %s, but %s could not be written. Its lines stay", hash, e.path(uploadsFile))
		}
		e.p.line("taken back: the host answers 404 for %s", hash)
		e.p.line("  The notice stays on the relay until it expires. Your contact's client then says that the host has no blob under that hash.")
		return nil
	case st == 403:
		return more{fmt.Errorf("NOT taken back: %s. The address on record may not be current: ask the operator for the current one, move the file host away, and run bean-deliver host", ferr), []string{
			"The keys of its uploads stay in " + e.path(uploadsFile) + ".",
		}}
	}
	return more{fmt.Errorf("NOT taken back: the host answers %s for %s", answered(st), hash), []string{
		"The keys of its uploads stay in " + e.path(uploadsFile) + ". Run bean-deliver take-back " + hash + " again later.",
	}}
}

// fields splits a line at each space.
func fields(l string) []string { return strings.Split(l, " ") }
