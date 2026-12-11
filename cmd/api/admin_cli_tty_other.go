//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"errors"
	"io"
)

// isTerminal is false here: use --password-stdin on this platform.
func isTerminal(int) bool { return false }

func readLineNoEcho(int, io.Reader) (string, error) {
	return "", errors.New("no-echo prompt not supported on this platform; use --password-stdin")
}
