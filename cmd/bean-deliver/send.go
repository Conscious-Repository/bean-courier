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
// Lap two holds each row of 3.4 with its test: the share id's own words
// (S2), no symbolic link (S3), an age file sealed to an address (S4, S5),
// the record that goes on a failed upload (S11), the take-back after a
// failure (S12, S13, S17), and a host's words with an escape (S16). Lap
// one sends any file of 1 byte to 64 MiB, so that its test can send
// random bytes.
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
		return fmt.Errorf("the host did not take the package: %s. The key of the upload stays in %s", err, e.path(uploadsFile))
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

// readPackage reads a file of 1 byte to 64 MiB.
func readPackage(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, useErr("%s could not be read. Nothing was sent", file)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBlob+1))
	if err != nil {
		return nil, useErr("%s could not be read. Nothing was sent", file)
	}
	return b, nil
}

func stamp(t time.Time) string { return t.Format("2006-01-02 15:04 MST") }
