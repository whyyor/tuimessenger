//go:build darwin || linux

package messages

import "golang.org/x/sys/unix"

// sixelCellSize is the pixel size of a character cell, as the terminal reports it; 10×20 (the VT340's, which
// terminals that don't report one usually assume) when it doesn't.
func sixelCellSize() (w, h int) {
	if tty := kittyTTYFile(); tty != nil {
		if ws, err := unix.IoctlGetWinsize(int(tty.Fd()), unix.TIOCGWINSZ); err == nil &&
			ws.Col > 0 && ws.Row > 0 && ws.Xpixel > 0 && ws.Ypixel > 0 {
			return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
		}
	}
	return 10, 20
}
