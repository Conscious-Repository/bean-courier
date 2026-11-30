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

func (a address) blob() string { return a.base + "/" + a.secret }
func (a address) relay() string {
	return "wss://" + strings.TrimPrefix(a.base, "https://") + "/" + a.secret
}

// shown is all that the client prints of an address: the scheme and the
// name, never a character of the path.
func (a address) shown() string { return a.base + "/…" }
