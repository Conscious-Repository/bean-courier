package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const publicState = "open-v1"

var stateDirs = []string{"tmp", "wraps", "blobs", "uploads"}

// Never put a second instance inside an existing store. In particular,
// another program sweeps tmp on startup. Resolve existing parents first.
func separateState(dir string) error {
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	p := root
	for {
		_, err := os.Lstat(p)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) || filepath.Dir(p) == p {
			return err
		}
		p = filepath.Dir(p)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	if p == root {
		// A new parent must never sweep an existing child store.
		if _, err := os.Lstat(filepath.Join(real, "lock")); os.IsNotExist(err) {
			if entries, err := os.ReadDir(real); err != nil || len(entries) != 0 {
				return fmt.Errorf("new state needs an empty folder")
			}
		}
		real = filepath.Dir(real)
	}
	for ; filepath.Dir(real) != real; real = filepath.Dir(real) {
		fi, err := os.Lstat(filepath.Join(real, "lock"))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		// A regular lock can be the only trace of an interrupted start.
		if err == nil && fi.Mode().IsRegular() {
			return fmt.Errorf("keep state folders separate, never nested")
		}
	}
	return nil
}

// The lock remains at the root in both modes. Its marker and the
// disjoint data path guard against a mode change, even after a restart.
// No sweep starts until the layout has been checked under this lock.
func statePath(dir string, lock *os.File, open bool) (string, error) {
	// A parent may have claimed its root after our initial check.
	if err := separateState(dir); err != nil {
		return "", err
	}
	info, err := lock.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("state lock must be a regular file")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	fresh := len(entries) == 1 && info.Size() == 0
	inner := filepath.Join(dir, publicState)
	if open {
		if err := openLayout(dir, inner, entries, lock, fresh); err != nil {
			return "", err
		}
		dir = inner
	} else if _, err := os.Lstat(inner); !os.IsNotExist(err) || info.Size() != 0 {
		return "", fmt.Errorf("this is not a private state folder")
	}
	// Missing uploads must never look like zero live uploads. Validate
	// every managed directory before the first sweep can remove anything.
	for _, d := range stateDirs {
		path := filepath.Join(dir, d)
		if fresh {
			if err := os.Mkdir(path, 0700); err != nil {
				return "", err
			}
		}
		if fi, e := os.Lstat(path); e != nil || !fi.IsDir() {
			return "", fmt.Errorf("expected a state directory for %s", d)
		}
		if err := checkTree(path, d == "wraps" || d == "uploads"); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// Old versions could nest a store below another. Only wraps and uploads
// have subdirectories, one level deep. Check before cleaning stray names.
func checkTree(root string, subdirs bool) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		if entry.Name() == "lock" || (entry.IsDir() && (!subdirs || filepath.Dir(path) != root)) {
			return fmt.Errorf("unexpected directory or lock in state, check for a nested store")
		}
		return nil
	})
}

func openLayout(dir, inner string, entries []os.DirEntry, lock *os.File, fresh bool) error {
	const marker = publicState + "\n"
	if fresh {
		if _, err := lock.WriteString(marker); err != nil {
			return err
		}
		if err := lock.Sync(); err != nil {
			return err
		}
		if err := os.Mkdir(inner, 0700); err != nil {
			return err
		}
		syncDir(dir)
	}
	var b [len(marker)]byte
	if info, err := lock.Stat(); err != nil || info.Size() != int64(len(marker)) {
		return fmt.Errorf("open mode needs a fresh state folder")
	}
	if _, err := lock.ReadAt(b[:], 0); err != nil || string(b[:]) != marker {
		return fmt.Errorf("open mode needs a fresh state folder")
	}
	for _, e := range entries {
		if e.Name() != "lock" && e.Name() != publicState {
			return fmt.Errorf("open mode refuses mixed state")
		}
	}
	if fi, err := os.Lstat(inner); err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("invalid open state folder")
	}
	if _, err := os.Lstat(filepath.Join(inner, "lock")); !os.IsNotExist(err) {
		return fmt.Errorf("another store inside open state")
	}
	return nil
}

func openStore(dir string, lim Limits, now func() time.Time, lg *log.Logger, open bool) (s *Store, err error) {
	dir = filepath.Clean(dir)
	if err := separateState(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("the state folder must be for its owner only: chmod 700 it")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			lock.Close()
		}
	}()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil, fmt.Errorf("another program holds the state folder")
	}
	dir, err = statePath(dir, lock, open)
	if err != nil {
		return nil, err
	}
	s = &Store{dir: dir, lim: lim, now: now, log: lg, lock: lock}
	if err = s.Sweep(true); err != nil {
		return nil, fmt.Errorf("cannot check stored files at startup")
	}
	return s, nil
}
