//go:build unix

package tui

import (
	"os"

	"golang.org/x/sys/unix"
)

// termSize is the terminal's size in cells and, where the terminal reports it, in pixels (0 when it doesn't).
func termSize() (cols, rows, xpixel, ypixel int, err error) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdin.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	return int(ws.Col), int(ws.Row), int(ws.Xpixel), int(ws.Ypixel), nil
}
