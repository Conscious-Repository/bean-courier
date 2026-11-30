package main

import (
	"bytes"
	"crypto/x509"
	"strings"
	"testing"
	"time"
)

// cheap is the work factor of a test's key. A person's init writes 18.
const cheap = 4

// person is a made-up person: a folder, the answers that they type, and
// what the client printed.
type person struct {
	t       *testing.T
	dir     string
	answers []string
	asked   []string
	out     bytes.Buffer
	roots   *x509.CertPool
}

func newPerson(t *testing.T) *person {
	return &person{t: t, dir: t.TempDir() + "/client"}
}

// run runs one command of the client, with the answers that the person
// types, and gives its exit code. Each answer must be asked for.
func (p *person) run(answers []string, args ...string) int {
	p.t.Helper()
	p.answers = answers
	e := &env{
		out: &p.out,
		ask: func(prompt string, hidden bool) (string, error) {
			p.asked = append(p.asked, prompt)
			if len(p.answers) == 0 {
				p.t.Fatalf("the client asked with no answer left: %q", prompt)
			}
			a := p.answers[0]
			p.answers = p.answers[1:]
			return a, nil
		},
		now:    time.Now,
		roots:  p.roots,
		factor: cheap,
	}
	code := run(e, append([]string{"-dir", p.dir}, args...))
	if len(p.answers) != 0 {
		p.t.Fatalf("%v: %d answers were not asked for", args, len(p.answers))
	}
	return code
}

// must runs a command that must end with exit 0.
func (p *person) must(answers []string, args ...string) {
	p.t.Helper()
	if code := p.run(answers, args...); code != 0 {
		p.t.Fatalf("%v: exit %d\n%s", args, code, p.out.String())
	}
}

// refused runs a command that must end with exit 1 and say want.
func (p *person) refused(want string, answers []string, args ...string) {
	p.t.Helper()
	p.ends(1, want, answers, args...)
}

// ends runs a command that must end with the code and say want.
func (p *person) ends(code int, want string, answers []string, args ...string) {
	p.t.Helper()
	before := p.out.Len()
	if got := p.run(answers, args...); got != code {
		p.t.Fatalf("%v: exit %d, want %d\n%s", args, got, code, p.out.String()[before:])
	}
	if got := p.out.String()[before:]; !strings.Contains(got, want) {
		p.t.Fatalf("%v: the refusal does not say %q:\n%s", args, want, got)
	}
}

const testPass = "a made-up passphrase"
