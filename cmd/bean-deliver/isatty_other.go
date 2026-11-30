//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

// A copy of bean's cmd/bean/isatty_other.go.

package main

import (
	"errors"
	"os"
)

// isTerminal reports whether f is a terminal. Where the kernel cannot be
// asked, nothing is taken for one, and no command asks anything.
func isTerminal(f *os.File) bool { return false }

func echoOff(*os.File) (func(), error) { return nil, errors.New("no terminal modes on this system") }

func flushInput(uintptr) error { return errors.New("no terminal modes on this system") }
