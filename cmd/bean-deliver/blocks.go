package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nbd-wtf/go-nostr"
)

const (
	blocksFile    = "blocks"
	blocksVersion = "blocks-v1"
	// 65009 bytes before NIP-44 padding. The encoded line can exceed 64 KiB.
	maxBlocks     = 1000
	maxBlocksFile = 128 << 10
)

func deliveryKey(s string) bool {
	return hex64.MatchString(s) && nostr.IsValidPublicKey(s)
}

// Only an absent file means no prior list. Never suggest moving a
// damaged list aside: doing that would enable every blocked sender.
func (e *env) openBlocks(sk, pk string) ([]string, error) {
	path := e.path(blocksFile)
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	fail := fmt.Errorf("cannot read the block list %s. Keep it in place and restore the current copy for this key before reading notices", path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, fail
	}
	ls, err := lines(path, maxBlocksFile)
	if err != nil || len(ls) != 1 || strings.Contains(ls[0], "\r") {
		return nil, fail
	}
	// Authenticate even with init -plain. A local reader with the key
	// can also open or replace this file in that mode.
	plain, err := unseal(sk, pk, ls[0])
	if err != nil {
		return nil, fail
	}
	fields := strings.Split(plain, " ")
	if fields[0] != blocksVersion || len(fields)-1 > maxBlocks {
		return nil, fail
	}
	keys := fields[1:]
	for i, key := range keys {
		if !deliveryKey(key) || (i > 0 && key <= keys[i-1]) {
			return nil, fail
		}
	}
	return keys, nil
}

// writeLines syncs the new file before the rename. Sync the folder
// before telling the person that their choice is on record.
func saveBlocks(dir *os.File, sk, pk string, keys []string) error {
	if len(keys) > maxBlocks {
		return errors.New("this folder already holds 1000 blocks. Nothing changed")
	}
	text := strings.Join(append([]string{blocksVersion}, keys...), " ")
	line, err := seal(sk, pk, text)
	if err != nil || writeLines(filepath.Join(dir.Name(), blocksFile), []string{line}) != nil {
		return errors.New("could not save the block list")
	}
	if err := dir.Sync(); err != nil {
		return errors.New("the block list changed but the folder did not sync. The change might not survive a restart. Check block list before receiving")
	}
	return nil
}

func cmdBlock(e *env, args []string) error {
	if len(args) != 1 || (args[0] != "add" && args[0] != "remove" && args[0] != "list") {
		return useErr("block add, block remove or block list. Enter a full delivery public key only at the prompt")
	}
	if err := e.needKey(); err != nil {
		return err
	}
	unlock, err := e.lockDir()
	if err != nil {
		return err
	}
	defer unlock()
	sk, pk, err := e.openKey(fmt.Sprintf("Local blocks in %s. Enter your delivery passphrase at a private terminal, never in chat:", e.dir))
	if err != nil {
		return err
	}
	keys, err := e.openBlocks(sk, pk)
	if err != nil {
		return err
	}
	if args[0] == "list" {
		for _, key := range keys {
			e.p.line("%s", key)
		}
		return e.p.err
	}
	action := "Block incoming notices from this key, even if pinned. Use the seal signer. A wrap key will not stop the sender."
	if args[0] == "remove" {
		action = "Remove this block. A later receive may fetch pending packages if the key is pinned."
	}
	key, err := e.askFor(fmt.Sprintf("%s Only in %s. Enter the full delivery public key yourself, 64 lower-case hex digits, then Enter:", action, e.dir), true)
	if err != nil {
		return err
	}
	if !deliveryKey(key) {
		return useErr("expected the full delivery public key in lower-case hex. Nothing changed")
	}
	i, exists := slices.BinarySearch(keys, key)
	result := "blocked"
	if args[0] == "add" {
		if exists {
			return errors.New("that key is already blocked in this folder")
		}
		keys = slices.Insert(keys, i, key)
	} else {
		if !exists {
			return errors.New("that key is not blocked in this folder")
		}
		keys = slices.Delete(keys, i, i+1)
		result = "unblocked"
	}
	dir, err := os.Open(e.dir)
	if err != nil {
		return errors.New("could not open the client folder. Nothing changed")
	}
	defer dir.Close()
	if err := saveBlocks(dir, sk, pk, keys); err != nil {
		return err
	}
	e.p.line("block: %s %s for incoming notices in %s only. Pins stay unchanged.", result, key, e.dir)
	return nil
}
