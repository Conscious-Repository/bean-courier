//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"fmt"
	"os"
	"syscall"
)

// lockDir holds an exclusive non-blocking lock on the client's folder, so
// two runs cannot race on uploads, seen-wraps or seen-shares.
func (e *env) lockDir() (func(), error) {
	f, err := os.OpenFile(e.path(lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the lock file %s could not be opened. Nothing was %s", e.path(lockFile), e.verb)
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, fmt.Errorf("another bean-deliver holds %s. Wait for it to finish, then run the command again. Nothing was %s", e.dir, e.verb)
	}
	return func() { f.Close() }, nil
}
