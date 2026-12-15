package main

import (
	"os"
	"strings"
	"testing"
)

// TestChoicesNoFile: each command but help stops, names the path, and
// says that the person writes the file. Nothing is written.
func TestChoicesNoFile(t *testing.T) {
	r := newReader(t)
	os.Remove(r.dir + "/choices")
	for _, args := range [][]string{{"browse"}, {"find"}, {"find", "-file", r.dir + "/x"}, {"fetch", exampleDigest}, {"list"}} {
		out, code := r.run(args...)
		exitIs(t, code, 1, out)
		has(t, out, "there is no file of choices at "+r.dir+"/choices", "The person writes that file with an editor", "bean-packs help shows its form")
	}
	noFile(t, r.dir+"/packs")
	if len(r.a.requests())+len(r.b.requests())+len(r.relay.requests()) != 0 {
		t.Fatal("a command dialed with no file")
	}
	out, code := r.run("help")
	exitIs(t, code, 0, out)
}

// TestChoicesRefusals: each refusal names the line, the rule and what to
// do, and never the line's text.
func TestChoicesRefusals(t *testing.T) {
	key := strings.Repeat("ab", 32)
	other := strings.Repeat("cd", 32)
	cases := []struct {
		name, line, want string
	}{
		{"a key in upper case", "publisher " + strings.ToUpper(key) + " a", "a key is 64 hex digits in lower case. The person copies it again"},
		{"npub", "publisher npub1madeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeup a", "starts with npub1 is another form: the person takes the hex from the publisher's page"},
		{"nsec", "publisher nsec1madeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeup a", "looks like a secret key. The person takes it out of the file now, and counts that key as known to others"},
		{"nsec alone", "publisher nsec1madeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeup", "looks like a secret key"},
		{"a key twice", "publisher " + key + " b", "this key is on an earlier line too"},
		{"a name twice", "publisher " + other + " a", "this name is on an earlier line too"},
		{"a name with a space", "publisher " + other + " lab b", "a publisher line has three parts"},
		{"a name of 33", "publisher " + other + " " + strings.Repeat("n", 33), "a name is 1 to 32 letters"},
		{"two spaces", "publisher  " + other + " b", "one space between them"},
		{"a space at the end", "host https://a.invalid ", "one space between them"},
		{"a carriage return", "host https://a.invalid\r", "the line ends with a carriage return. The person saves the file with Unix line ends"},
		{"a byte not ASCII", "host https://ä.invalid", "byte 14 of the line is not printable ASCII"},
		{"a byte-order mark", "\xef\xbb\xbfhost https://a.invalid", "the file starts with a byte-order mark"},
		{"npub in upper case", "publisher NPUB1MADEUPMADEUPMADEUPMADEUPMADEUPMADEUPMADEUPMADEUPMADEUPMADEUP a", "starts with npub1 is another form"},
		{"npub alone", "publisher npub1madeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeup", "starts with npub1 is another form"},
		{"a name with the flag", "publisher " + other + " -accept-pack", "the name holds the name of a flag of bean"},
		{"a name with the flag in upper case", "publisher " + other + " x-ACCEPT-PACK", "the name holds the name of a flag of bean"},
		{"a name with the other flag", "publisher " + other + " x-Unknown-Pack", "the name holds the name of a flag of bean"},
		{"a tab", "host\thttps://a.invalid", "the line has a tab"},
		{"a control byte", "host\x01https://a.invalid", "byte 5 of the line is not printable ASCII"},
		{"a note at the end", "publisher " + other + " b # my note", "a note goes on a line of its own"},
		{"a note joined to the end", "host https://a.invalid #note", "a note goes on a line of its own"},
		{"no name", "publisher " + other, "a publisher line ends with a name of your own, after the key. The person adds one"},
		{"a host with a slash at its end", "host https://a.invalid/", "a host line has no slash at its end"},
		{"a port of 0", "host https://a.invalid:0", "a host line is https://"},
		{"a port with a zero first", "host https://a.invalid:08", "a host line is https://"},
		{"a port past 65535", "host https://a.invalid:65536", "the port is past 65535"},
		{"a part with a hyphen first", "host https://-a.invalid", "a host line is https://"},
		{"a name in upper case", "host https://A.invalid", "a host line is https://"},
		{"a user", "host https://me@a.invalid", "a host line is https://"},
		{"a query", "host https://a.invalid/p?q=1", "a host line is https://"},
		{"a path of ..", "host https://a.invalid/packs/..", "a part of the path is never . or .."},
		{"a path of .", "host https://a.invalid/./packs", "a part of the path is never . or .."},
		{"ws", "relay ws://a.invalid", "a relay line takes wss:// only. ws:// and http:// are refused"},
		{"http", "host http://a.invalid", "a host line takes https:// only"},
		{"https for a relay", "relay https://a.invalid", "a relay line is wss://"},
		{"wss for a host", "host wss://a.invalid", "a host line is https://"},
		{"two addresses", "host https://a.invalid https://b.invalid", "a host line is the word host, one space, and one address"},
		{"another word", "mirror https://a.invalid", "a line starts with publisher, relay or host"},
		{"a # after a space", " # a note", "one space between them"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.choices("# the first line", "publisher "+key+" a", "", c.line)
			out, code := w.run("list")
			exitIs(t, code, 1, out)
			has(t, out, "does not read. Nothing was done", "\n  line 4: ", c.want, "The person mends each line named")
			if strings.Count(out, "  line ") != 1 {
				t.Errorf("one line is named:\n%s", out)
			}
			if v := strings.TrimSpace(strings.SplitN(c.line, " ", 2)[len(strings.SplitN(c.line, " ", 2))-1]); len(v) > 8 && strings.Contains(out, v) {
				t.Errorf("the refusal shows the line's text:\n%s", out)
			}
		})
	}
}

// TestChoicesSecretAnywhere: a word with nsec1 gets the words of a secret
// key wherever it stands.
func TestChoicesSecretAnywhere(t *testing.T) {
	nsec := "nsec1madeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeupmadeup"
	for _, l := range []string{nsec, "publisher " + nsec + " a b", "relay wss://a.invalid/" + nsec, "host https://" + nsec + ".invalid",
		"publisher " + nsec + " a\r", "# my secret " + nsec, "publisher\t" + nsec, "# " + strings.ToUpper(nsec),
		"publisher " + strings.ToUpper(nsec) + " a"} {
		w := newWorld(t)
		w.choices(l)
		out, code := w.run("list")
		exitIs(t, code, 1, out)
		has(t, out, "line 1: this looks like a secret key")
		hasNot(t, out, nsec, strings.ToUpper(nsec))
	}
}

// TestChoicesEachLine: each line that does not read is named, not only
// the first.
func TestChoicesEachLine(t *testing.T) {
	w := newWorld(t)
	w.choices("relay ws://a.invalid", "host http://a.invalid")
	out, _ := w.run("list")
	has(t, out, "line 1: a relay line", "line 2: a host line")
}

// TestChoicesReads: a last line with no end is read. An empty line and a
// # line are passed over. A relay or a host twice counts once.
func TestChoicesReads(t *testing.T) {
	w := newWorld(t)
	key := strings.Repeat("ab", 32)
	text := "# a note of my own: publisher nonsense\n\npublisher " + key + " lab_a-1\nrelay wss://r.invalid:7447/nostr\nrelay wss://r.invalid:7447/nostr\nhost https://127.0.0.1:8443/packs/v1.2_x~y\nhost https://h.invalid"
	os.WriteFile(w.dir+"/choices", []byte(text), 0o600)
	out, code := w.run("list")
	exitIs(t, code, 0, out)
	has(t, out, "  publisher "+key+" (your name for it: lab_a-1)\n", "  relay wss://r.invalid:7447/nostr\n", "  host https://127.0.0.1:8443/packs/v1.2_x~y\n", "  host https://h.invalid\n")
	if strings.Count(out, "relay wss://") != 1 {
		t.Errorf("one relay twice is shown twice:\n%s", out)
	}
	if strings.Index(out, "host https://127.0.0.1") > strings.Index(out, "host https://h.invalid") {
		t.Error("the hosts are not in the order of the file")
	}
	// An empty file is read: it has no line.
	os.WriteFile(w.dir+"/choices", nil, 0o600)
	out, code = w.run("list")
	exitIs(t, code, 0, out)
	has(t, out, "no publisher line", "no relay line", "no host line")
}
