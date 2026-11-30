//go:build linux && (386 || amd64 || arm)

package main

// The package syscall names no TCFLSH here. Its value is that of the
// generic ioctls of Linux.
const tcflsh = 0x540B
