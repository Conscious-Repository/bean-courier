package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// cmdSend uploads one package, reads it back by its hash, and sends one
// notice (3.4). Each refusal of S1 to S6 comes before any prompt and
// before a line in uploads. After that line, every way that a send fails
// either takes that upload back, or prints the take-back command (S17).
func cmdSend(e *env, args []string) error {
	var inbox, store address
	// Three arguments always name a contact, a file and an ID.
	// A contact can have the same name as any option.
	write := len(args) != 3 && len(args) > 0 && args[0] == "-write"
	if write {
		args = args[1:]
	}
	disposable := len(args) != 3 && len(args) > 0 && args[0] == "-disposable-auth"
	if disposable {
		args = args[1:]
	}
	if len(args) == 5 || len(args) == 7 {
		var err error
		inbox, store, args, err = deliveryOptions(args)
		if err != nil {
			return err
		}
	}
	if disposable && inbox.base == "" {
		return useErr("-disposable-auth needs an explicit -inbox and -store for this send")
	}
	if len(args) != 3 || ((write || inbox.base != "") && store.base == "") {
		return useErr("send [-write] [[[-disposable-auth] -inbox <wss origin>] -store <https origin>] <name> <package> <share or reply id>")
	}
	name, file, share := args[0], args[1], args[2]
	if !nameForm.MatchString(name) {
		return useErr("a name is 1 to 32 letters, digits, - and _")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	// S1: the name of a pin as it is written, also on a disk that folds
	// case.
	if pinned, err := e.pinNames(); err != nil {
		return err
	} else if !pinned[name] {
		return fmt.Errorf("no contact is pinned as %s, written so. bean-deliver list shows the names that are. Nothing was sent", name)
	}
	if err := e.needPin(name); err != nil {
		return err
	}
	// S2
	if !shareForm.MatchString(share) {
		return useErr("a share or reply id is sha256: and 64 hex digits in lower case, as bean prints it after share record or reply record. Nothing was sent")
	}
	body, kind, err := readPackage(file)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	n := notice{sha256: hex.EncodeToString(sum[:]), size: int64(len(body)), share: share, store: store.base}
	shown, err := e.relayName(inbox, "sent")
	if err != nil {
		return err
	}
	// uploads is read whole before any prompt: a line added to a torn
	// file would join its last line, and hide the key of this upload.
	if _, _, err := readUploads(e, "Nothing was sent"); err != nil {
		return err
	}
	// S7: what goes where, before the prompt.
	e.p.line("to send: %s", file)
	e.p.line("  %d bytes, SHA-256 %s", n.size, n.sha256)
	e.p.line("  share or reply id %s", n.share)
	e.p.line("  to the key pinned as %s, through %s", name, shown)
	if inbox.base != "" {
		e.p.line("  Card relays see your network address, clock and timing. The inbox sees your network address and the recipient key.")
		e.p.line("  The pin records entered identity words. It cannot prove who holds the key or who can open this package.")
	}
	if n.store != "" {
		e.p.line("  Anyone with the hash may fetch the sealed file from %s. Copies may last. Both peers need a reader that takes -store.", n.store)
	}
	if disposable {
		e.p.line("  Disposable sender AUTH uses a fresh key for this connection. If AUTH fails, the upload may remain at the store.")
		if e.p.err != nil {
			return errors.New("could not display the sender AUTH details. No upload or notice was sent")
		}
	}
	sk, pk, err := e.openKey(e.passPrompt(shown))
	if err != nil {
		return err
	}
	a, err := e.openRelay(inbox, sk, pk)
	if err != nil {
		return err
	}
	e.p.secret = a.secret
	p, err := openPin(e, sk, pk, name)
	if err != nil {
		return err
	}
	// Only the opened pin counts. A stanza tells us how the file was
	// sealed, never which address it was sealed to.
	if addressKind(p.address) == "hybrid" && kind == "classical" {
		return fmt.Errorf("nothing was sent: your pin for %s holds a new address, and this package is sealed the old way. Seal it again to the new address. If %s truly went back to an old address, confirm the change by voice before replacing the pin.", name, name)
	}
	if inbox.base != "" {
		if err := e.checkRoute(p, inbox); err != nil {
			return err
		}
	}
	// One explicit grant for this PUT. Do not borrow the private host
	// path or install a credential on the link used for later requests.
	var code string
	if write {
		if e.p.err != nil {
			return errors.New("could not display the upload details. No upload or notice was sent")
		}
		line, err := e.askFor(fmt.Sprintf("Only you enter the write line for %s. The store and its TLS operator can reuse it. Paste the full HTTPS origin, a space and the code at this private terminal, then Enter:", store.base), true)
		if err != nil {
			return err
		}
		origin, secret, ok := strings.Cut(line, " ")
		if !ok || origin != store.base || !writeForm.MatchString(secret) {
			return useErr("the write line must name the exact -store origin followed by one space and its 26-character code. No upload or notice was sent")
		}
		code = secret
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
	if len(up) != 64 {
		return errors.New("the random source failed. Nothing was sent")
	}
	relay := e.link(a)
	l := relay
	if n.store != "" {
		l = e.link(store)
	}
	// Record the exact upload target, including whether it has a private path.
	line := fmt.Sprintf("%s %s %s %s %d %s", n.sha256, n.share, name, up, now.Unix(), l.a.target())
	if err := appendLine(e.path(uploadsFile), line); err != nil {
		if errors.Is(err, errTooLong) {
			return fmt.Errorf("%s would exceed 16 MiB. Preserve the upload keys before making room. Nothing was sent", e.path(uploadsFile))
		}
		return fmt.Errorf("%s could not be written. Nothing was sent", e.path(uploadsFile))
	}
	ctx := context.Background()
	if st, err := l.upload(ctx, body, n.sha256, up, now, code); err != nil {
		return e.failedUpload(ctx, l, n, line, st, err)
	}
	// S12: read it back by its hash, with the reader's own path.
	back, _, err := l.fetch(ctx, n.sha256, n.size)
	if err != nil || !bytes.Equal(back, body) {
		return e.undo(ctx, l, n.sha256, line, "the host does not serve back the bytes that were sent. Nothing was sent to the relay")
	}
	if err := relay.publish(ctx, w, disposable, e.now); err != nil {
		var u errUnknown
		if errors.As(err, &u) {
			if inbox.base != "" {
				return e.keptPublic(l.a, n.sha256, fmt.Sprintf("the inbox did not confirm the notice (%s). Delivery remains unknown", err))
			}
			unknown := fmt.Errorf("the notice went out, and then: %s. Whether the relay holds it is not known", err)
			if n.store != "" {
				return e.keptPublic(l.a, n.sha256, unknown.Error())
			}
			return more{unknown, append([]string{
				"The package is on the host, and the key of its upload stays in " + e.path(uploadsFile) + ".",
				"If your contact gets nothing, this takes back " + eachUpload,
			}, e.takeBackLine(l.a, n.sha256)...)}
		}
		// S13
		return e.undo(ctx, l, n.sha256, line, err.Error())
	}
	e.p.line("sent: %d bytes to %s, SHA-256 %s", n.size, l.a.shown(), n.sha256)
	if inbox.base != "" {
		e.p.line("  The inbox answered OK for the notice to the key pinned as %s. Receipt remains unknown.", name)
	} else {
		e.p.line("  the relay took a notice for the key pinned as %s", name)
	}
	// The 7 days are the rule that the host's operator states, and this
	// client's own count: the host is not asked.
	if n.store == "" {
		e.p.line("  by the host's stated rule of 7 days, it deletes the package about %s. The host was not asked.", stamp(now.Add(keep)))
	}
	if inbox.base != "" {
		e.p.line("  The notice asks for expiration at %s. Copies may last.", stamp(time.Unix(exp, 0)))
	} else {
		e.p.line("  the notice expires at %s", stamp(time.Unix(exp, 0)))
	}
	if n.store != "" {
		e.p.line("  The key of this upload is kept in %s. To request deletion of all uploads of this hash at this store:", e.path(uploadsFile))
	} else {
		e.p.line("  The key of this upload is kept in %s. This takes back %s", e.path(uploadsFile), eachUpload)
	}
	for _, cmd := range e.takeBackLine(l.a, n.sha256) {
		e.p.line("  %s", cmd)
	}
	e.p.line("  Tell %s the share or reply id by another way than the host.", name)
	return nil
}

// eachUpload is the end of the sentence before each take-back command
// that send prints. A take-back sends a delete only for a line of uploads
// that names the host on record (DECISIONS 24).
const eachUpload = "each upload of that hash that names this host, an earlier send's too:"

// failedUpload is S11. A request that never went out leaves nothing on
// the host, so its line goes. Only the private host's 404 can drop the
// line after an attempt. A public store may still finish the upload.
func (e *env) failedUpload(ctx context.Context, l *link, n notice, line string, st int, err error) error {
	gone := func(why string) error {
		if dropLine(e.path(uploadsFile), line) != nil {
			return more{fmt.Errorf("the host did not take the package: %s. Nothing was sent", why), append([]string{
				"Its line in " + e.path(uploadsFile) + " could not be removed. This tries to take back " + eachUpload,
			}, e.takeBackLine(l.a, n.sha256)...)}
		}
		return fmt.Errorf("the host did not take the package: %s. Nothing was sent", why)
	}
	if st == noRequest {
		return gone(err.Error())
	}
	// Only the status is used: one byte and the one more of the cap are
	// read, as in undo and take-back.
	_, got, _ := l.fetch(ctx, n.sha256, 1)
	if n.store != "" {
		return e.keptPublic(l.a, n.sha256, fmt.Sprintf("the upload did not end well (%s). A fetch answered %s. Nothing was sent to the relay", err, answered(got)))
	}
	switch got {
	case 404:
		return gone(err.Error())
	case 200:
		return more{fmt.Errorf("the upload did not end well (%s), and the host serves %s, perhaps from an earlier upload. Nothing was sent to the relay", err, n.sha256), append([]string{
			"The key of the upload stays in " + e.path(uploadsFile) + ". This takes back " + eachUpload,
		}, e.takeBackLine(l.a, n.sha256)...)}
	}
	return more{fmt.Errorf("the upload did not end well (%s), and the host answered %s to a fetch, so what it holds is not known. Nothing was sent to the relay", err, answered(got)), append([]string{
		"The key of the upload stays in " + e.path(uploadsFile) + ". Once the host answers 200 or 404, this takes back " + eachUpload,
	}, e.takeBackLine(l.a, n.sha256)...)}
}

// A public store may delete by hash across uploads. Keep the key even
// after a 404 and leave that decision to the sender.
func (e *env) keptPublic(a address, hash, why string) error {
	return more{errors.New(why), append([]string{
		"No delete was sent. The upload key stays in " + e.path(uploadsFile) + ".",
		"Deleting by hash may affect other uploads at this store. To request deletion:",
	}, e.takeBackLine(a, hash)...)}
}

// undo is automatic only for the private host (S12, S13).
func (e *env) undo(ctx context.Context, l *link, hash, line, why string) error {
	if l.a.secret == "" {
		return e.keptPublic(l.a, hash, why)
	}
	key := fields(line)[3]
	l.remove(ctx, hash, key, e.now())
	// Only the status is used: one byte and the one more of the cap are
	// read. The bound fails no test alone, as the read caps do.
	_, st, _ := l.fetch(ctx, hash, 1)
	if st == 404 && dropLine(e.path(uploadsFile), line) == nil {
		return more{errors.New(why), []string{"This upload was taken back: the host answers 404 for " + hash + "."}}
	}
	return more{errors.New(why), append([]string{
		fmt.Sprintf("This upload was not taken back: the host answers %s for %s. The key of the upload stays in %s.", answered(st), hash, e.path(uploadsFile)),
		"The host may also serve it for an earlier upload of the same file. This takes back " + eachUpload,
	}, e.takeBackLine(l.a, hash)...)}
}

// answered names a status for a line.
func answered(st int) string {
	if st <= 0 {
		return "nothing"
	}
	return fmt.Sprint(st)
}

const (
	ageHeader    = "age-encryption.org/v1\n"
	x25519       = "-> X25519 "
	mlkem        = "-> mlkem768x25519 "
	maxAgeHeader = 4 << 10
)

// stanzaKind reads only the header after the version line. Require one
// stanza, a header end, and LF lines. Never scan the encrypted body.
func stanzaKind(head []byte) string {
	kind := ""
	for len(head) > 0 {
		line, rest, ok := bytes.Cut(head, []byte("\n"))
		if !ok || bytes.IndexByte(line, '\r') >= 0 {
			return ""
		}
		head = rest
		switch {
		case kind == "" && bytes.HasPrefix(line, []byte(x25519)) && len(line) > len(x25519):
			kind = "classical"
		case kind == "" && bytes.HasPrefix(line, []byte(mlkem)) && len(line) > len(mlkem):
			kind = "hybrid"
		case kind == "" || bytes.HasPrefix(line, []byte("->")):
			return ""
		case bytes.HasPrefix(line, []byte("---")):
			if !bytes.HasPrefix(line, []byte("--- ")) || len(line) <= 4 {
				return ""
			}
			return kind
		}
	}
	return ""
}

// readPackage reads a file of 1 byte to 64 MiB (S6) and checks for one
// reader stanza (S3, S4, S5). It opens no symbolic link, and refuses a
// file that changed between the look and the open.
func readPackage(file string) ([]byte, string, error) {
	notFile := useErr("%s is not a file: a folder, a link or a device is refused. Name the file itself. Nothing was sent", file)
	fi, err := os.Lstat(file)
	if err != nil {
		return nil, "", useErr("%s could not be read. Nothing was sent", file)
	}
	if !fi.Mode().IsRegular() {
		return nil, "", notFile
	}
	if fi.Size() == 0 || fi.Size() > maxBlob {
		return nil, "", useErr("%s is empty, or larger than 64 MiB, the most that the host takes. Nothing was sent", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, "", useErr("%s could not be read. Nothing was sent", file)
	}
	defer f.Close()
	open, err := f.Stat()
	if err != nil || !os.SameFile(fi, open) {
		return nil, "", notFile
	}
	// A read keeps its own bound, also behind the look at the size. This
	// cap fails no test alone, as os.SameFile does: no test grows a file
	// between the look and the read.
	b, err := io.ReadAll(io.LimitReader(f, maxBlob+1))
	if err != nil || len(b) > maxBlob {
		return nil, "", useErr("%s could not be read. Nothing was sent", file)
	}
	if !bytes.HasPrefix(b, []byte(ageHeader)) {
		return nil, "", useErr("%s is not a sealed package: it does not start as an age file does. Nothing was sent", file)
	}
	kind := stanzaKind(b[len(ageHeader):min(len(b), maxAgeHeader)])
	if kind == "" {
		return nil, "", useErr("%s needs an age header with one classical or hybrid reader. Check for a key file, a package sealed with words or several readers. Nothing was sent", file)
	}
	return b, kind, nil
}

func stamp(t time.Time) string { return t.Format("2006-01-02 15:04 MST") }
