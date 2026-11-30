package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The files of the client's folder (3.2). Each is plain text, mode 0600,
// in a folder of mode 0700. Lines are fields with one space between them.
const (
	keyFile     = "delivery.ncryptsec" // the delivery key in NIP-49, one line
	pubFile     = "delivery.pub"       // its public half, 64 hex digits
	hostFile    = "host"               // a clear line, and the address sealed
	contactsDir = "contacts"           // contacts/<name>: a clear line, and the pin sealed
	uploadsFile = "uploads"            // hash, share id, contact, upload key, time
	seenWraps   = "seen-wraps"         // id, expiration, time added
	seenShares  = "seen-shares"        // contact, share id, hash, time
)

func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.dir}, parts...)...)
}

// readSmall reads a file of at most max bytes.
func readSmall(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("the file is too long")
	}
	return b, nil
}

var errNoEnd = errors.New("the last line has no end")

// lines reads a file of lines, each with its end.
func lines(path string, max int64) ([]string, error) {
	b, err := readSmall(path, max)
	if err != nil {
		return nil, err
	}
	s := string(b)
	if !strings.HasSuffix(s, "\n") {
		return nil, errNoEnd
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), nil
}

// writeNew writes a new file, over no file, and syncs it.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// writeOver puts a whole new file in place of the old one: a temporary
// file in the same folder, synced, then renamed.
func writeOver(path string, b []byte) error {
	tmp := path + ".new"
	os.Remove(tmp)
	if err := writeNew(tmp, b); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return syncDir(filepath.Dir(path))
}

// appendLine adds one line to a file, and syncs it before it returns.
func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// needKey checks that init has run, and holds the key file to its form,
// before any prompt.
func (e *env) needKey() error {
	_, err := e.keyString()
	return err
}
