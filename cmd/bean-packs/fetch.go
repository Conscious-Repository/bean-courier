package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// cmdFetch fetches each named pack from the host lines of the file, in
// their order, and holds the bytes to the digest. The first host that
// serves the right bytes ends the fetch of that digest. It writes only
// under packs/, and never over a file.
func cmdFetch(e *env, args []string) error {
	if len(args) == 0 {
		return useErr("fetch <sha256>...: name each pack by its digest. The tool never chooses a pack. Nothing was fetched")
	}
	var digests []string
	seen := map[string]bool{}
	for _, d := range args {
		if !hex64.MatchString(d) {
			return useErr("a digest is 64 hex digits in lower case, as find shows it. Nothing was fetched")
		}
		if !seen[d] {
			seen[d] = true
			digests = append(digests, d)
		}
	}
	c, err := e.readChoices()
	if err != nil {
		return err
	}
	if len(c.hosts) == 0 {
		return fmt.Errorf("%s has no host line. The person adds a host of a publisher's page with an editor. Nothing was fetched", c.path)
	}
	dir, err := e.packs()
	if err != nil {
		return err
	}
	lk := e.link()
	bad := 0
	for _, d := range digests {
		if !e.fetchOne(lk, c, dir, d) {
			bad++
		}
	}
	if bad < len(digests) {
		e.p.line("A SHA-256 that holds shows that a file is the one that its digest names. It does not show who stated that digest, or that a pack's numbers are true.")
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d packs were not fetched", bad, len(digests))
	}
	return nil
}

// packs gives the folder packs/, and makes it for its owner only at the
// first fetch. It must be a folder, and no link.
func (e *env) packs() (string, error) {
	dir := e.path(packsDir)
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if err := mkdir(dir, 0o700); err == nil {
			return dir, nil
		}
		// Another run may have made it meanwhile.
		fi, err = os.Lstat(dir)
		if err != nil {
			return "", fmt.Errorf("%s could not be made. Nothing was fetched", dir)
		}
	}
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder: a link or a file is refused there. The person moves it away. Nothing was fetched", dir)
	}
	return dir, nil
}

// fetchOne fetches one digest, and says what came of it.
func (e *env) fetchOne(lk *link, c *choices, dir, d string) bool {
	f := filepath.Join(dir, d)
	switch fi, err := os.Lstat(f); {
	case err == nil && !fi.Mode().IsRegular():
		e.p.line("%s: %s is not a file: a link or a folder is refused there. The person removes it. This pack was not fetched", d, f)
		return false
	case err == nil && hashFile(f) == d:
		e.p.line("%s: it is at %s already, with that SHA-256. It was not fetched again.", d, f)
		e.forBean(f)
		return true
	case err == nil:
		e.p.line("%s: a file at %s has another SHA-256. The tool replaces nothing: the person removes that file, then fetches again. This pack was not fetched", d, f)
		return false
	case !errors.Is(err, fs.ErrNotExist):
		e.p.line("%s: %s could not be read. This pack was not fetched", d, f)
		return false
	}
	for i, h := range c.hosts {
		next := ""
		if i < len(c.hosts)-1 {
			next = " The next host is tried."
		}
		b, err := lk.fetch(context.Background(), h, d)
		if err != nil {
			e.p.line("%s: %s: %s.%s", d, h, err, next)
			continue
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != d {
			e.p.line("%s: %s sent bytes with another SHA-256. They are not kept.%s", d, h, next)
			continue
		}
		if err := writeLinked(f, b); err != nil {
			// Another run may have written the same pack meanwhile.
			if fi, err := os.Lstat(f); err == nil && fi.Mode().IsRegular() && hashFile(f) == d {
				e.p.line("%s: it appeared at %s while it was fetched, with that SHA-256.", d, f)
				e.forBean(f)
				return true
			}
			e.p.line("%s: the bytes held, and could not be written at %s. A file may have appeared there. Nothing was replaced", d, f)
			return false
		}
		e.p.line("%s: fetched from %s, with that SHA-256, to %s", d, h, f)
		e.forBean(f)
		return true
	}
	e.p.line("%s: no host served bytes with that SHA-256. This pack was not fetched", d)
	return false
}

// forBean prints the one line for bean: the command and the file's path,
// quoted for a shell. It has no flag and no reading.
func (e *env) forBean(f string) {
	if a, err := filepath.Abs(f); err == nil {
		f = a
	}
	if safe(f) != f {
		e.p.line("  The folder's name has a character that does not print, so no line for bean is shown.")
		return
	}
	e.p.line("  for bean: bean compare -pack %s", shellQuote(f))
}

// shellQuote writes a path as one word for a shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// hashFile gives the SHA-256 of a file of at most 64 MiB, or "".
func hashFile(f string) string {
	r, err := os.Open(f)
	if err != nil {
		return ""
	}
	defer r.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, maxPack+1))
	if err != nil || n > maxPack {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// writeLinked is copied from cmd/bean-deliver/receive.go. It writes a new
// file of a random name in the folder, then links it to its name. A link
// fails when the name is taken, so no file is written over. In a folder
// with no hard links it writes a new file of that name, over no file.
func writeLinked(f string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(f), ".fetch-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if hardLink(tmp.Name(), f) == nil {
		return nil
	}
	// The name is taken, or the folder takes no hard link: O_EXCL
	// refuses a name that is taken too.
	return writeNew(f, b)
}

// mkdir is os.Mkdir. A test plays another run that makes packs/ first.
var mkdir = os.Mkdir

// hardLink is os.Link. A test plays a folder that takes no hard link.
var hardLink = os.Link

// writeNew is copied from cmd/bean-deliver/folder.go: a new file, over no
// file, synced.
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
