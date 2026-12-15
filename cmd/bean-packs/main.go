// Command bean-packs finds public announcements of bean packs, and
// fetches the packs that a person names. It holds no key and signs
// nothing. It never runs bean, and it reads no log.
//
// The design is bean's scope of public pack discovery (DECISIONS 369 of
// bean, and 22 of this repository). The printer, safe, errUse and more
// are copied from cmd/bean-deliver/main.go.
package main

import (
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const usage = `usage: bean-packs [-dir <folder>] <command>

  browse                asks each relay for pack announcements from any key
  find [-file <path>] [-keep <event-id>]
                        shows signed announcements by recorded keys and can save one
  fetch <sha256>...     fetches the named packs from the hosts of your file of choices
  list                  shows the choices as the tool reads them, and the packs; dials nothing
  help                  the rules for an assistant, the form of the file of choices, and a first run

-dir names the folder, and goes before the command. The folder is
~/.bean-packs without it.`

// env is what a command reads from outside: the folder, the output and
// the roots of TLS. main fills it for a person. A test fills it with its
// own roots and shorter times, and nothing else.
type env struct {
	dir   string
	out   io.Writer
	roots *x509.CertPool // nil: the system's
	wait  *timeouts      // nil: standard. A test waits less.
	p     *printer
}

func main() {
	os.Exit(run(&env{out: os.Stdout}, os.Args[1:]))
}

// errUse is an error of use: exit 2.
type errUse struct{ msg string }

func (e errUse) Error() string { return e.msg }

func useErr(format string, a ...any) error { return errUse{fmt.Sprintf(format, a...)} }

// more is a failure with lines that follow its first.
type more struct {
	error
	lines []string
}

func (m more) Unwrap() error { return m.error }

// run runs one command, and gives its exit code: 0 done, 1 failed or
// refused, 2 an error of use.
func run(e *env, args []string) int {
	// A certificate from a file is no root of this tool. Go reads the two
	// variables at the first dial, which comes after this.
	os.Unsetenv("SSL_CERT_FILE")
	os.Unsetenv("SSL_CERT_DIR")
	e.p = &printer{w: e.out}
	fs := flag.NewFlagSet("bean-packs", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		e.p.line(usage)
		return 2
	}
	// help needs no folder: an assistant with no home folder reads it too.
	if fs.Arg(0) == "help" {
		if err := cmdHelp(e, fs.Args()[1:]); err != nil {
			e.p.line("help: %s", err)
			return 2
		}
		return 0
	}
	if named(fs, "dir") && *dir == "" {
		e.p.line("%s: -dir names no folder. Name one, or leave -dir out for ~/.bean-packs", fs.Arg(0))
		return 2
	}
	e.dir = *dir
	if e.dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			e.p.line("%s: there is no home folder: name a folder with -dir, before the command", fs.Arg(0))
			return 2
		}
		e.dir = filepath.Join(home, ".bean-packs")
	}
	cmd, rest := fs.Arg(0), fs.Args()[1:]
	// A path of the person's own is printed whole. So it never holds the
	// name of bean's flag either (scope 3.6).
	if flagIn(e.dir) {
		e.p.line("%s: the folder's name holds the name of a flag of bean. Name another folder with -dir. Nothing was done", cmd)
		return 2
	}
	for _, a := range rest {
		if a == "-dir" || a == "--dir" || strings.HasPrefix(a, "-dir=") || strings.HasPrefix(a, "--dir=") {
			e.p.line("%s: -dir goes before the command: bean-packs -dir <folder> %s ...", cmd, cmd)
			return 2
		}
	}
	var err error
	switch cmd {
	case "browse":
		err = cmdBrowse(e, rest)
	case "find":
		err = cmdFind(e, rest)
	case "fetch":
		err = cmdFetch(e, rest)
	case "list":
		err = cmdList(e, rest)
	default:
		e.p.line(usage)
		return 2
	}
	if err == nil {
		return 0
	}
	e.p.line("%s: %s", cmd, err)
	var m more
	if errors.As(err, &m) {
		for _, l := range m.lines {
			e.p.line("  %s", l)
		}
	}
	var u errUse
	if errors.As(err, &u) {
		return 2
	}
	return 1
}

// printer is the one way out for every line. Only help may name bean's
// flag for a pack with no record, in its rules. Any other line that holds
// it is not shown: a person's own path, a name of a file, an address.
type printer struct {
	w    io.Writer
	help bool
}

// line prints one line. The format is the program's own. Each argument
// that is a string or an error is shown with safe, so that a name of a
// file or a folder brings no escape and no new line to the terminal.
func (p *printer) line(format string, a ...any) {
	for i, x := range a {
		switch v := x.(type) {
		case string:
			a[i] = safe(v)
		case error:
			a[i] = safe(v.Error())
		}
	}
	s := fmt.Sprintf(format, a...)
	if !p.help && flagIn(s) {
		s = "(a line is not shown: it holds the name of a flag of bean, which only the person passes)"
	}
	fmt.Fprintln(p.w, s)
}

// safe replaces each rune that is not printable with ?: a control byte, a
// new line, a format rune such as U+202E, and a byte that is no UTF-8.
func safe(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if (r == utf8.RuneError && n == 1) || !unicode.IsPrint(r) {
			b.WriteByte('?')
		} else {
			b.WriteString(s[:n])
		}
		s = s[n:]
	}
	return b.String()
}

// quoted shows a text that is not the tool's own: a key's title, a
// host's words, a relay's reason. It is at most 120 characters, each one
// that is not printable ASCII is ?, and a quotation mark and a backslash
// each have a backslash before them. So it cannot end its own quotation.
// It is new: the client's asciiCut drops a character, which joins words.
// A text that holds the name of bean's flag -accept-pack or -unknown-pack
// is not shown.
func quoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	n := 0
	for len(s) > 0 && n < maxShown {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		n++
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		default:
			b.WriteByte('?')
		}
	}
	b.WriteByte('"')
	if len(s) > 0 {
		b.WriteString(" (cut at 120 characters)")
	}
	// No text of a signer, a host or a relay brings bean's flags for a
	// pack with no record before an assistant (scope 3.6, decision 8).
	if flagIn(b.String()) {
		return withheld
	}
	return b.String()
}

// named says whether a flag was given, also with an empty value.
func named(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// flagIn says whether a text holds the name of one of bean's two flags
// for a pack with no record, -accept-pack and -unknown-pack, in any case.
// -unknown-pack takes any file with no digest, so it is no less a risk.
func flagIn(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "accept-pack") || strings.Contains(s, "unknown-pack")
}

const (
	maxShown = 120
	withheld = "(not shown: it holds the name of a flag of bean, which only the person passes)"
)
