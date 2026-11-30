//go:build linux

// bean's cmd/bean/isatty_linux.go, with no golang.org/x/sys: the flush is a
// call to the kernel too.

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal reports whether f is a terminal: a person who can read what is
// shown and answer, not a script or an AI assistant's tool. It asks the
// kernel. Being a character device is not enough: /dev/null is one too.
func isTerminal(f *os.File) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// The calls that read and set a terminal's modes, for echo.go.
const ioctlGetTermios, ioctlSetTermios = syscall.TCGETS, syscall.TCSETS

// flushInput drops what was typed and not yet read: TCFLSH with TCIFLUSH,
// which is 0. tcflsh is in tcflsh_linux*.go.
func flushInput(fd uintptr) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, tcflsh, 0); errno != 0 {
		return errno
	}
	return nil
}
