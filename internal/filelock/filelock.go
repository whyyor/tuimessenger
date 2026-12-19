// Package filelock takes an exclusive, non-blocking lock on an open file: flock on Unix, LockFileEx on Windows.
// The lock goes away when the file is closed or the process exits.
package filelock

import "errors"

// ErrLocked means another process holds the lock.
var ErrLocked = errors.New("file is locked by another process")
