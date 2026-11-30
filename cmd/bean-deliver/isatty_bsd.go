//go:build darwin || freebsd || netbsd || openbsd || dragonfly

// A copy of bean's cmd/bean/isatty_bsd.go.

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal reports whether f is a terminal: see isatty_linux.go.
func isTerminal(f *os.File) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGETA), uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// The calls that read and set a terminal's modes, for echo.go.
const ioctlGetTermios, ioctlSetTermios = syscall.TIOCGETA, syscall.TIOCSETA

// flushInput drops what was typed and not yet read: TIOCFLUSH with FREAD.
func flushInput(fd uintptr) error {
	what := int32(1)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&what))); errno != 0 {
		return errno
	}
	return nil
}
