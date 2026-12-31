package messages

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/whyyor/tuimessenger/internal/tui/config"
)

// A photo's box has the photo's shape whatever the terminal's line height; a taller box left gaps above and below it.
func TestPhotoBoxFitsPhoto(t *testing.T) {
	out, err := os.Create(filepath.Join(t.TempDir(), "tty"))
	if err != nil {
		t.Fatal(err)
	}
	kittyTTYOnce.Do(func() {})
	oldTTY, oldSize, oldActive := kittyTTY, cellSize, activeGraphics.Load()
	kittyTTY = out
	defer func() {
		kittyTTY, cellSize = oldTTY, oldSize
		activeGraphics.Store(oldActive)
		_ = out.Close()
	}()
	for _, cell := range [][2]int{{10, 20}, {20, 50}, {9, 17}, {12, 30}} {
		cellSize = func() (int, int) { return cell[0], cell[1] }
		for _, img := range [][2]int{{1200, 1600}, {1600, 1200}, {752, 1280}, {1000, 1000}, {4000, 300}} {
			for _, width := range []int{80, 30, 2} {
				msg := &FileMessage{imgW: img[0], imgH: img[1], kittyPNG: []byte{1}}
				msg.CalculateBuffer(config.UserPreferences{ImageProtocol: "kitty"}, width, &UIMessage{})
				cols, rows := msg.kittyCols, msg.kittyRows
				if cols < 1 || rows < 1 || cols > max(width-2, 1) || cols > photoMaxCols || rows > photoMaxRows {
					t.Fatalf("cell %v, image %v, width %d: box %dx%d", cell, img, width, cols, rows)
				}
				if width == 2 {
					continue // no room to keep the shape
				}
				// The picture as wide as its box: what's left over is under a row.
				if gap := float64(rows*cell[1]) - float64(cols*cell[0]*img[1])/float64(img[0]); gap >= float64(cell[1]) {
					t.Errorf("cell %v, image %v, width %d: box %dx%d leaves %.0f px blank", cell, img, width, cols, rows, gap)
				}
			}
		}
	}
}
