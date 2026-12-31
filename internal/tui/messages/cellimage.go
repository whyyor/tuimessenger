package messages

import (
	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
)

// CellSize is the pixel size of a character cell (10×20 when the terminal doesn't say).
func CellSize() (w, h int) {
	return cellSize()
}

// ImagesUsable says whether DrawCellImage can draw here, for this image_protocol setting.
func ImagesUsable(protocolPref string) bool {
	return kittyUsable(protocolPref)
}

// DrawCellImage draws a small picture over cols×rows cells at x, y, on the colour back. key names the picture: makePNG
// only runs when the terminal doesn't have it yet. False when images can't be drawn here, so the caller draws text.
func DrawCellImage(screen mauview.Screen, protocolPref, key string, x, y, cols, rows int, back tcell.Color, makePNG func() []byte) bool {
	if !kittyUsable(protocolPref) {
		return false
	}
	img := kittyImageFor(key)
	if !(kittyTransmitted(key) && graphicsEnsurePlaced(img, nil, cols, rows)) {
		data := makePNG()
		if !graphicsEnsurePlaced(img, data, cols, rows) {
			return false
		}
	}
	drawPlaceholders(screen, img, x, y, cols, rows, tcell.StyleDefault.Background(back))
	return true
}

// drawPlaceholders writes an image's cells: the foreground colour carries its ID, the diacritics each cell's row and
// column in it.
func drawPlaceholders(screen mauview.Screen, img *kittyImage, x, y, cols, rows int, style tcell.Style) {
	style = style.Foreground(tcell.NewRGBColor(int32(img.id>>16&0xff), int32(img.id>>8&0xff), int32(img.id&0xff)))
	for row := range rows {
		for col := range cols {
			screen.SetContent(x+col, y+row, kittyPlaceholder, []rune{kittyRowColDiacritics[row], kittyRowColDiacritics[col]}, style)
		}
	}
}
