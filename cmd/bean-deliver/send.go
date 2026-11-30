package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// cmdSend uploads one package, reads it back by its hash, and sends one
// notice (3.4).
//
// The package must be a file that starts as an age file sealed to an
// address does (S3, S4, S5), before any prompt. Only its first two lines
// are read for that: the rest is not checked.
//
// Lap two holds the other rows of 3.4 with their tests: the share id's
// own words (S2), the record that goes on a failed upload (S11), the
// take-back after a failure (S12, S13, S17), and a host's words with an
// escape (S16).
func cmdSend(e *env, args []string) error {
	if len(args) != 3 {
		return useErr("send <name> <package> <share id>")
	}
	name, file, share := args[0], args[1], args[2]
	if !nameForm.MatchString(name) {
		return useErr("a name is 1 to 32 letters, digits, - and _")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	if _, err := os.Stat(e.path(contactsDir, name)); err != nil {
		return fmt.Errorf("no contact is pinned as %s. Nothing was sent", name)
	}
	body, err := readPackage(file)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	n := notice{sha256: hex.EncodeToString(sum[:]), size: int64(len(body)), share: share}
	if !n.valid() {
		return useErr("the notice would not be of its form: a share id is sha256: and 64 hex digits in lower case, and a package is 1 byte to 64 MiB. Nothing was sent")
	}
	if err := e.needHost("sent"); err != nil {
		return err
	}
	// S7: what goes where, before the prompt.
	shown := hostName(e)
	e.p.line("to send: %s", file)
	e.p.line("  %d bytes, SHA-256 %s", n.size, n.sha256)
	e.p.line("  share id %s", n.share)
	e.p.line("  to the key pinned as %s, through %s", name, shown)
	sk, pk, err := e.openKey(e.passPrompt(shown))
	if err != nil {
		return err
	}
	a, err := openHost(e, sk, pk)
	if err != nil {
		return err
	}
	e.p.secret = a.secret
	p, err := openPin(e, sk, pk, name)
	if err != nil {
		return err
	}
	now := e.now()
	exp := expiration(now)
	// S9: the wrap is built and signed before the upload.
	w, err := buildWrap(sk, pk, p.delivery, n, exp, now)
	if err != nil {
		return fmt.Errorf("the notice could not be built: %s. Nothing was sent", err)
	}
	// S10: the upload's own key goes on record, synced, before the upload.
	up := nostr.GeneratePrivateKey()
	if err := appendLine(e.path(uploadsFile), fmt.Sprintf("%s %s %s %s %d", n.sha256, n.share, name, up, now.Unix())); err != nil {
		return fmt.Errorf("%s could not be written. Nothing was sent", e.path(uploadsFile))
	}
	c := newClient(e.roots)
	ctx := context.Background()
	if err := upload(ctx, c, a, body, n.sha256, up, now); err != nil {
		return fmt.Errorf("the host did not take the package: %s. No notice was sent. The key of the upload stays in %s", err, e.path(uploadsFile))
	}
	// S12: read it back by its hash, with the reader's own path.
	back, _, err := fetch(ctx, c, a, n.sha256, n.size)
	if err != nil || !bytes.Equal(back, body) {
		return fmt.Errorf("the host does not serve back the bytes that were sent. Nothing was sent to the relay. The key of the upload stays in %s", e.path(uploadsFile))
	}
	if err := publish(ctx, c, a.relay(), w); err != nil {
		return fmt.Errorf("%s. The package is on the host, and the key of the upload stays in %s", err, e.path(uploadsFile))
	}
	e.p.line("sent: %d bytes to %s, SHA-256 %s", n.size, a.shown(), n.sha256)
	e.p.line("  the relay took a notice for the key pinned as %s", name)
	e.p.line("  the host says that it deletes the package 7 days after the upload: about %s", stamp(now.Add(keep)))
	e.p.line("  the notice expires at %s", stamp(time.Unix(exp, 0)))
	e.p.line("  The key of this upload is kept in %s.", e.path(uploadsFile))
	e.p.line("  Tell %s the share id by another way than the host.", name)
	return nil
}

// The start of a package of bean that is sealed to an address: an age
// file whose first stanza is X25519. A key file with a passphrase, and a
// package sealed with words, are scrypt.
const (
	ageHeader = "age-encryption.org/v1\n"
	x25519    = "-> X25519 "
)

// readPackage reads a file of 1 byte to 64 MiB, and holds its first two
// lines to the start of a package sealed to an address (S3, S4, S5). The
// rest is not checked. It opens no symbolic link, and refuses a file that
// changed between the look and the open.
func readPackage(file string) ([]byte, error) {
	notFile := useErr("%s is not a file: a folder, a link or a device is refused. Name the file itself. Nothing was sent", file)
	fi, err := os.Lstat(file)
	if err != nil {
		return nil, useErr("%s could not be read. Nothing was sent", file)
	}
	if !fi.Mode().IsRegular() {
		return nil, notFile
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, useErr("%s could not be read. Nothing was sent", file)
	}
	defer f.Close()
	open, err := f.Stat()
	if err != nil || !os.SameFile(fi, open) {
		return nil, notFile
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBlob+1))
	if err != nil {
		return nil, useErr("%s could not be read. Nothing was sent", file)
	}
	if !bytes.HasPrefix(b, []byte(ageHeader)) {
		return nil, useErr("%s is not a sealed package: it does not start as an age file does. Nothing was sent", file)
	}
	if !bytes.HasPrefix(b[len(ageHeader):], []byte(x25519)) {
		return nil, useErr("%s is not sealed to an address: it may be a key file with a passphrase, or a package sealed with words. Nothing was sent", file)
	}
	return b, nil
}

func stamp(t time.Time) string { return t.Format("2006-01-02 15:04 MST") }
