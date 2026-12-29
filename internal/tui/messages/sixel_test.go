package messages

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"regexp"
	"strconv"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// decodeSixel is a small sixel reader for the tests: the colour index of every pixel drawn, -1 where none was.
func decodeSixel(t *testing.T, data []byte) (pix [][]int, w, h int) {
	t.Helper()
	m := regexp.MustCompile(`^\x1bP0;1;0q"1;1;(\d+);(\d+)`).FindSubmatch(data)
	if m == nil || !bytes.HasSuffix(data, []byte("\x1b\\")) {
		t.Fatalf("not a sixel image: %q", data[:min(len(data), 40)])
	}
	w, _ = strconv.Atoi(string(m[1]))
	h, _ = strconv.Atoi(string(m[2]))
	pix = make([][]int, h)
	for y := range pix {
		pix[y] = make([]int, w)
		for x := range pix[y] {
			pix[y][x] = -1
		}
	}
	body := data[len(m[0]) : len(data)-2]
	x, band, cur := 0, 0, 0
	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case c == '#':
			j := i + 1
			for j < len(body) && (body[j] >= '0' && body[j] <= '9' || body[j] == ';') {
				j++
			}
			fields := bytes.Split(body[i+1:j], []byte(";"))
			cur, _ = strconv.Atoi(string(fields[0]))
			i = j - 1
		case c == '$':
			x = 0
		case c == '-':
			x, band = 0, band+1
		case c == '!':
			j := i + 1
			for body[j] >= '0' && body[j] <= '9' {
				j++
			}
			n, _ := strconv.Atoi(string(body[i+1 : j]))
			for k := 0; k < n; k++ {
				put(pix, x+k, band, cur, body[j]-'?')
			}
			x += n
			i = j
		case c >= '?' && c <= '~':
			put(pix, x, band, cur, c-'?')
			x++
		default:
			t.Fatalf("unexpected byte %q in sixel data", c)
		}
	}
	return pix, w, h
}

func put(pix [][]int, x, band, color int, bits byte) {
	for k := 0; k < 6; k++ {
		if bits&(1<<k) != 0 && band*6+k < len(pix) && x < len(pix[0]) {
			pix[band*6+k][x] = color
		}
	}
}

func testImage(w, h int) *image.Paletted {
	pal := make(color.Palette, 256)
	for i := range pal {
		pal[i] = color.RGBA{uint8(i), uint8(255 - i), uint8(i * 7), 255}
	}
	img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	r := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = []uint8{3, 3, 3, 3, 9, 40, transparentIndex}[r.Intn(7)] // runs, a few colours, holes
	}
	return img
}

func TestEncodeSixelRoundTrip(t *testing.T) {
	img := testImage(23, 13) // 13 rows: two full bands and a partial one
	for _, r := range []image.Rectangle{img.Bounds(), image.Rect(5, 2, 17, 11)} {
		pix, w, h := decodeSixel(t, encodeSixel(img, r))
		if w != r.Dx() || h != r.Dy() {
			t.Fatalf("%v: size %dx%d", r, w, h)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				want := int(img.ColorIndexAt(r.Min.X+x, r.Min.Y+y))
				if want == transparentIndex {
					want = -1
				}
				if pix[y][x] != want {
					t.Fatalf("%v: pixel %d,%d is %d, want %d", r, x, y, pix[y][x], want)
				}
			}
		}
	}
}

func TestEncodeSixelDefinesOnlyUsedColours(t *testing.T) {
	data := encodeSixel(testImage(8, 6), image.Rect(0, 0, 8, 6))
	defs := regexp.MustCompile(`#(\d+);2;`).FindAllSubmatch(data, -1)
	if len(defs) != 3 { // 3, 9 and 40; never the transparent one
		t.Errorf("%d colours defined, want 3", len(defs))
	}
	if bytes.HasSuffix(data, []byte("-\x1b\\")) {
		t.Error("a trailing band break would move the cursor one more line")
	}
}

func TestSixelPalettize(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := color.NRGBA{200, 30, 30, 255}
			if x >= 20 {
				c = color.NRGBA{0, 0, 255, 0} // see-through half
			}
			src.SetNRGBA(x, y, c)
		}
	}
	pix, blended := sixelPalettize(src, color.RGBA{A: 0xff})
	if blended {
		t.Error("only solid and see-through pixels, but reported as mixed with the background")
	}
	if len(pix.Palette) != 256 {
		t.Fatalf("palette of %d", len(pix.Palette))
	}
	if i := pix.ColorIndexAt(30, 10); i != transparentIndex {
		t.Errorf("see-through pixel got colour %d", i)
	}
	r, g, b, _ := pix.At(5, 5).RGBA()
	if r>>8 < 180 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("red came out as %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func TestPlaceholderAt(t *testing.T) {
	const id = 0x0a0b0c
	fg := tcell.NewRGBColor(id>>16&0xff, id>>8&0xff, id&0xff)
	gotID, row, col, ok := PlaceholderAt(kittyPlaceholder, []rune{kittyRowColDiacritics[3], kittyRowColDiacritics[5]}, fg)
	if !ok || gotID != id || row != 3 || col != 5 {
		t.Errorf("got %x %d %d %v", gotID, row, col, ok)
	}
	if _, _, _, ok = PlaceholderAt(kittyPlaceholder, nil, fg); ok {
		t.Error("a bare placeholder (measuring) isn't an image cell")
	}
	if _, _, _, ok = PlaceholderAt('x', []rune{kittyRowColDiacritics[0], kittyRowColDiacritics[0]}, fg); ok {
		t.Error("an ordinary character isn't an image cell")
	}
}
