//go:build windows

package filelock

import (
	"os"

	"golang.org/x/sys/windows"
)

// TryLock locks f exclusively, or returns ErrLocked at once if another process holds it.
func TryLock(f *os.File) error {
	// Lock one byte far past any real content: the lock is advisory for us, and a lock on byte 0 would stop
	// another process from even reading the file.
	ol := &windows.Overlapped{Offset: 0xFFFFFFFE, OffsetHigh: 0x7FFFFFFF}
	err := windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err == windows.ERROR_LOCK_VIOLATION || err == windows.ERROR_IO_PENDING {
		return ErrLocked
	}
	return err
}
