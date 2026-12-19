//go:build windows

package tui

import (
	"os"

	"golang.org/x/term"
)

// termSize is the console's size in cells; Windows consoles don't report pixels, so those are 0.
func termSize() (cols, rows, xpixel, ypixel int, err error) {
	cols, rows, err = term.GetSize(int(os.Stdout.Fd()))
	return cols, rows, 0, 0, err
}
