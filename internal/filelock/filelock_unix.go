//go:build unix

package filelock

import (
	"os"
	"syscall"
)

// TryLock locks f exclusively, or returns ErrLocked at once if another process holds it.
func TryLock(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if err == syscall.EWOULDBLOCK {
			return ErrLocked
		}
		return err
	}
	return nil
}
