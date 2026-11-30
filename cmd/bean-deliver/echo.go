//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

// A copy of bean's cmd/bean/echo.go, with the name of the program changed.

package main

import (
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"unsafe"
)

// echoOff turns off the echo of the terminal f, by a call to the kernel,
// and never by the stty program from the PATH. The returned function puts
// the echo back. SIGINT and SIGTERM put it back too, before bean-deliver exits. A
// kill cannot.
func echoOff(f *os.File) (func(), error) {
	fd := f.Fd()
	return hideInput(
		func(t *syscall.Termios) error { return termios(fd, ioctlGetTermios, t) },
		func(t *syscall.Termios) error { return termios(fd, ioctlSetTermios, t) },
	)
}

func termios(fd, op uintptr, t *syscall.Termios) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, op, uintptr(unsafe.Pointer(t))); errno != 0 {
		return errno
	}
	return nil
}

// errEchoOn is a terminal whose echo did not go off.
var errEchoOn = errors.New("the echo did not go off")

// echoSignals end bean-deliver at the prompt. Each puts the echo back first, and
// bean-deliver exits as the signal would have ended it: 128 and its number.
var echoSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

// hideInput turns the echo off with get and set, and reads the modes back:
// echo that is still on is an error, and the modes are put back. The line
// stays a line: the terminal still edits it, and Ctrl-C still stops bean-deliver.
// The signals are caught before the echo goes off, so none comes between.
func hideInput(get, set func(*syscall.Termios) error) (func(), error) {
	var old syscall.Termios
	if err := get(&old); err != nil {
		return nil, err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, echoSignals...)
	done := make(chan struct{})
	var once sync.Once
	restore := func() { once.Do(func() { set(&old) }) }
	end := func() {
		signal.Stop(sig)
		close(done)
		restore()
	}
	go func() {
		select {
		case s := <-sig:
			restore()
			os.Stderr.WriteString("\n")
			os.Exit(128 + int(s.(syscall.Signal)))
		case <-done:
		}
	}()
	quiet := old
	quiet.Lflag &^= syscall.ECHO
	if err := set(&quiet); err != nil {
		end()
		return nil, err
	}
	var now syscall.Termios
	if err := get(&now); err != nil || now.Lflag&syscall.ECHO != 0 {
		end()
		return nil, errEchoOn
	}
	return end, nil
}
