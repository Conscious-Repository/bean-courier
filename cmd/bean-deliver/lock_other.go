//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package main

func (e *env) lockDir() (func(), error) { return func() {}, nil }
