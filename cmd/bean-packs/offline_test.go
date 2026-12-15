//go:build accept

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Item 6 of the acceptance test (scope 3.12). make accept installs the
// release of bean that the Makefile names, and passes its path in BEAN.
// It needs that install, so it is not in make check.

// beanEnv is bean's environment: the test's own, with no BEAN_DIR, and a
// scratch home. So bean can never find a person's log.
func beanEnv(home string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "BEAN_DIR=") || strings.HasPrefix(kv, "HOME=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "HOME="+home)
}

// bean runs bean with a scratch -dir, and gives its output and error.
func bean(t *testing.T, bin, home, log string, stdin []byte, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(bin, append([]string{"-dir", log}, args...)...)
	cmd.Env = beanEnv(home)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestAccept6OfflineComparison(t *testing.T) {
	bin := os.Getenv("BEAN")
	if bin == "" {
		t.Fatal("BEAN names no bean: make accept installs one")
	}
	// A folder that stands for a person's log. It must stay empty.
	owner := t.TempDir()
	t.Setenv("BEAN_DIR", owner)
	scratch := t.TempDir()
	home := filepath.Join(scratch, "home")
	log := filepath.Join(scratch, "log")
	os.Mkdir(home, 0o700)
	for _, kv := range beanEnv(home) {
		if strings.HasPrefix(kv, "BEAN_DIR=") {
			t.Fatal("bean's environment holds BEAN_DIR")
		}
	}

	// The person starts with only a relay. A second key copies the title
	// and names the same bytes. No key or host is recorded by browse.
	r := newReader(t)
	r.choices("relay " + r.relay.url())
	other := r.signer.announce(t, exampleDigest, exampleTitle)
	r.relay.hold("", raw(t, other), []byte(exampleEvent))
	out, code := r.run("browse")
	exitIs(t, code, 0, out)
	has(t, out, "candidate key "+exampleKey+" (not recorded)", "candidate key "+other.PubKey+" (not recorded)")
	noFile(t, r.dir+"/packs")

	// The person chooses the example's key from its own source.
	r.choices("publisher "+exampleKey+" example", "relay "+r.relay.url(), "host "+r.a.line())
	r.relay.hold(exampleKey, raw(t, other), []byte(exampleEvent))
	r.a.put(fixture(t))
	out, code = r.run("find")
	exitIs(t, code, 0, out)
	hasNot(t, out, other.PubKey)
	m := regexp.MustCompile(`(?m)^pack ([0-9a-f]{64})$`).FindStringSubmatch(out)
	if m == nil || m[1] != exampleDigest {
		t.Fatalf("find did not show the pack:\n%s", out)
	}
	out, code = r.run("fetch", m[1])
	exitIs(t, code, 0, out)
	line := regexp.MustCompile(`for bean: bean compare -pack '([^']+)'`).FindStringSubmatch(out)
	if line == nil {
		t.Fatalf("fetch printed no line for bean:\n%s", out)
	}
	file := line[1]

	// Every stand-in is closed before bean runs.
	r.relay.s.Close()
	r.a.s.Close()
	r.b.s.Close()

	if out, err := bean(t, bin, home, log, nil, "init"); err != nil {
		t.Fatalf("bean init: %v\n%s", err, out)
	}
	if out, err := bean(t, bin, home, log, nil, "add", "lab.hdl-cholesterol", "61", "-unit", "mg/dL"); err != nil {
		t.Fatalf("bean add: %v\n%s", err, out)
	}
	// The digest for -accept-pack is the publisher's stated one, here the
	// example's own, and not a word of find's output.
	out, err := bean(t, bin, home, log, nil, "compare", "-pack", file, "-accept-pack", exampleDigest, "-cohort", "female-20-29", "-type", "lab.hdl-cholesterol")
	if err != nil {
		t.Fatalf("bean compare: %v\n%s", err, out)
	}
	has(t, out, "lab.hdl-cholesterol  61 mg/dL", "Compared 1 of 1 selected reading.", "bean has NO record of this pack")

	// bean refuses a changed file by -accept-pack.
	b, _ := os.ReadFile(file)
	b[100] ^= 1
	changed := filepath.Join(scratch, "changed.pack")
	os.WriteFile(changed, b, 0o600)
	if out, err := bean(t, bin, home, log, nil, "compare", "-pack", changed, "-accept-pack", exampleDigest, "-cohort", "female-20-29", "-type", "lab.hdl-cholesterol"); err == nil {
		t.Fatalf("bean took a changed file:\n%s", out)
	}

	// The log is in the scratch folder, and nowhere else.
	if _, err := os.Stat(log); err != nil {
		t.Fatal("bean made no log at its -dir")
	}
	for _, dir := range []string{owner, home} {
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Fatalf("bean wrote into %s", dir)
		}
	}
}
