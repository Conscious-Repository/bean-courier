package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// upload is one line of uploads: hash, share id, contact, the upload's
// key, time, and the host that send was about to dial (DECISIONS 24). A
// line of a build before v0.1.2 has five fields, and names no host.
type upload struct {
	n     int // its line in uploads
	line  string
	hash  string
	share string
	name  string
	key   string
	at    int64
	host  string // https://<name>[:port], or empty: the line names none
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
		if len(f) != 5 && len(f) != 6 || !hex64.MatchString(f[0]) || !shareForm.MatchString(f[1]) || !nameForm.MatchString(f[2]) || !hex64.MatchString(f[3]) || !wholeForm.MatchString(f[4]) {
			bad = append(bad, i+1)
			continue
		}
		// A sixth field has the form of the clear line of the host file.
		// Else the line does not read, and gets no request.
		host := ""
		if len(f) == 6 {
			if host = f[5]; !baseForm.MatchString(host) {
				bad = append(bad, i+1)
				continue
			}
		}
		at, _ := parseWhole(f[4])
		ups = append(ups, upload{n: i + 1, line: l, hash: f[0], share: f[1], name: f[2], key: f[3], at: at, host: host})
	}
	return ups, bad, nil
}

// badLines says which lines of uploads do not read, since one may hold a
// key that no command can use.
func (e *env) badLines(bad []int) []string {
	if len(bad) == 0 {
		return nil
	}
	form := " A line has five fields, or six: the sixth is its host, as https:// and a name, with no path."
	if len(bad) == 1 {
		return []string{fmt.Sprintf("Line %d of %s does not read. It may hold the key of an upload, which no command can use. The person looks at it.%s", bad[0], e.path(uploadsFile), form)}
	}
	return []string{fmt.Sprintf("Lines %s of %s do not read. One may hold the key of an upload, which no command can use. The person looks at them.%s", joinInts(bad), e.path(uploadsFile), form)}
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

// split sorts the lines of one hash by the host that each names: the
// host on record, another host, or none. Only a line of the first kind
// gets a request (DECISIONS 24). A line that names no host is none, also
// if the host on record were empty.
func split(mine []upload, base string) (here, there, none []upload) {
	for _, u := range mine {
		switch u.host {
		case "":
			none = append(none, u)
		case base:
			here = append(here, u)
		default:
			there = append(there, u)
		}
	}
	return here, there, none
}

// lineRef names lines of uploads by their numbers: Line 3, or Lines 3, 5.
func lineRef(us []upload) string {
	var ns []int
	for _, u := range us {
		ns = append(ns, u.n)
	}
	if len(ns) == 1 {
		return "Line " + joinInts(ns)
	}
	return "Lines " + joinInts(ns)
}

func lower(s string) string { return strings.ToLower(s[:1]) + s[1:] }

// kept is the first line of the outcome when a line that got no request
// stays: what the lines of the hash name.
func (e *env) kept(hash string, n int, there, none []upload) string {
	if n == 1 {
		u, what := none, "no host"
		if len(there) == 1 {
			u, what = there, "another host"
		}
		return fmt.Sprintf("NOT taken back: line %d of %s names %s", u[0].n, e.path(uploadsFile), what)
	}
	names := func(k int) string {
		if k == 1 {
			return "names"
		}
		return "name"
	}
	head := "NOT taken back: "
	if len(there) > 0 {
		head += fmt.Sprintf("%d of %d uploads of %s %s another host", len(there), n, hash, names(len(there)))
		if len(none) > 0 {
			head += fmt.Sprintf(", and %d %s no host", len(none), names(len(none)))
		}
		return head
	}
	return head + fmt.Sprintf("%d of %d uploads of %s %s no host", len(none), n, hash, names(len(none)))
}

// stays is what the outcome says of the lines that got no request. Each
// line that names another host is named with it, and has its own steps.
// For a line that names no host, no host is printed: the client knows
// none, and guesses none.
func (e *env) stays(there, none []upload) []string {
	var out []string
	for _, u := range there {
		ref := fmt.Sprintf("line %d", u.n)
		out = append(out,
			fmt.Sprintf("%s of %s names %s. No delete was sent for it, and its key stays.", ref, e.path(uploadsFile), u.host),
			"If a folder that the person keeps for that host has this upload on record, they run take-back there.",
			"Else they move "+e.path(hostFile)+" away under another name, and put that host's file back in its place.",
			"With no such file, or after a new secret there, they store its current address with bean-deliver host.",
			"Then they run take-back again. They move that file away under a name that is not yet used, and put this folder's host file back.",
			"They run no other command of the client meanwhile.",
			"If that server only has a new name, the person changes the end of "+ref+" by hand. So too if its port is written in one place and not in the other.",
			"To give the line up, the person removes "+ref+" by hand. Its key is then lost, and nothing takes that upload back.",
		)
	}
	if len(none) > 0 {
		ref, which := lower(lineRef(none)), "which names no host, and its key stays"
		if len(none) > 1 {
			which = "which name no host, and their keys stay"
		}
		out = append(out, "This build sends a delete only to the host that a line names, and it guesses none. No delete was sent for "+ref+", "+which+".")
		// The 7 days count as list counts them: from the latest of the
		// lines of this hash that name no host.
		var last int64
		for _, u := range none {
			last = max(last, u.at)
		}
		end, ends := time.Unix(last, 0).Add(keep), "end"
		if !end.After(e.now()) {
			ends = "ended"
		}
		for _, u := range none {
			from := ""
			if u.at != last {
				from = ", counted from the latest upload of this hash with no host"
			}
			out = append(out, fmt.Sprintf("Line %d is of %s. Its 7 days by the host's stated rule %s about %s%s.", u.n, stamp(time.Unix(u.at, 0)), ends, stamp(end), from))
		}
		if len(none) > 1 {
			ref = "such a line"
		}
		out = append(out,
			"The person who knows where "+ref+" was sent adds that host to the end of the line, after one space.",
			"A host is written as the first line of its host file is: https:// and a name. It has no path, and no /… at its end.",
			"The host on record now may not be that host: the host of a folder can change. Then they run take-back again.",
			"Or the build before this one, v0.1.1, takes it back, with that host on record.",
			"Or the person removes "+ref+" by hand. Its key is then lost. Before its 7 days are over, nothing then takes that upload back.",
		)
	}
	out = append(out, "The person runs no command of the client during an edit of uploads. After each edit they run take-back again: the numbers of the lines change.")
	if len(none) > 0 {
		out = append(out, "An assistant does not make that edit, does not say which host to write, and does not run another build.")
	}
	return out
}

// cmdTakeBack deletes a package of the person's own from the host (3.6),
// with the key of each upload of it on record that names that host. Only
// a later fetch that the host answers with 404 ends it, and only then do
// the lines that got a request go. A line that names another host, or
// none, gets no request and stays (DECISIONS 24).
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
	// Before the prompt, by the clear line of the host file: with no line
	// that names that host, nothing is asked and nothing is sent.
	here, there, none := split(mine, hostBase(e))
	// refused is the outcome when a line that got no request stays.
	refused := func(first ...string) error {
		return more{errors.New(e.kept(hash, len(mine), there, none)), concat(first, e.stays(there, none), e.badLines(bad))}
	}
	if len(here) == 0 {
		return refused()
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
	// The host file can change while the prompt waits. A delete goes only
	// for a line that names the address that is dialed. This fails no
	// test alone unless the file changes at the prompt, which one does.
	if here, there, none = split(mine, a.base); len(here) == 0 {
		return refused()
	}
	all := len(here) == len(mine)
	l := e.link(a)
	ctx := context.Background()
	// T3: a delete with the key of each upload on record at this host.
	// Each answer is shown, and none ends it.
	// They are printed under the line of the outcome, which comes first.
	var answers []string
	for _, u := range here {
		st, why := l.remove(ctx, hash, u.key, e.now())
		a := fmt.Sprintf("the delete with the key of line %d of uploads, at %s, to %s, a share or reply whose id starts %s: the host answered %s", u.n, stamp(time.Unix(u.at, 0)), u.name, u.share[7:19], answered(st))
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
		// Only the lines that got a request go.
		var drop []string
		for _, u := range here {
			drop = append(drop, u.line)
		}
		if err := dropLines(e.path(uploadsFile), drop); err != nil {
			return fmt.Errorf("the host answers 404 for %s, but %s could not be written. Its lines stay", hash, e.path(uploadsFile))
		}
		// The lines after one that went moved up. What follows names each
		// line that stays by its number in the file as it is now: the
		// person may remove a line by that number.
		now := func(n int) int {
			k := n
			for _, u := range here {
				if u.n < n {
					k--
				}
			}
			return k
		}
		for i := range there {
			there[i].n = now(there[i].n)
		}
		for i := range none {
			none[i].n = now(none[i].n)
		}
		for i := range bad {
			bad[i] = now(bad[i])
		}
		if !all {
			// "taken back" stands only when every line of the hash that
			// reads is gone.
			// The numbers of the lines that went are of the file as it was.
			gone := lineRef(here) + " of " + e.path(uploadsFile) + ", as it was, got its request, and is gone."
			if len(here) > 1 {
				gone = lineRef(here) + " of " + e.path(uploadsFile) + ", as it was, got their requests, and are gone."
			}
			return refused(concat([]string{a.shown() + " answers 404 for " + hash + ". " + gone}, answers, []string{"Each number of a line below is of " + e.path(uploadsFile) + " as it is now."})...)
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
	case !all:
		// Some line got no request: no hint to try the same command
		// again as it is, and no advice to move the host file away.
		head := fmt.Errorf("NOT taken back: the host answers %s for %s", answered(st), hash)
		if st == 403 {
			head = fmt.Errorf("NOT taken back: %s. The address on record may not be current", ferr)
		}
		return more{head, concat(answers, []string{
			"The keys of its uploads stay in " + e.path(uploadsFile) + ".",
		}, e.stays(there, none), e.badLines(bad))}
	case st == 403:
		return more{fmt.Errorf("NOT taken back: %s. The address on record may not be current. The person asks the operator for the current one, moves the file host away under another name, and runs bean-deliver host at their own terminal", ferr), concat(answers, []string{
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
