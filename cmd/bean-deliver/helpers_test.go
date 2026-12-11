package main

import (
	"bytes"
	"crypto/x509"
	"strings"
	"sync"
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
	atAsk   []int // the length of the output at each prompt
	out     bytes.Buffer
	roots   *x509.CertPool
	clock   func() time.Time
	wait    *timeouts
	secrets []string // no output holds one (S18, R31)
	noTerm  bool     // the person runs it with no terminal
	noDir   bool     // run with no -dir: $HOME names the folder
	onAsk   func()   // what happens in the folder while a prompt waits
	mu      sync.Mutex
}

// locked is the output of a person, which a stand-in may measure while
// the client writes.
type locked struct{ p *person }

func (l locked) Write(b []byte) (int, error) {
	l.p.mu.Lock()
	defer l.p.mu.Unlock()
	return l.p.out.Write(b)
}

// len is the length of the output so far.
func (p *person) len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Len()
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
		out: locked{p},
		ask: func(prompt string, hidden bool) (string, error) {
			if p.noTerm {
				return "", errNoTerminal
			}
			p.asked = append(p.asked, prompt)
			if p.onAsk != nil {
				p.onAsk()
			}
			p.atAsk = append(p.atAsk, p.len())
			if len(p.answers) == 0 {
				p.t.Fatalf("the client asked with no answer left: %q", prompt)
			}
			a := p.answers[0]
			p.answers = p.answers[1:]
			return a, nil
		},
		now:    p.clock,
		roots:  p.roots,
		factor: cheap,
		wait:   p.wait,
	}
	if e.now == nil {
		e.now = time.Now
	}
	if !p.noDir {
		args = append([]string{"-dir", p.dir}, args...)
	}
	code := run(e, args)
	if len(p.answers) != 0 {
		p.t.Fatalf("%v: %d answers were not asked for", args, len(p.answers))
	}
	all := p.out.String() + strings.Join(p.asked, "\n")
	for _, s := range append(p.secrets, madeUpSecret) {
		if strings.Contains(all, s) {
			p.t.Fatalf("%v: the output or a prompt holds the secret:\n%s", args, all)
		}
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
