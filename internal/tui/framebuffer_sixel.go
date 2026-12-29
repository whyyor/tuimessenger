package tui

import (
	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// Swapped in tests: whether images are sixels, and drawing one.
var (
	sixelActive = messages.SixelActive
	writeSixel  = messages.WriteSixel
	eraseCells  = messages.EraseCells
)

// sixelPlacement is part of an image drawn at a place on screen: the image's cells col0…col0+cols, row0…row0+rows at
// screen cell x, y.
type sixelPlacement struct {
	id                     uint32
	x, y                   int
	col0, row0, cols, rows int
}

// AfterShow draws the sixel images once tcell has shown the frame they go on (termapp calls it).
func (br *bufferedRoot) AfterShow(screen tcell.Screen) {
	br.buf.drawSixels(screen)
}

// placeSixels finds the images in the frame: each block of placeholder cells (see messages.PlaceholderAt) becomes a
// placement and its cells blanks. An image only partly visible is cropped; one with something drawn over part of it
// (a menu) or reaching the last row (a sixel there would scroll the screen) is left out until it's whole again.
func (fb *frameBuffer) placeSixels() {
	type block struct {
		minX, minY, maxX, maxY int
		dx, dy, n              int
	}
	// The same image can be on screen twice (a sticker sent again): each copy is its own block, told apart by where
	// the image's first cell would be.
	type blockKey struct {
		id     uint32
		dx, dy int
	}
	var blocks map[blockKey]*block
	var order []blockKey
	clear(fb.imageCell)
	for i := range fb.cells {
		c := &fb.cells[i]
		if c.main != messages.Placeholder {
			continue
		}
		x, y := i%fb.w, i/fb.w
		fg, _, _ := c.style.Decompose()
		id, row, col, ok := messages.PlaceholderAt(c.main, c.comb, fg)
		*c = frameCell{main: ' ', style: c.style.Foreground(tcell.ColorDefault)}
		if !ok {
			continue
		}
		if blocks == nil {
			blocks = map[blockKey]*block{}
		}
		key := blockKey{id, x - col, y - row}
		b := blocks[key]
		if b == nil {
			b = &block{minX: x, minY: y, maxX: x, maxY: y, dx: key.dx, dy: key.dy}
			blocks[key] = b
			order = append(order, key)
		}
		b.minX, b.minY, b.maxX, b.maxY = min(b.minX, x), min(b.minY, y), max(b.maxX, x), max(b.maxY, y)
		b.n++
	}
	for _, key := range order {
		b, id := blocks[key], key.id
		cols, rows := b.maxX-b.minX+1, b.maxY-b.minY+1
		if b.n != cols*rows || b.maxY >= fb.h-1 {
			continue
		}
		p := sixelPlacement{id: id, x: b.minX, y: b.minY, col0: b.minX - b.dx, row0: b.minY - b.dy, cols: cols, rows: rows}
		fb.placements = append(fb.placements, p)
		for y := b.minY; y <= b.maxY; y++ {
			for x := b.minX; x <= b.maxX; x++ {
				fb.imageCell[y*fb.w+x] = int32(len(fb.placements))
			}
		}
	}
}

// drawSixels draws the images placed this frame that aren't on screen yet, then locks their cells so tcell never
// draws over them (and unlocking them later makes tcell repaint them, which wipes the image).
func (fb *frameBuffer) drawSixels(screen cellLocker) {
	for _, p := range fb.pendingSixels {
		if !writeSixel(p.x, p.y, p.id, p.col0, p.row0, p.cols, p.rows) {
			continue
		}
		screen.LockRegion(p.x, p.y, p.cols, p.rows, true)
		for y := p.y; y < p.y+p.rows; y++ {
			for x := p.x; x < p.x+p.cols; x++ {
				fb.locked[y*fb.w+x] = true
				fb.sixelLocked[y*fb.w+x] = true
			}
		}
		if fb.shownSixels == nil {
			fb.shownSixels = map[sixelPlacement]bool{}
		}
		fb.shownSixels[p] = true
	}
	fb.pendingSixels = fb.pendingSixels[:0]
}
