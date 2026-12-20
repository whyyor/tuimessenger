package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// lockingScreen is a fake real screen with tcell's cell locks.
type lockingScreen struct {
	*fakeScreen
	locked map[[2]int]bool
	unlock int
}

func (ls *lockingScreen) LockRegion(x, y, w, h int, lock bool) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			if lock {
				ls.locked[[2]int{xx, yy}] = true
			} else if ls.locked[[2]int{xx, yy}] {
				delete(ls.locked, [2]int{xx, yy})
				ls.unlock++
			}
		}
	}
}

// imageComponent draws image id's cells rows r0…r1 (of 3) and 4 columns at x, y+row, like FileMessage.Draw, then
// covers is drawn over it (a menu).
type imageComponent struct {
	id           uint32
	x, y, r0, r1 int
	cover        *[2]int
}

func (c *imageComponent) Draw(screen mauview.Screen) {
	screen.Clear()
	screen.SetContent(0, 0, 'A', nil, tcell.StyleDefault)
	style := tcell.StyleDefault.Foreground(tcell.NewRGBColor(int32(c.id>>16&0xff), int32(c.id>>8&0xff), int32(c.id&0xff)))
	for row := c.r0; row <= c.r1; row++ {
		for col := 0; col < 4; col++ {
			screen.SetContent(c.x+col, c.y+row, messages.Placeholder, []rune{diacritic(row), diacritic(col)}, style)
		}
	}
	if c.cover != nil {
		screen.SetContent(c.cover[0], c.cover[1], 'M', nil, tcell.StyleDefault)
	}
}
func (c *imageComponent) OnKeyEvent(mauview.KeyEvent) bool     { return false }
func (c *imageComponent) OnPasteEvent(mauview.PasteEvent) bool { return false }
func (c *imageComponent) OnMouseEvent(mauview.MouseEvent) bool { return false }

// diacritic is the row/column mark for n, found the way the frame buffer reads it back.
func diacritic(n int) rune {
	for r := rune(0x300); r < 0x1d245; r++ {
		if _, row, _, ok := messages.PlaceholderAt(messages.Placeholder, []rune{r, r}, tcell.NewRGBColor(0, 0, 1)); ok && row == n {
			return r
		}
	}
	panic("no diacritic")
}

type sixelCall struct {
	x, y, col0, row0, cols, rows int
}

var erased []messages.CellRun

func withFakeSixels(t *testing.T) *[]sixelCall {
	var calls []sixelCall
	erased = nil
	oldErase := eraseCells
	eraseCells = func(runs []messages.CellRun) { erased = append(erased, runs...) }
	t.Cleanup(func() { eraseCells = oldErase })
	oldActive, oldWrite := sixelActive, writeSixel
	sixelActive = func() bool { return true }
	writeSixel = func(x, y int, _ uint32, col0, row0, cols, rows int) bool {
		calls = append(calls, sixelCall{x, y, col0, row0, cols, rows})
		return true
	}
	t.Cleanup(func() { sixelActive, writeSixel = oldActive, oldWrite })
	return &calls
}

func frame(root *bufferedRoot, real *lockingScreen) {
	root.Draw(real)
	root.buf.drawSixels(real)
}

func TestSixelPlacement(t *testing.T) {
	calls := withFakeSixels(t)
	real := &lockingScreen{fakeScreen: newFakeScreen(20, 10), locked: map[[2]int]bool{}}
	comp := &imageComponent{id: 7, x: 2, y: 1, r0: 0, r1: 2}
	root := newBufferedRoot(comp)

	frame(root, real)
	if len(*calls) != 1 || (*calls)[0] != (sixelCall{2, 1, 0, 0, 4, 3}) {
		t.Fatalf("first frame drew %+v", *calls)
	}
	if len(real.locked) != 12 {
		t.Errorf("%d cells locked under the image, want 12", len(real.locked))
	}
	if m, _, _, _ := real.GetContent(3, 2); m != ' ' {
		t.Errorf("an image cell holds %q for tcell, want a blank", m)
	}

	*calls = nil
	real.sets = 0
	frame(root, real)
	if len(*calls) != 0 || real.sets != 0 {
		t.Errorf("an unchanged frame drew %d images and %d cells", len(*calls), real.sets)
	}

	// Scrolled down a row: drawn again there, and the old cells unlocked so tcell paints over the old image.
	*calls = nil
	comp.y = 2
	frame(root, real)
	if len(*calls) != 1 || (*calls)[0] != (sixelCall{2, 2, 0, 0, 4, 3}) {
		t.Fatalf("after scrolling drew %+v", *calls)
	}
	if real.unlock == 0 || real.locked[[2]int{2, 1}] {
		t.Error("the image's old top row is still locked")
	}
	// All of the old image goes before the new one is drawn (its lower rows are under the new one too).
	want := []messages.CellRun{{X: 2, Y: 1, N: 4}, {X: 2, Y: 2, N: 4}, {X: 2, Y: 3, N: 4}}
	if len(erased) != len(want) || erased[0] != want[0] || erased[2] != want[2] {
		t.Errorf("erased %+v, want %+v", erased, want)
	}

	// Scrolled half out of view: only the visible rows, cropped.
	*calls = nil
	comp.y, comp.r0 = 0, 1
	frame(root, real)
	if len(*calls) != 1 || (*calls)[0] != (sixelCall{2, 1, 0, 1, 4, 2}) {
		t.Fatalf("partly visible drew %+v", *calls)
	}

	// A menu over part of it: left out (blank) until it's whole again.
	*calls = nil
	comp.cover = &[2]int{3, 2}
	frame(root, real)
	if len(*calls) != 0 || len(root.buf.shownSixels) != 0 {
		t.Errorf("a covered image drew %+v", *calls)
	}
	comp.cover = nil
	frame(root, real)
	if len(*calls) != 1 {
		t.Errorf("uncovered again, drew %+v", *calls)
	}

	// Down to the last row: a sixel there would scroll the terminal.
	*calls = nil
	comp.y, comp.r0 = 7, 0
	frame(root, real)
	if len(*calls) != 0 {
		t.Errorf("an image on the last row drew %+v", *calls)
	}

	// A repaint (the terminal cleared) draws the image again.
	comp.y = 2
	frame(root, real)
	*calls = nil
	RequestRepaint()
	frame(root, real)
	if len(*calls) != 1 {
		t.Errorf("after a repaint drew %+v", *calls)
	}
}

// Without sixels, placeholders go to the terminal untouched: kitty draws them itself.
func TestKittyPlaceholdersPassThrough(t *testing.T) {
	calls := withFakeSixels(t)
	sixelActive = func() bool { return false }
	real := &lockingScreen{fakeScreen: newFakeScreen(20, 10), locked: map[[2]int]bool{}}
	root := newBufferedRoot(&imageComponent{id: 7, x: 2, y: 1, r0: 0, r1: 2})
	frame(root, real)
	if m, _, _, _ := real.GetContent(3, 2); m != messages.Placeholder || len(*calls) != 0 || len(real.locked) != 0 {
		t.Errorf("kitty cell became %q, %d sixels, %d locks", m, len(*calls), len(real.locked))
	}
}

// twoCopies draws image id twice, 4×2 cells at each of at.
type twoCopies struct {
	id uint32
	at [2][2]int
}

func (c *twoCopies) Draw(screen mauview.Screen) {
	screen.Clear()
	style := tcell.StyleDefault.Foreground(tcell.NewRGBColor(int32(c.id>>16&0xff), int32(c.id>>8&0xff), int32(c.id&0xff)))
	for _, at := range c.at {
		for row := 0; row < 2; row++ {
			for col := 0; col < 4; col++ {
				screen.SetContent(at[0]+col, at[1]+row, messages.Placeholder, []rune{diacritic(row), diacritic(col)}, style)
			}
		}
	}
}
func (c *twoCopies) OnKeyEvent(mauview.KeyEvent) bool     { return false }
func (c *twoCopies) OnPasteEvent(mauview.PasteEvent) bool { return false }
func (c *twoCopies) OnMouseEvent(mauview.MouseEvent) bool { return false }

// The same image twice on screen (a sticker sent again) draws both copies, not neither.
func TestSixelSameImageTwice(t *testing.T) {
	for name, at := range map[string][2][2]int{
		"stacked":      {{2, 1}, {2, 5}},
		"side by side": {{1, 1}, {8, 1}},
		"touching":     {{2, 1}, {2, 3}},
	} {
		calls := withFakeSixels(t)
		real := &lockingScreen{fakeScreen: newFakeScreen(20, 10), locked: map[[2]int]bool{}}
		frame(newBufferedRoot(&twoCopies{id: 9, at: at}), real)
		if len(*calls) != 2 {
			t.Errorf("%s: drew %+v, want both copies", name, *calls)
			continue
		}
		for i, c := range *calls {
			if want := (sixelCall{at[i][0], at[i][1], 0, 0, 4, 2}); c != want {
				t.Errorf("%s: copy %d drawn as %+v, want %+v", name, i, c, want)
			}
		}
	}
}
