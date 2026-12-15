package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip49"
)

// The delivery key at rest (3.8): NIP-49, work factor 18 to write, and a
// ceiling of 20 on read. 20 is a limit of this reader, and no rule of the
// format.
const (
	writeFactor = 18
	maxFactor   = 20
	keyBytes    = 91 // version, factor, salt, nonce, one byte, and the key sealed
)

// keyRepair is the step for a key file that does not read.
const keyRepair = " The person puts back the key file that init wrote, from a backup, or makes a new key with init in a new folder, and sends a new contact file to each peer"

// keyForm holds an ncryptsec string to its form before the library reads
// it, and gives its work factor. The library panics on a cut string, and
// starts scrypt with no ceiling.
func keyForm(s string) (byte, error) {
	bad := errors.New("the delivery key file is not an ncryptsec of NIP-49 version 2." + keyRepair)
	if !strings.HasPrefix(s, "ncryptsec1") {
		return 0, bad
	}
	hrp, five, err := bech32.DecodeNoLimit(s)
	if err != nil || hrp != "ncryptsec" {
		return 0, bad
	}
	data, err := bech32.ConvertBits(five, 5, 8, false)
	if err != nil || len(data) != keyBytes || data[0] != 0x02 {
		return 0, bad
	}
	if data[1] > maxFactor {
		return 0, fmt.Errorf("the delivery key file asks for work factor %d, which takes %s of memory to open. This client opens at most %d, which takes 1 GiB", data[1], memory(data[1]), maxFactor)
	}
	return data[1], nil
}

// memory is what scrypt takes at r 8 for a work factor: 1 KiB times 2^n.
func memory(n byte) string {
	if n >= 20 {
		return fmt.Sprintf("%d GiB", 1<<(n-20))
	}
	return fmt.Sprintf("%d MiB", 1<<max(int(n)-10, 0))
}

// makeKey makes a delivery key from the system's random source, and seals
// it with the passphrase. It opens the string again before it gives it.
func makeKey(pass string, factor byte) (enc, sk, pk string, err error) {
	sk = nostr.GeneratePrivateKey()
	if len(sk) != 64 {
		return "", "", "", errors.New("no key was made: the random source failed")
	}
	enc, err = nip49.Encrypt(sk, pass, factor, nip49.NotKnownToHaveBeenHandledInsecurely)
	if err != nil {
		return "", "", "", errors.New("no key was made: the key could not be sealed")
	}
	back, err := nip49.DecryptToBytes(enc, pass)
	if err != nil || hex.EncodeToString(back) != sk {
		return "", "", "", errors.New("no key was made: the sealed key did not open again")
	}
	pk, err = nostr.GetPublicKey(sk)
	if err != nil {
		return "", "", "", errors.New("no key was made")
	}
	return enc, sk, pk, nil
}

// openKey reads the delivery key: the form and the factor first, then
// the passphrase, then the library. The public half must be the one in
// delivery.pub. One try for each run. A key of init -plain asks nothing.
func (e *env) openKey(prompt string) (sk, pk string, err error) {
	s, err := e.keyString()
	if err != nil {
		return "", "", err
	}
	var raw []byte
	if e.plain {
		raw, _ = plainKey(s)
	} else {
		pass, err := e.askFor(prompt, true)
		if err != nil {
			return "", "", err
		}
		raw, err = nip49.DecryptToBytes(s, pass)
		if err != nil || len(raw) != 32 {
			return "", "", fmt.Errorf("the passphrase does not open the delivery key. Nothing was %s", e.verb)
		}
	}
	sk = hex.EncodeToString(raw)
	pk, _ = nostr.GetPublicKey(sk)
	want, err := e.readPub()
	if err != nil {
		return "", "", fmt.Errorf("%s. Nothing was %s", err, e.verb)
	}
	if pk != want {
		return "", "", fmt.Errorf("the delivery key does not match %s. The person writes %s again from the key, as the client's README says under delivery.pub. Nothing was %s", pubFile, pubFile, e.verb)
	}
	return sk, pk, nil
}

// plainKey reads the key of init -plain: an nsec of NIP-19, 32 bytes.
func plainKey(s string) ([]byte, error) {
	bad := errors.New("the delivery key file is not an nsec of NIP-19." + keyRepair)
	if !strings.HasPrefix(s, "nsec1") || len(s) != 63 {
		return nil, bad
	}
	hrp, five, err := bech32.Decode(s)
	if err != nil || hrp != "nsec" {
		return nil, bad
	}
	data, err := bech32.ConvertBits(five, 5, 8, false)
	if err != nil || len(data) != 32 {
		return nil, bad
	}
	return data, nil
}

// nsec writes a key for init -plain.
func nsec(sk string) (string, error) {
	raw, err := hex.DecodeString(sk)
	if err != nil {
		return "", err
	}
	five, err := bech32.ConvertBits(raw, 8, 5, true)
	if err != nil {
		return "", err
	}
	return bech32.Encode("nsec", five)
}

// readPub reads delivery.pub: 64 hex digits, a point of the curve.
func (e *env) readPub() (string, error) {
	// A key with no public half: init refuses a folder with a key, so
	// the next step is to write the public half again from the key.
	again := "The person writes it again from the delivery key, as the client's README says under delivery.pub"
	b, err := readSmall(e.path(pubFile), 100)
	if err != nil {
		return "", fmt.Errorf("%s could not be read. %s", e.path(pubFile), again)
	}
	pk := string(bytes.TrimSuffix(b, []byte("\n")))
	if !hex64.MatchString(pk) || !nostr.IsValidPublicKey(pk) {
		return "", fmt.Errorf("%s is not a public key. %s", e.path(pubFile), again)
	}
	return pk, nil
}

// keyString reads the key file, and holds it to its form. A folder holds
// one key: with a passphrase, or from init -plain with none.
func (e *env) keyString() (string, error) {
	_, err1 := os.Lstat(e.path(keyFile))
	_, err2 := os.Lstat(e.path(plainFile))
	if err1 == nil && err2 == nil {
		return "", fmt.Errorf("there are two delivery keys in %s, %s and %s. Nothing of this client writes both. The person moves away the one that they did not make", e.dir, keyFile, plainFile)
	}
	name, max := keyFile, int64(400)
	e.plain = err2 == nil
	if e.plain {
		name, max = plainFile, 100
	}
	b, err := readSmall(e.path(name), max)
	if os.IsNotExist(err) {
		if _, err := os.Lstat(e.path(pubFile)); err == nil {
			// init refuses this folder: the step that works comes first.
			return "", fmt.Errorf("there is a %s in %s with no key: a stop of an earlier init may have left it. The person moves it away, then runs bean-deliver init, at their own terminal", pubFile, e.dir)
		}
		return "", fmt.Errorf("there is no delivery key in %s. The person runs bean-deliver init first, at their own terminal", e.dir)
	}
	if err != nil {
		return "", errors.New("the delivery key file could not be read. The person looks at its mode: it is the person's own, and 0600")
	}
	s := strings.TrimSuffix(string(b), "\n")
	if e.plain {
		_, err = plainKey(s)
	} else {
		_, err = keyForm(s)
	}
	if err != nil {
		return "", err
	}
	return s, nil
}

// passPrompt is what the client says before it reads the passphrase. It
// names the host first (3.3).
func (e *env) passPrompt(host string) string {
	if host == "" {
		host = "no host yet"
		if _, err := os.Lstat(e.path(hostFile)); err == nil {
			host = "unknown, since the host file does not read"
		}
	}
	return fmt.Sprintf("Host %s. Type the passphrase of the delivery key in %s, then Enter. Type it only at a terminal that no assistant reads, never in a chat:", host, e.dir)
}
