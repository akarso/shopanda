//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"io"

	"golang.org/x/sys/unix"
)

// isTerminal reports whether fd is a terminal.
func isTerminal(fd int) bool {
	_, err := unix.IoctlGetTermios(fd, ttyGetAttr)
	return err == nil
}

// readLineNoEcho turns terminal echo off, reads one line from r, and
// restores the terminal settings.
func readLineNoEcho(fd int, r io.Reader) (string, error) {
	old, err := unix.IoctlGetTermios(fd, ttyGetAttr)
	if err != nil {
		return "", err
	}
	quiet := *old
	quiet.Lflag &^= unix.ECHO
	quiet.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, ttySetAttr, &quiet); err != nil {
		return "", err
	}
	defer unix.IoctlSetTermios(fd, ttySetAttr, old)
	return readOneLine(r)
}
