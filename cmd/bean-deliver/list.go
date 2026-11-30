package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"sort"
	"strings"
	"time"
)

// cmdList shows what the folder holds that is not secret: the kind of
// key, the host's name, each contact, each upload with its time left, the
// shares seen, and the build's commit (3.3). It asks nothing, needs no
// terminal and dials nothing. It reads the clear lines only: they are
// shown in their form, or as a line that does not read.
func cmdList(e *env, args []string) error {
	if len(args) != 0 {
		return useErr("list takes no argument")
	}
	e.p.line("list: the client's folder %s", e.dir)
	if _, err := e.keyString(); err != nil {
		e.p.line("  key: %s", err)
	} else if e.plain {
		e.p.line("  key: with no passphrase, in %s. An assistant may run send, receive and take-back.", plainFile)
	} else {
		e.p.line("  key: with a passphrase, in %s. send, receive and take-back ask for it at a terminal.", keyFile)
	}
	if pk, err := e.readPub(); err == nil {
		e.p.line("  its public half: %s, whose first 16 digits are %s", pk, pk[:16])
	}
	if h := hostName(e); h != "" {
		e.p.line("  host: %s", h)
	} else if _, err := os.Lstat(e.path(hostFile)); err == nil {
		e.p.line("  host: the file %s does not read", e.path(hostFile))
	} else {
		e.p.line("  host: none on record. The person runs bean-deliver host.")
	}

	names, err := e.pinNames()
	if err != nil {
		e.p.line("  contacts: %s", err)
	}
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	if len(sorted) == 0 {
		e.p.line("  contacts: none pinned")
	}
	for _, n := range sorted {
		clear, _, err := twoLines(e.path(contactsDir, n))
		f := fields(clear)
		if err != nil || len(f) != 2 || !hex64.MatchString(f[0]) || !ageForm.MatchString(f[1]) {
			e.p.line("  contact %s: the file does not read", n)
			continue
		}
		e.p.line("  contact %s: delivery key %s, address %s", n, f[0], f[1])
	}

	now := e.now()
	ups, err := readUploads(e, "shown")
	if err != nil {
		e.p.line("  uploads: %s", err)
	} else if len(ups) == 0 {
		e.p.line("  uploads: none on record")
	}
	for _, u := range ups {
		e.p.line("  upload %s: share %s, to %s, at %s. %s", u.hash, u.share, u.name, stamp(time.Unix(u.at, 0)), left(time.Unix(u.at, 0).Add(keep), now))
	}

	ls, err := e.readLines(seenShares, "shown")
	if err != nil {
		e.p.line("  shares seen: %s", err)
	} else if len(ls) == 0 {
		e.p.line("  shares seen: none")
	}
	for i, l := range ls {
		f := fields(l)
		at, ok := int64(0), false
		if len(f) == 4 {
			at, ok = parseWhole(f[3])
		}
		if !ok || !nameForm.MatchString(f[0]) || !shareForm.MatchString(f[1]) || !hex64.MatchString(f[2]) {
			e.p.line("  share seen, line %d: does not read", i+1)
			continue
		}
		e.p.line("  share seen, line %d: %s, from %s, as %s.bean, at %s", i+1, f[1], f[0], f[2], stamp(time.Unix(at, 0)))
	}
	e.p.line("  build: %s", commit())
	e.p.line("  The clear lines of host and of each contact are not checked here. send and receive read the sealed lines.")
	return nil
}

// left says the time left of an upload, by the host's 7 days.
func left(death, now time.Time) string {
	d := death.Sub(now)
	if d <= 0 {
		return "Its 7 days are over"
	}
	return fmt.Sprintf("The host says it deletes it in about %d hours", int(d.Hours()+0.5))
}

// commit is the build's commit, from the stamp of a build in a clone.
func commit() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "commit not known"
	}
	var rev, changed string
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			changed = s.Value
		}
	}
	if rev == "" {
		return "commit not known"
	}
	if changed == "true" {
		return "commit " + rev + ", with changes in the tree"
	}
	return "commit " + rev
}

// cmdHelp prints the rules for an assistant (section 5 of the scope). A
// peer's assistant has read no other document.
func cmdHelp(e *env, args []string) error {
	if len(args) != 0 {
		return useErr("help takes no argument")
	}
	for _, l := range strings.Split(help, "\n") {
		e.p.line("%s", l)
	}
	return nil
}

const help = `bean-deliver moves one sealed package of bean through a host, and one notice of it.
It never runs bean, and it opens no package.

The rules for an assistant:
- Never ask for, type or keep a passphrase, the host's address or a delivery key.
- With a key that has a passphrase, run list and me. The person runs the rest.
  Each of those asks at a terminal, so this is held by more than a rule.
- With a key with no passphrase, also run send, receive and take-back.
  list says which kind of key the folder holds.
- The person runs init, host and contact add, with either kind of key.
- Never choose a key with no passphrase for the person. That choice is theirs.
- Do not run the bean check-bundle line that receive prints. The person runs it.
- bean's own rules stand: never pass -key to bean, and never run bean share.
- Never read the files of the client's folder. list shows what you may see.

The steps for one package:
- The sender runs bean share -for <the peer's address> -out <file>.
  It prints a line share record <id>.
- Then: bean-deliver send <name> <file> <id>.
  The sender tells the peer the share id by another way than the host.
- The reader runs bean-deliver receive -out <folder>, then the printed check.
- Each outcome is one line that starts with a fixed word: sent, received, taken back, or the command's name.
- Exit 0: done. Exit 1: failed or refused. Exit 2: an error of use.`
