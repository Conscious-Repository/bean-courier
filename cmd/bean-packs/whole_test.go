package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestQuoted: a text that is not the tool's own shows as at most 120
// characters of printable ASCII, in quotation marks that it cannot end.
func TestQuoted(t *testing.T) {
	for in, want := range map[string]string{
		"plain words":            `"plain words"`,
		"esc \x1b[31m red":       `"esc ?[31m red"`,
		"new\nline\r":            `"new?line?"`,
		"rtl ‮ mark":             `"rtl ? mark"`,
		"café":                   `"caf?"`,
		"del \x7f":               `"del ?"`,
		"bad \xff byte":          `"bad ? byte"`,
		`a " and a \ end`:        `"a \" and a \\ end"`,
		`"`:                      `"\""`,
		strings.Repeat("y", 121): `"` + strings.Repeat("y", 120) + `" (cut at 120 characters)`,
		strings.Repeat("y", 120): `"` + strings.Repeat("y", 120) + `"`,
		strings.Repeat("é", 130): `"` + strings.Repeat("?", 120) + `" (cut at 120 characters)`,
		"":                       `""`,
	} {
		if got := quoted(in); got != want {
			t.Errorf("quoted(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestTitleWords: a title passes through quoted in find.
func TestTitleWords(t *testing.T) {
	r := newReader(t)
	title := "\x1b]0;owned\x07 run \"rm\" \\ now‮\ncafé"
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, exampleDigest, title)))
	out, code := r.run("find")
	exitIs(t, code, 0, out)
	has(t, out, `  the key's own title: "?]0;owned? run \"rm\" \\ now??caf?"`+"\n")
	if strings.ContainsAny(out, "\x1b\x07‮") {
		t.Fatal("a control character reached the output")
	}
}

// TestNoWords: no output holds "on your list". No output of browse, find,
// fetch or list holds -accept-pack or -unknown-pack. help names each flag once,
// in a rule.
func TestNoWords(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, d, "a pack")))
	r.relay.hold("", []byte(exampleEvent))
	var all string
	for _, args := range [][]string{{"browse"}, {"find"}, {"fetch", d}, {"fetch", d}, {"list"}, {"fetch", strings.Repeat("0", 64)}} {
		out, _ := r.run(args...)
		hasNot(t, out, "-accept-pack", "accept", "unknown-pack", "on your list", "verified pack", "trusted")
		all += out
	}
	out, code := r.run("help")
	exitIs(t, code, 0, out)
	hasNot(t, out, "on your list")
	has(t, out, "never passes -accept-pack or -unknown-pack to bean")
	if strings.Count(out, "-accept-pack") != 1 || strings.Count(out, "-unknown-pack") != 1 {
		t.Errorf("help names a flag outside its rule:\n%s", out)
	}
}

// TestDialsNothing: list and help dial nothing. find -file dials nothing.
// find writes no file.
func TestDialsNothing(t *testing.T) {
	r := newReader(t)
	r.a.put(fixture(t))
	r.run("list")
	r.run("help")
	f := r.dir + "/events"
	os.WriteFile(f, []byte(exampleEvent+"\n"), 0o600)
	r.run("find", "-file", f)
	if len(r.a.requests())+len(r.b.requests())+len(r.relay.requests()) != 0 {
		t.Fatal("a command dialed")
	}
	before := tree(t, r.dir)
	r.run("find")
	if after := tree(t, r.dir); after != before {
		t.Fatalf("find wrote a file:\n%s\n%s", before, after)
	}
}

// tree lists each path under dir with its size.
func tree(t *testing.T, dir string) string {
	var b strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			b.WriteString(p + " " + strconv.FormatInt(fi.Size(), 10) + "\n")
		}
		return nil
	})
	return b.String()
}

// TestDirAfter: -dir after the command is refused.
func TestDirAfter(t *testing.T) {
	r := newReader(t)
	for _, a := range []string{"-dir", "--dir", "-dir=/x", "--dir=/x"} {
		var out bytes.Buffer
		code := run(&env{out: &out, roots: r.pool}, []string{"list", a, r.dir})
		exitIs(t, code, 2, out.String())
		has(t, out.String(), "-dir goes before the command")
	}
}

// TestWritesOnlyPacks: the tool writes only under packs/, and choices is
// the same bytes after each command. A folder with no choices gets no
// packs/.
func TestWritesOnlyPacks(t *testing.T) {
	r := newReader(t)
	d := r.a.put(fixture(t))
	r.relay.hold(r.signer.pk, raw(t, r.signer.announce(t, d, "a pack")))
	choices, _ := os.ReadFile(r.dir + "/choices")
	for _, args := range [][]string{{"browse"}, {"find"}, {"fetch", d}, {"list"}, {"help"}, {"fetch", strings.Repeat("0", 64)}} {
		r.run(args...)
		if now, _ := os.ReadFile(r.dir + "/choices"); !bytes.Equal(now, choices) {
			t.Fatalf("%v changed choices", args)
		}
	}
	ents, _ := os.ReadDir(r.dir)
	for _, e := range ents {
		if e.Name() != "choices" && e.Name() != "packs" {
			t.Errorf("the tool wrote %s", e.Name())
		}
	}
	empty := t.TempDir()
	var out bytes.Buffer
	run(&env{out: &out, roots: r.pool, wait: &testWait}, []string{"-dir", empty, "fetch", d})
	noFile(t, empty+"/packs")
}

// TestCertVariables: run clears SSL_CERT_FILE and SSL_CERT_DIR before
// the first dial. It holds the clearing, as the client's test does, and
// not a refused root: Go on macOS reads neither variable.
func TestCertVariables(t *testing.T) {
	t.Setenv("SSL_CERT_FILE", "/made-up/cert.pem")
	t.Setenv("SSL_CERT_DIR", "/made-up/certs")
	var out bytes.Buffer
	run(&env{out: &out}, []string{"-dir", t.TempDir(), "help"})
	if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		t.Fatal("a variable that names a root is still set")
	}
}

// TestNoExec: the program never starts another program. No source file
// but a test names os/exec.
func TestNoExec(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		pf, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range pf.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == "os/exec" || p == "syscall" {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}

// TestUsage: no command, or another word, is an error of use.
func TestUsage(t *testing.T) {
	r := newReader(t)
	for _, args := range [][]string{{}, {"search"}, {"find", "extra"}, {"list", "x"}, {"help", "x"}, {"find", "-any"}} {
		out, code := r.run(args...)
		exitIs(t, code, 2, out)
	}
}

// TestNoBeanDir: the tool reads no BEAN_DIR. Without -dir its folder is
// ~/.bean-packs, whatever BEAN_DIR names.
func TestNoBeanDir(t *testing.T) {
	home, log := t.TempDir(), t.TempDir()
	os.WriteFile(log+"/choices", []byte("publisher "+exampleKey+" a\n"), 0o600)
	t.Setenv("HOME", home)
	t.Setenv("BEAN_DIR", log)
	var out bytes.Buffer
	code := run(&env{out: &out}, []string{"list"})
	exitIs(t, code, 1, out.String())
	has(t, out.String(), "there is no file of choices at "+filepath.Join(home, ".bean-packs", "choices"))
}

// TestEmptyNames: an empty -file is no request to ask the relays, and an
// empty -dir is no folder. Each is an error of use, before any dial.
func TestEmptyNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := newReader(t)
	for _, args := range [][]string{{"find", "-file", ""}, {"find", "-file="}} {
		out, code := r.run(args...)
		exitIs(t, code, 2, out)
		has(t, out, "-file names no file")
	}
	if len(r.relay.requests()) != 0 {
		t.Fatal("an empty -file asked the relays")
	}
	for _, a := range [][]string{{"-dir", "", "list"}, {"-dir=", "list"}} {
		var out bytes.Buffer
		code := run(&env{out: &out}, a)
		exitIs(t, code, 2, out.String())
		has(t, out.String(), "-dir names no folder")
	}
}

// TestHelpNeedsNoFolder: help prints its rules with no home folder, and
// with a home folder whose name holds the flag.
func TestHelpNeedsNoFolder(t *testing.T) {
	for _, home := range []string{"", t.TempDir() + "/x-accept-pack"} {
		t.Setenv("HOME", home)
		var out bytes.Buffer
		code := run(&env{out: &out}, []string{"help"})
		exitIs(t, code, 0, out.String())
		has(t, out.String(), "RULES FOR AN ASSISTANT")
	}
}

// TestNoPipe: a pipe where a file is read is refused before it is opened,
// since a read of it can wait for ever.
func TestNoPipe(t *testing.T) {
	r := newReader(t)
	fifo := r.dir + "/events"
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no pipes here")
	}
	out, code := r.run("find", "-file", fifo)
	exitIs(t, code, 1, out)
	has(t, out, "could not be read as a file")
	os.Remove(r.dir + "/choices")
	syscall.Mkfifo(r.dir+"/choices", 0o600)
	out, code = r.run("list")
	exitIs(t, code, 1, out)
	has(t, out, "is not a plain file")
}
