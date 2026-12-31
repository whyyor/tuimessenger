package tui

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// Swapped in tests.
var (
	drawCellImage = messages.DrawCellImage
	imagesUsable  = messages.ImagesUsable
)

// avatarTTF is JetBrains Mono Bold, the default font of Ghostty: a picture can't use the terminal's own font. Only
// capital letters and #, see THIRD_PARTY_NOTICES.md.
//
//go:embed fonts/avatar.ttf
var avatarTTF []byte

var avatarFont = sync.OnceValue(func() *sfnt.Font {
	f, err := opentype.Parse(avatarTTF)
	if err != nil {
		return nil
	}
	return f
})

// avatarFontHas says whether our font can write these letters (Latin, Greek and Cyrillic; not Hindi or Chinese).
func avatarFontHas(letters string) bool {
	f := avatarFont()
	if f == nil {
		return false
	}
	var buf sfnt.Buffer
	for _, r := range letters {
		if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
			return false
		}
	}
	return true
}

// drawAvatarImage draws the tile as a picture, as text can't sit halfway between its two rows. False when it can't.
func drawAvatarImage(screen mauview.Screen, protocol string, x, y int, letters string, tile, text, behind tcell.Color) bool {
	if !avatarFontHas(letters) {
		return false
	}
	cellW, cellH := messages.CellSize()
	key := fmt.Sprintf("avatar:%s:%06x:%06x:%dx%d", letters, tile.Hex(), text.Hex(), cellW, cellH)
	return drawCellImage(screen, protocol, key, x, y, avatarWidth, avatarHeight, behind, func() []byte {
		return avatarPNG(letters, tile, text, cellW, cellH)
	})
}

// avatarGap is the see-through part above and below a tile, in percent of a row (half of that in Ctrl+k's one row).
const avatarGap = 17

// avatarCanvas is an empty, see-through picture for a tile and the part of it the tile takes. Small cells are doubled,
// which keeps letters sharp where the terminal scales the picture up.
func avatarCanvas(cols, rows, cellW, cellH int) (*image.NRGBA, image.Rectangle) {
	for cellW < 16 {
		cellW, cellH = cellW*2, cellH*2
	}
	w, h, gap := cols*cellW, rows*cellH, cellH*rows*avatarGap/avatarHeight/100
	return image.NewNRGBA(image.Rect(0, 0, w, h)), image.Rect(0, gap, w, h-gap)
}

// avatarPNG is a tile with its letters in the exact middle, as large as the terminal's own text.
func avatarPNG(letters string, tile, text tcell.Color, cellW, cellH int) []byte {
	img, square := avatarCanvas(avatarWidth, avatarHeight, cellW, cellH)
	// A letter is 0.6 of the size wide: one cell, like the terminal's own text.
	face, err := opentype.NewFace(avatarFont(), &opentype.FaceOptions{Size: float64(img.Bounds().Dx()/avatarWidth) / 0.6, DPI: 72})
	if err != nil {
		return nil
	}
	defer face.Close()
	draw.Draw(img, square, image.NewUniform(rgbaOf(tile)), image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Src: image.NewUniform(rgbaOf(text)), Face: face}
	d.Dot = fixed.Point26_6{
		X: (fixed.I(img.Bounds().Dx()) - d.MeasureString(letters)) / 2,
		Y: (fixed.I(img.Bounds().Dy()) + face.Metrics().CapHeight) / 2,
	}
	d.DrawString(letters)
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}

func rgbaOf(c tcell.Color) color.RGBA {
	r, g, b := c.TrueColor().RGB()
	return color.RGBA{uint8(r), uint8(g), uint8(b), 0xff}
}
