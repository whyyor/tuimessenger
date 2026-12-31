package messages

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// A small picture is made and sent once, drawn as cells the terminal fills in, and sent again after it was lost.
func TestDrawCellImage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("keeps the fake tty open, which Windows won't let TempDir delete")
	}
	out, err := os.Create(filepath.Join(t.TempDir(), "tty"))
	if err != nil {
		t.Fatal(err)
	}
	kittyTTYOnce.Do(func() {})
	oldTTY, oldActive := kittyTTY, activeGraphics.Load()
	kittyTTY = out
	t.Cleanup(func() { kittyTTY = oldTTY; activeGraphics.Store(oldActive); _ = out.Close() })
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(12, 4)
	made := 0
	draw := func(protocol, key string) bool {
		return DrawCellImage(sim, protocol, key, 3, 1, 4, 2, tcell.ColorRed, func() []byte { made++; return []byte("png") })
	}
	if draw("ansi", "a") || made != 0 {
		t.Fatal("without images the caller draws text")
	}
	if !draw("kitty", "a") || !draw("kitty", "a") || made != 1 {
		t.Fatalf("made %d times, want once", made)
	}
	id := kittyImageFor("a").id
	for y := range 2 {
		for x := range 4 {
			r, comb, style, _ := sim.GetContent(3+x, 1+y)
			fg, bg, _ := style.Decompose()
			if gotID, row, col, ok := PlaceholderAt(r, comb, fg); !ok || gotID != id || row != y || col != x || bg != tcell.ColorRed {
				t.Errorf("cell %d,%d: image %d, row %d, column %d, %v", x, y, gotID, row, col, bg)
			}
		}
	}
	ForgetKittyImages()
	if !draw("kitty", "a") || made != 2 {
		t.Errorf("made %d times, want again after the terminal lost it", made)
	}
	if data, _ := os.ReadFile(out.Name()); strings.Count(string(data), "a=t,") != 2 {
		t.Errorf("sent: %q", data)
	}
	if DrawCellImage(sim, "kitty", "b", 0, 0, 4, 2, tcell.ColorRed, func() []byte { return nil }) {
		t.Error("no picture, no cells")
	}
}

// Sixels are sized for the terminal's cells: after a zoom the picture is made anew rather than failing.
func TestDrawCellImageSixelZoom(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	kittyTTYOnce.Do(func() {})
	oldTTY, oldSize, oldActive := kittyTTY, cellSize, activeGraphics.Load()
	out, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	kittyTTY = out
	t.Cleanup(func() {
		sixelJobs.Wait()
		kittyTTY, cellSize = oldTTY, oldSize
		activeGraphics.Store(oldActive)
		_ = out.Close()
	})
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	made := 0
	draw := func() bool {
		return DrawCellImage(sim, "sixel", "zoom", 0, 0, 4, 2, tcell.ColorRed, func() []byte { made++; return []byte("png") })
	}
	cellSize = func() (int, int) { return 10, 20 }
	if !draw() || made != 1 {
		t.Fatalf("made %d", made)
	}
	sixelJobs.Wait()
	cellSize = func() (int, int) { return 14, 28 }
	if !draw() || made != 2 {
		t.Errorf("after a zoom: made %d, want 2", made)
	}
}
