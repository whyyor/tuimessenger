package messages

import "testing"

func TestPickGraphics(t *testing.T) {
	cases := []struct {
		pref              string
		tty, kitty, sixel bool
		inline, viewer    graphics
	}{
		{"auto", true, true, false, graphicsKitty, graphicsKitty},
		{"auto", true, false, true, graphicsSixel, graphicsSixel},
		{"auto", true, false, false, graphicsNone, graphicsNone},
		{"kitty", true, false, false, graphicsKitty, graphicsKitty},
		{"sixel", true, true, false, graphicsSixel, graphicsSixel},
		// Plain inline images still get the full-screen viewer the terminal can draw.
		{"ansi", true, true, false, graphicsNone, graphicsKitty},
		{"off", true, false, true, graphicsNone, graphicsSixel},
		{"ansi", true, false, false, graphicsNone, graphicsNone},
		{"kitty", false, true, true, graphicsNone, graphicsNone},
	}
	for _, c := range cases {
		if got := pickGraphics(c.pref, c.tty, c.kitty, c.sixel); got != c.inline {
			t.Errorf("pickGraphics(%q, tty=%v kitty=%v sixel=%v) = %v, want %v", c.pref, c.tty, c.kitty, c.sixel, got, c.inline)
		}
		if got := pickViewerGraphics(c.pref, c.tty, c.kitty, c.sixel); got != c.viewer {
			t.Errorf("pickViewerGraphics(%q, tty=%v kitty=%v sixel=%v) = %v, want %v", c.pref, c.tty, c.kitty, c.sixel, got, c.viewer)
		}
	}
}

// Asking what the viewer can use mustn't switch how inline images are drawn.
func TestViewerQueriesLeaveActiveGraphics(t *testing.T) {
	orig := activeGraphics.Load()
	t.Cleanup(func() { activeGraphics.Store(orig) })
	const marker = graphics(99) // never picked, so any store shows
	activeGraphics.Store(int32(marker))
	KittyUsable("kitty")
	SixelUsable("sixel")
	if g := graphics(activeGraphics.Load()); g != marker {
		t.Fatalf("active graphics changed to %v", g)
	}
}
