package main

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The host's address in its one form (3.9): wss or https, a name in lower
// case, an optional port, and one segment of 26 characters of a to z and
// 2 to 7. That segment is the host's own secretForm. baseForm is the same
// name and port after https://, with no path: the clear line of the host
// file.
const (
	namePart = `([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*)`
	portPart = `(:([1-9][0-9]{0,4}))?`
)

var (
	addressForm = regexp.MustCompile(`^(wss|https)://` + namePart + portPart + `/([a-z2-7]{26})$`)
	writeForm   = regexp.MustCompile(`^[a-z2-7]{26}$`)
	baseForm    = regexp.MustCompile(`^https://` + namePart + portPart + `$`)
)

// address is the host's address. base is https://<name>[:port].
type address struct {
	base   string
	host   string // the name alone, for a server tag
	secret string
}

// parseAddress reads either line that the operator gave. Its refusal
// never holds the text that was pasted, since that holds the secret.
func parseAddress(s string) (address, error) {
	m := addressForm.FindStringSubmatch(s)
	if m == nil {
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "ws://") {
			return address{}, errors.New("this client takes only a wss:// line or an https:// line of the operator. http:// and ws:// are refused")
		}
		return address{}, errors.New("the address is not of the host's form: wss:// or https://, a name in lower case, an optional port, and one segment of 26 letters a to z and digits 2 to 7. Paste the whole line again")
	}
	port := m[7]
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n > 65535 {
			return address{}, errors.New("the port of the address is past 65535")
		}
		port = ":" + port
	}
	return address{base: "https://" + m[2] + port, host: m[2], secret: m[8]}, nil
}

// A store is an HTTPS origin with no path or credentials. The same
// spelling is used on the command line, in the notice and in uploads.
func parseStore(s string) (address, bool) {
	m := baseForm.FindStringSubmatch(s)
	if m == nil || len(m[1]) > 253 {
		return address{}, false
	}
	if m[6] != "" {
		port, _ := strconv.Atoi(m[6]) // one to five digits
		if port == 443 || port > 65535 {
			return address{}, false
		}
	}
	return address{base: s, host: m[1]}, true
}

// An inbox names a public root. Never accept the private host path,
// even though a discovery relay can have a path.
func parseInbox(s string) (address, bool) {
	host, ok := strings.CutPrefix(s, "wss://")
	if !ok || strings.Contains(host, "nsec1") {
		return address{}, false
	}
	return parseStore("https://" + host)
}

const inboxUse = "-inbox needs a public wss:// origin in lower case, with no path, final slash or default port"

// Both origins are local choices. An empty inbox keeps the private
// relay. Only send requires a store when an inbox is given.
func deliveryOptions(args []string) (inbox, store address, rest []string, err error) {
	if len(args) > 0 && args[0] == "-inbox" {
		if len(args) < 2 {
			err = useErr(inboxUse)
			return
		}
		var ok bool
		inbox, ok = parseInbox(args[1])
		if !ok {
			err = useErr(inboxUse)
			return
		}
		args = args[2:]
	}
	store, rest, err = storeOption(args)
	return
}

// Only a local choice can supply a network address. Never echo a bad
// option, since a person may have pasted a private host's secret.
func storeOption(args []string) (address, []string, error) {
	if len(args) == 0 || args[0] != "-store" {
		return address{}, args, nil
	}
	if len(args) >= 2 {
		if a, ok := parseStore(args[1]); ok {
			return a, args[2:], nil
		}
	}
	return address{}, nil, useErr("-store needs https:// and a lower-case name, with an optional port other than 443. Give no path or final slash")
}

const storePrefix = "store="

// A public root and a private path at one origin are different targets.
func (a address) target() string {
	if a.secret == "" {
		return storePrefix + a.base
	}
	return a.base
}

func (a address) blob() string {
	if a.secret == "" {
		return a.base
	}
	return a.base + "/" + a.secret
}
func (a address) relay() string {
	return "wss://" + strings.TrimPrefix(a.blob(), "https://")
}

// shown is all that the client prints of an address: the scheme and the
// name, never a character of the path.
func (a address) shown() string {
	if a.secret == "" {
		return a.base
	}
	return a.base + "/…"
}
