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
	n     int // its line in uploads
	line  string
	hash  string
	share string
	name  string
	key   string
	at    int64
}

// readUploads reads uploads. A line that is not of its form stays in the
// file, and its number is given: it may hold a key. A file that is not
// there is no upload. A torn file stops the command, before any prompt.
func readUploads(e *env, then string) (ups []upload, bad []int, err error) {
	ls, err := e.readLines(uploadsFile, then)
	if err != nil {
		return nil, nil, err
	}
	for i, l := range ls {
		f := fields(l)
		if len(f) != 5 || !hex64.MatchString(f[0]) || !shareForm.MatchString(f[1]) || !nameForm.MatchString(f[2]) || !hex64.MatchString(f[3]) || !wholeForm.MatchString(f[4]) {
			bad = append(bad, i+1)
			continue
		}
		at, _ := parseWhole(f[4])
		ups = append(ups, upload{n: i + 1, line: l, hash: f[0], share: f[1], name: f[2], key: f[3], at: at})
	}
	return ups, bad, nil
}

// badLines says which lines of uploads do not read, since one may hold a
// key that no command can use.
func (e *env) badLines(bad []int) []string {
	if len(bad) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("Lines %s of %s do not read. One may hold the key of an upload, which no command can use. The person looks at them.", joinInts(bad), e.path(uploadsFile))}
}

func joinInts(ns []int) string {
	var s []string
	for _, n := range ns {
		s = append(s, fmt.Sprint(n))
	}
	return strings.Join(s, ", ")
}

// takeBackLine is the command that takes a package back, with the folder
// when it was named. A name that is not safe to copy is not printed: a
// line says to put it first (3.3).
func (e *env) takeBackLine(hash string) []string {
	if !e.named {
		return []string{"bean-deliver take-back " + hash}
	}
	if outForm.MatchString(e.dir) {
		return []string{"bean-deliver -dir " + e.dir + " take-back " + hash}
	}
	return []string{"bean-deliver take-back " + hash, "The person puts -dir and the client's folder before take-back, as they named it for this command."}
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
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	// T2: before any prompt.
	ups, bad, err := readUploads(e, "Nothing was taken back")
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
		return more{fmt.Errorf("no upload of %s is on record in %s. bean-deliver list shows the uploads that are. Nothing was taken back", hash, e.path(uploadsFile)), e.badLines(bad)}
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
	// They are printed under the line of the outcome, which comes first.
	var answers []string
	for _, u := range mine {
		st, why := l.remove(ctx, hash, u.key, e.now())
		a := fmt.Sprintf("the delete with the key of line %d of uploads, at %s, to %s, a share whose id starts %s: the host answered %s", u.n, stamp(time.Unix(u.at, 0)), u.name, u.share[7:19], answered(st))
		if st != 200 {
			a += " (" + said(why) + ")"
		}
		answers = append(answers, a)
	}
	// T4, T5, T6
	// Only the status is used: one byte and the one more of the cap are
	// read. The bound fails no test alone, as the read caps do.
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
		for _, l := range answers {
			e.p.line("  %s", l)
		}
		e.p.line("  The notice stays on the relay until it expires. Your contact's client then says that the host has no blob under that hash.")
		for _, l := range e.badLines(bad) {
			e.p.line("  %s", l)
		}
		return nil
	case st == 403:
		return more{fmt.Errorf("NOT taken back: %s. The address on record may not be current. The person asks the operator for the current one, moves the file host away, and runs bean-deliver host at their own terminal", ferr), concat(answers, []string{
			"The keys of its uploads stay in " + e.path(uploadsFile) + ".",
		}, e.badLines(bad))}
	}
	return more{fmt.Errorf("NOT taken back: the host answers %s for %s", answered(st), hash), concat(answers, []string{
		"The keys of its uploads stay in " + e.path(uploadsFile) + ". This tries again, later:",
	}, e.takeBackLine(hash), e.badLines(bad))}
}

// fields splits a line at each space.
func fields(l string) []string { return strings.Split(l, " ") }

func concat(ls ...[]string) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l...)
	}
	return out
}
