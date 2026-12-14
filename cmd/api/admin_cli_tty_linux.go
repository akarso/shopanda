//go:build linux

package main

import "golang.org/x/sys/unix"

const (
	ttyGetAttr = unix.TCGETS
	ttySetAttr = unix.TCSETS
)
