//go:build !darwin && !linux

package messages

// sixelCellSize is 10×20: Windows Terminal scales sixels to that cell size (the VT340's) whatever the font, and
// Windows consoles have no way to report pixels anyway.
func sixelCellSize() (w, h int) {
	return 10, 20
}
