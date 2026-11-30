//go:build !linux

package main

// noatime is Linux's. Elsewhere the operator mounts the state folder with
// noatime.
const noatime = 0
