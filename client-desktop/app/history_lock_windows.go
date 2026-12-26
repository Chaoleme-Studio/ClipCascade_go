//go:build windows

package app

import (
	"os"

	"golang.org/x/sys/windows"
)

func lockHistory(file *os.File) error {
	overlap := windows.Overlapped{}
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlap)
}

func unlockHistory(file *os.File) {
	overlap := windows.Overlapped{}
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlap)
}
