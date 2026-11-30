//go:build linux && !(386 || amd64 || arm)

package main

import "syscall"

const tcflsh = syscall.TCFLSH
