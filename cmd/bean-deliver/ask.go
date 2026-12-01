package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// A passphrase, the host's address and the identity words come from the
// terminal only (3.8): never from an argument, a variable, a file or a
// descriptor. A test passes its answers to run, through env.ask.

// maxLine is the longest line that is read, as in bean. On macOS a line
// of 1024 bytes or more does not end at Enter.
const maxLine = 1000

var (
	errNoTerminal = errors.New("no terminal")
	errNoEcho     = errors.New("no echo")
	errLong       = errors.New("too long")
	errNoLine     = errors.New("no line end")
)

// stdin is the one buffered reader of standard input.
var stdin = bufio.NewReader(os.Stdin)

// askTerminal asks on standard error, and reads one line. hidden turns
// the echo off, and drops what was typed before the prompt. With no
// terminal it asks nothing and reads nothing.
func askTerminal(prompt string, hidden bool) (string, error) {
	if !isTerminal(os.Stdin) || !isTerminal(os.Stderr) {
		return "", errNoTerminal
	}
	restore := func() {}
	if hidden {
		r, err := echoOff(os.Stdin)
		if err != nil {
			return "", errNoEcho
		}
		if flushInput(os.Stdin.Fd()) != nil {
			r()
			return "", errNoEcho
		}
		// Drop any buffered lines from an earlier prompt too, such as a
		// second line pasted after the host's address.
		stdin.Reset(os.Stdin)
		restore = r
	}
	fmt.Fprintln(os.Stderr, prompt)
	line, _ := stdin.ReadString('\n')
	if hidden {
		restore()
		fmt.Fprintln(os.Stderr)
	}
	if !strings.HasSuffix(line, "\n") {
		return "", errNoLine
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) > maxLine {
		return "", errLong
	}
	return line, nil
}

// terminalErr gives the words for a line that was not read.
func terminalErr(err error) error {
	switch err {
	case errNoTerminal:
		return errors.New("nothing was done: this command asks at a terminal, and there is none. The person runs it at their own terminal, and redirects neither standard input nor standard error. No flag takes an answer")
	case errNoEcho:
		return errors.New("nothing was done: what you type could not be hidden on this terminal. Run the command at another terminal")
	case errNoLine:
		return errors.New("nothing was done: the line ended before Enter. Run the command again")
	case errLong:
		return fmt.Errorf("nothing was done: the line is longer than %d bytes, and a terminal can cut such a line", maxLine)
	}
	return err
}
