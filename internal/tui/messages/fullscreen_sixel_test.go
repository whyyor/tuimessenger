package messages

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// A picture that can't be decoded is reported before the chat steps aside, so the viewer never shows a blank screen.
func TestFullscreenSixelBadImage(t *testing.T) {
	if out, err := FullscreenSixel([]byte("not an image"), 80, 24); err == nil || out != nil {
		t.Fatalf("got %d bytes and err %v, want an error and nothing to write", len(out), err)
	}
}

func TestFullscreenSixel(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	img.Set(3, 3, color.RGBA{R: 0xff, A: 0xff})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{80, 24}, {1, 1}, {2, 1}} {
		out, err := FullscreenSixel(buf.Bytes(), size[0], size[1])
		if err != nil {
			t.Fatalf("%v: %v", size, err)
		}
		s := string(out)
		if !strings.HasPrefix(s, "\x1b[?1049h\x1b[?25l\x1b[2J\x1b[") || !strings.Contains(s, "\x1bP") {
			t.Errorf("%v: not a cleared screen with a sixel: %q", size, s[:min(len(s), 40)])
		}
		if strings.Contains(s, "\x1b[0;") || strings.Contains(s, ";0H") || strings.Contains(s, "[-") {
			t.Errorf("%v: cursor placed off screen: %q", size, s[:min(len(s), 40)])
		}
	}
}
