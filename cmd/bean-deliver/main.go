// Command bean-deliver moves one sealed bean package through a
// bean-courier host: the package to its blob store, and one encrypted
// notice to its relay. It never runs bean, and it opens no package.
//
// This is lap one of the first cut: the whole path, thin. The refusals
// with their own words, take-back, list and init -plain come in lap two.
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
	"time"
	"unicode"
	"unicode/utf8"
)

const usage = `usage: bean-deliver [-dir <folder>] <command>

  init                                makes the delivery key, with a passphrase
  host                                stores the host's address, sealed
  me -address <age1...> -out <file>   writes your own contact file
  contact add <name> <file>           pins a peer
  send <name> <package> <share id>    uploads a package, and sends one notice
  receive -out <folder>               fetches each new package of a pinned contact

The folder is ~/.bean-deliver unless -dir names another.`

// env is what a command reads from outside: the folder, the output, the
// person at the terminal, the clock and the roots of TLS. main fills it
// for a person. A test fills it with its own answers and roots, and
// nothing else.
type env struct {
	dir    string
	out    io.Writer
	ask    func(prompt string, hidden bool) (string, error)
	now    func() time.Time
	roots  *x509.CertPool // nil: the system's
	factor byte           // 0: writeFactor. A test writes a cheap key.
	p      *printer
}

func main() {
	// N7: a certificate from a file is no root of this client.
	os.Unsetenv("SSL_CERT_FILE")
	os.Unsetenv("SSL_CERT_DIR")
	e := &env{out: os.Stdout, ask: askTerminal, now: time.Now}
	os.Exit(run(e, os.Args[1:]))
}

// errUse is an error of use: exit 2.
type errUse struct{ msg string }

func (e errUse) Error() string { return e.msg }

func useErr(format string, a ...any) error { return errUse{fmt.Sprintf(format, a...)} }

// run runs one command, and gives its exit code: 0 done, 1 failed or
// refused, 2 an error of use.
func run(e *env, args []string) int {
	e.p = &printer{w: e.out}
	fs := flag.NewFlagSet("bean-deliver", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		e.p.line(usage)
		return 2
	}
	e.dir = *dir
	if e.dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			e.p.line("bean-deliver: there is no home folder: name a folder with -dir")
			return 2
		}
		e.dir = filepath.Join(home, ".bean-deliver")
	}
	cmd, rest := fs.Arg(0), fs.Args()[1:]
	var err error
	switch cmd {
	case "init":
		err = cmdInit(e, rest)
	case "host":
		err = cmdHost(e, rest)
	case "me":
		err = cmdMe(e, rest)
	case "contact":
		err = cmdContact(e, rest)
	case "send":
		err = cmdSend(e, rest)
	case "receive":
		err = cmdReceive(e, rest)
	// Lap two: take-back, list, help and init -plain.
	default:
		e.p.line(usage)
		return 2
	}
	if err == nil {
		return 0
	}
	e.p.line("%s: %s", cmd, err)
	var u errUse
	if errors.As(err, &u) {
		return 2
	}
	return 1
}

// printer is the one way out for every line (3.9). Once the host's
// address is open, it replaces the secret wherever it stands.
type printer struct {
	w      io.Writer
	secret string
}

func (p *printer) clean(s string) string {
	if p.secret != "" {
		s = strings.ReplaceAll(s, p.secret, "…")
	}
	return s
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
	fmt.Fprintln(p.w, p.clean(fmt.Sprintf(format, a...)))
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

// ask asks the person through the printer, so that a prompt holds no
// secret either. A prompt is one line: it is shown whole with safe, since
// its callers build it with names in it.
func (e *env) askFor(prompt string, hidden bool) (string, error) {
	s, err := e.ask(e.p.clean(safe(prompt)), hidden)
	if err != nil {
		return "", terminalErr(err)
	}
	return s, nil
}
