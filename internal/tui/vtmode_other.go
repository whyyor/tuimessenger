//go:build !windows

package tui

import "os"

// enableVT does nothing outside Windows: terminals always read escape sequences.
func enableVT(*os.File) (restore func()) {
	return func() {}
}
