//go:build !windows

package app

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockHistory(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX)
}

func unlockHistory(file *os.File) {
	_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
