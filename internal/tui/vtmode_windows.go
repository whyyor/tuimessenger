//go:build windows

package tui

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT turns on escape sequences for f's console while the screen is suspended (tcell put the console's own
// mode back), for the image viewer; restore puts the mode back again.
func enableVT(f *os.File) (restore func()) {
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	return func() { _ = windows.SetConsoleMode(h, mode) }
}
