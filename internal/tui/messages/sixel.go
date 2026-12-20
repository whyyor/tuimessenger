package messages

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/disintegration/imaging"
	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/tui/debug"
)

// Sixel images, for terminals that draw sixels but not kitty graphics: Windows Terminal (1.22 and later), foot,
// xterm, mlterm… Messages lay out and draw images exactly as for kitty (unicode placeholder cells carrying the image
// ID and each cell's row and column); the frame buffer then turns each visible block of placeholders into blank,
// locked cells and, once tcell has shown the frame, draws the image over them (see PlaceholderAt and WriteSixel).
// Unlike kitty's, a sixel image isn't attached to cells by the terminal, so a block that moves is drawn again, and
// part of an image is drawn by cropping it.

// graphics is how images are drawn.
type graphics int32

const (
	graphicsNone  graphics = iota // coloured half-blocks
	graphicsKitty                 // kitty graphics with unicode placeholders
	graphicsSixel                 // sixel over blank, locked cells
)

// sixelTerminalSupported: Windows Terminal says it's there (WT_SESSION), and has drawn sixels since 1.22 (stable since
// February 2025). Elsewhere sixels are opt-in (image_protocol: sixel): terminals that draw them are many and they
// differ in the details.
var sixelTerminalSupported = runtime.GOOS == "windows" && os.Getenv("WT_SESSION") != ""

// activeGraphics is the protocol the last layout chose, for the frame buffer, which has no preferences.
var activeGraphics atomic.Int32

// graphicsFor picks the protocol for the image_protocol setting.
func graphicsFor(protocolPref string) graphics {
	g := terminalGraphics(protocolPref)
	activeGraphics.Store(int32(g))
	return g
}

// terminalGraphics is graphicsFor without making it the protocol in use.
func terminalGraphics(protocolPref string) graphics {
	return pickGraphics(protocolPref, kittyTTYFile() != nil, kittyTerminalSupported, sixelTerminalSupported)
}

// pickGraphics chooses the protocol for a setting and what the terminal can do.
func pickGraphics(protocolPref string, tty, kitty, sixel bool) graphics {
	switch {
	case !tty:
		return graphicsNone
	case protocolPref == "kitty":
		return graphicsKitty
	case protocolPref == "sixel":
		return graphicsSixel
	case protocolPref == "ansi" || protocolPref == "off":
		return graphicsNone
	case kitty:
		return graphicsKitty
	case sixel:
		return graphicsSixel
	}
	return graphicsNone
}

// viewerGraphics is what the full-screen viewer draws with: the setting's protocol, or what the terminal can do
// when the setting keeps inline images plain (ansi, off). It doesn't change the protocol in use.
func viewerGraphics(protocolPref string) graphics {
	return pickViewerGraphics(protocolPref, kittyTTYFile() != nil, kittyTerminalSupported, sixelTerminalSupported)
}

func pickViewerGraphics(protocolPref string, tty, kitty, sixel bool) graphics {
	if g := pickGraphics(protocolPref, tty, kitty, sixel); g != graphicsNone {
		return g
	}
	return pickGraphics("auto", tty, kitty, sixel)
}

// SixelActive reports whether images are drawn as sixels, so the frame buffer turns placeholders into sixels.
func SixelActive() bool {
	return graphics(activeGraphics.Load()) == graphicsSixel
}

// SixelUsable reports whether the full-screen viewer can draw with sixels for this image_protocol setting.
func SixelUsable(protocolPref string) bool {
	return viewerGraphics(protocolPref) == graphicsSixel
}

// sixelImage is a message image ready to draw: scaled to its cell box and reduced to a palette.
type sixelImage struct {
	img          *kittyImage
	cols, rows   int
	cellW, cellH int
	pix          *image.Paletted // index transparentIndex is see-through
	full         []byte          // the whole image as sixel data, made on first use
	used         uint64          // sixelUses when last drawn or placed
}

const (
	transparentIndex = 255
	// maxSixelImages prepared images are kept; the one unused longest is dropped, and fetched again if it shows.
	maxSixelImages = 32
)

type sixelSize struct{ cols, rows int }

var (
	sixelLock    sync.Mutex
	sixelImages  = map[uint32]*sixelImage{}
	sixelPending = map[uint32]sixelSize{} // being prepared in the background, at this size
	sixelFailed  = map[uint32]bool{}      // couldn't be decoded: shown as text
	sixelUses    uint64
	// sixelSlots bounds how many images are prepared at once: it's heavy (≈100 ms for a chat image).
	sixelSlots = make(chan struct{}, 2)
	sixelJobs  sync.WaitGroup
	// sixelScreenLost is set when the terminal's screen was taken over (mpv, yazi) or cleared: every image is drawn
	// again.
	sixelScreenLost atomic.Bool
)

// TakeSixelScreenLost reports (once) that the screen lost its images, so the frame buffer draws them all again.
func TakeSixelScreenLost() bool {
	return sixelScreenLost.Swap(false)
}

// sixelEnsure gets the image ready for a cols×rows cell box: the sixel counterpart of kittyEnsurePlaced. Preparing
// it runs in the background, never in Draw; its cells stay blank until it's ready and a render draws it. False when
// it needs the PNG and doesn't have it (the caller fetches the preview again) or the image can't be decoded.
func sixelEnsure(img *kittyImage, pngData []byte, cols, rows int) bool {
	size := sixelSize{cols, rows}
	sixelLock.Lock()
	if s := sixelImages[img.id]; s != nil && s.cols == cols && s.rows == rows {
		sixelUses++
		s.used = sixelUses
		sixelLock.Unlock()
		return true
	}
	if sixelFailed[img.id] {
		sixelLock.Unlock()
		return false
	}
	if pending, ok := sixelPending[img.id]; ok && pending == size {
		sixelLock.Unlock()
		return true
	}
	if len(pngData) == 0 {
		sixelLock.Unlock()
		kittyLock.Lock()
		img.transmitted = false // a new size needs the picture again
		kittyLock.Unlock()
		return false
	}
	delete(sixelImages, img.id) // the old size mustn't be drawn into the new box
	sixelPending[img.id] = size
	sixelLock.Unlock()
	kittyLock.Lock()
	img.transmitted = true // we hold the picture now: Draw mustn't fetch it again meanwhile
	kittyLock.Unlock()
	sixelJobs.Go(func() { prepareSixel(img, pngData, size) })
	return true
}

// sixelScale turns a PNG into the paletted picture for a w×h pixel box. Swapped in tests.
var sixelScale = func(pngData []byte, w, h int) (*image.Paletted, error) {
	src, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, err
	}
	return sixelPalettize(imaging.Resize(src, w, h, imaging.Lanczos)), nil
}

// prepareSixel scales and palettizes an image in the background, then asks for a render to draw it.
func prepareSixel(img *kittyImage, pngData []byte, size sixelSize) {
	sixelSlots <- struct{}{}
	defer func() { <-sixelSlots }()
	cellW, cellH := sixelCellSize()
	pix, err := func() (pix *image.Paletted, err error) {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		return sixelScale(pngData, size.cols*cellW, size.rows*cellH)
	}()
	var dropped []*kittyImage
	sixelLock.Lock()
	if sixelPending[img.id] != size {
		sixelLock.Unlock()
		return // another size was asked for meanwhile; its own job finishes it
	}
	delete(sixelPending, img.id)
	if err != nil {
		sixelFailed[img.id] = true
	} else {
		sixelUses++
		sixelImages[img.id] = &sixelImage{img: img, cols: size.cols, rows: size.rows, cellW: cellW, cellH: cellH,
			pix: pix, used: sixelUses}
		dropped = evictSixels()
	}
	sixelLock.Unlock()
	kittyLock.Lock()
	if err != nil {
		img.transmitted = false
	} else {
		img.placedCols, img.placedRows = size.cols, size.rows
	}
	for _, d := range dropped {
		d.transmitted, d.placedCols, d.placedRows = false, 0, 0 // fetched again if it's shown
	}
	kittyLock.Unlock()
	if err != nil {
		debug.Print("Failed to prepare image for sixel:", err)
	}
	RequestRender()
}

// evictSixels drops the images unused longest past maxSixelImages; sixelLock is held.
func evictSixels() (dropped []*kittyImage) {
	for len(sixelImages) > maxSixelImages {
		var oldest uint32
		least := ^uint64(0)
		for id, s := range sixelImages {
			if s.used < least {
				oldest, least = id, s.used
			}
		}
		dropped = append(dropped, sixelImages[oldest].img)
		delete(sixelImages, oldest)
	}
	return dropped
}

// graphicsEnsurePlaced gets an image ready for the protocol in use.
func graphicsEnsurePlaced(img *kittyImage, pngData []byte, cols, rows int) bool {
	if SixelActive() {
		return sixelEnsure(img, pngData, cols, rows)
	}
	return kittyEnsurePlaced(img, pngData, cols, rows)
}

// Placeholder is the rune of an image cell (see PlaceholderAt).
const Placeholder = kittyPlaceholder

var diacriticIndex = func() map[rune]int {
	m := make(map[rune]int, len(kittyRowColDiacritics))
	for i, r := range kittyRowColDiacritics {
		m[r] = i
	}
	return m
}()

// PlaceholderAt decodes an image cell: the image ID from its colour, its row and column in the image from the
// diacritics. ok is false for anything else (including the bare placeholders drawn while measuring).
func PlaceholderAt(mainc rune, combc []rune, fg tcell.Color) (id uint32, row, col int, ok bool) {
	if mainc != kittyPlaceholder || len(combc) < 2 {
		return 0, 0, 0, false
	}
	row, okRow := diacriticIndex[combc[0]]
	col, okCol := diacriticIndex[combc[1]]
	r, g, b := fg.RGB()
	if !okRow || !okCol || r < 0 {
		return 0, 0, 0, false
	}
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b), row, col, true
}

// WriteSixel draws rows×cols cells of image id, starting at its cell row0, col0, at screen cell x, y. The cursor is
// saved and restored around it, so tcell's idea of where it is stays right. False if the image isn't ready.
func WriteSixel(x, y int, id uint32, col0, row0, cols, rows int) bool {
	tty := kittyTTYFile()
	if tty == nil {
		return false
	}
	sixelLock.Lock()
	s := sixelImages[id]
	var data []byte
	if s != nil {
		sixelUses++
		s.used = sixelUses
		crop := image.Rect(col0*s.cellW, row0*s.cellH, (col0+cols)*s.cellW, (row0+rows)*s.cellH).Intersect(s.pix.Bounds())
		if crop == s.pix.Bounds() {
			if s.full == nil {
				s.full = encodeSixel(s.pix, crop)
			}
			data = s.full
		} else if !crop.Empty() {
			data = encodeSixel(s.pix, crop)
		}
	}
	sixelLock.Unlock()
	if data == nil {
		return false
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "\x1b7\x1b[%d;%dH", y+1, x+1)
	buf.Write(data)
	buf.WriteString("\x1b8")
	if _, err := tty.Write(buf.Bytes()); err != nil {
		debug.Print("Failed to write sixel:", err)
		return false
	}
	return true
}

// CellRun is n cells of a row, from x, y.
type CellRun struct{ X, Y, N int }

// EraseCells erases the runs (ECH), images included, before tcell repaints them. Cursor saved and restored.
func EraseCells(runs []CellRun) {
	tty := kittyTTYFile()
	if tty == nil || len(runs) == 0 {
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\x1b7")
	for _, r := range runs {
		fmt.Fprintf(&buf, "\x1b[%d;%dH\x1b[%dX", r.Y+1, r.X+1, r.N)
	}
	buf.WriteString("\x1b8")
	if _, err := tty.Write(buf.Bytes()); err != nil {
		debug.Print("Failed to erase sixel cells:", err)
	}
}

// FullscreenSixel is the full-screen viewer's output for sixel terminals: the image fitted into the window, centred
// in a cleared alternate screen. The last row stays free: a sixel reaching it would scroll the screen. Made before
// the chat steps aside, so a picture that can't be shown never leaves an empty screen.
func FullscreenSixel(data []byte, termCols, termRows int) ([]byte, error) {
	src, err := decodeAnyImage(data)
	if err != nil {
		return nil, err
	}
	cellW, cellH := sixelCellSize()
	rows := max(termRows-1, 1)
	fitted := imaging.Fit(src, termCols*cellW, rows*cellH, imaging.Lanczos)
	pix := sixelPalettize(fitted)
	b := pix.Bounds()
	cols, imgRows := (b.Dx()+cellW-1)/cellW, (b.Dy()+cellH-1)/cellH
	var buf bytes.Buffer
	buf.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J")
	fmt.Fprintf(&buf, "\x1b[%d;%dH", max((rows-imgRows)/2, 0)+1, max((termCols-cols)/2, 0)+1)
	buf.Write(encodeSixel(pix, b))
	return buf.Bytes(), nil
}

// sixelPalettize reduces an image to at most 255 colours (median cut, Floyd–Steinberg dithering); mostly
// see-through pixels (sticker backgrounds) become transparentIndex.
func sixelPalettize(src image.Image) *image.Paletted {
	b := src.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	opaque := image.NewRGBA(rgba.Bounds())
	draw.Draw(opaque, opaque.Bounds(), &image.Uniform{C: color.Black}, image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), rgba, image.Point{}, draw.Over)
	pal := medianCut(opaque, transparentIndex)
	for len(pal) < transparentIndex {
		pal = append(pal, pal[0]) // pad, so the see-through colour is always at transparentIndex
	}
	out := image.NewPaletted(opaque.Bounds(), append(pal, color.RGBA{}))
	draw.FloydSteinberg.Draw(out, out.Bounds(), opaque, image.Point{})
	for i := 3; i < len(rgba.Pix); i += 4 {
		if rgba.Pix[i] < 128 {
			out.Pix[i/4] = transparentIndex
		}
	}
	return out
}

// medianCut picks up to n colours for img: split the box of sampled colours with the widest channel at its median
// until there are n, then average each.
func medianCut(img *image.RGBA, n int) color.Palette {
	b := img.Bounds()
	step := 1
	for (b.Dx()/step)*(b.Dy()/step) > 40000 {
		step++
	}
	var pts [][3]uint8
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			i := img.PixOffset(x, y)
			pts = append(pts, [3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]})
		}
	}
	if len(pts) == 0 {
		return color.Palette{color.Black}
	}
	boxes := [][][3]uint8{pts}
	for len(boxes) < n {
		best, bestCh, bestRange := -1, 0, 0
		for i, box := range boxes {
			if len(box) < 2 {
				continue
			}
			if ch, r := widestChannel(box); r > bestRange {
				best, bestCh, bestRange = i, ch, r
			}
		}
		if best < 0 {
			break
		}
		box := boxes[best]
		sort.Slice(box, func(i, j int) bool { return box[i][bestCh] < box[j][bestCh] })
		mid := len(box) / 2
		boxes[best] = box[:mid]
		boxes = append(boxes, box[mid:])
	}
	pal := make(color.Palette, 0, len(boxes))
	for _, box := range boxes {
		var sum [3]int
		for _, p := range box {
			sum[0], sum[1], sum[2] = sum[0]+int(p[0]), sum[1]+int(p[1]), sum[2]+int(p[2])
		}
		n := len(box)
		pal = append(pal, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), 0xff})
	}
	return pal
}

func widestChannel(box [][3]uint8) (ch, width int) {
	for c := 0; c < 3; c++ {
		lo, hi := uint8(255), uint8(0)
		for _, p := range box {
			lo, hi = min(lo, p[c]), max(hi, p[c])
		}
		if int(hi)-int(lo) > width {
			ch, width = c, int(hi)-int(lo)
		}
	}
	return ch, width
}

// encodeSixel writes the part r of img as sixel data. P2=1 leaves transparent pixels as they were; the raster
// attributes give the size up front (1:1 pixels).
func encodeSixel(img *image.Paletted, r image.Rectangle) []byte {
	w, h := r.Dx(), r.Dy()
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "\x1bP0;1;0q\"1;1;%d;%d", w, h)
	used := make([]bool, len(img.Palette))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for _, i := range img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)] {
			used[i] = true
		}
	}
	for i, c := range img.Palette {
		if !used[i] || i == transparentIndex {
			continue
		}
		cr, cg, cb, _ := c.RGBA()
		fmt.Fprintf(&buf, "#%d;2;%d;%d;%d", i, pct(cr), pct(cg), pct(cb))
	}
	bits := make([]byte, len(img.Palette)*w)
	var inBand []uint8
	seen := make([]bool, len(img.Palette))
	for y0 := r.Min.Y; y0 < r.Max.Y; y0 += 6 {
		inBand = inBand[:0]
		for k := 0; k < 6 && y0+k < r.Max.Y; k++ {
			row := img.Pix[img.PixOffset(r.Min.X, y0+k):img.PixOffset(r.Max.X, y0+k)]
			for x, i := range row {
				if i == transparentIndex {
					continue
				}
				if !seen[i] {
					seen[i] = true
					inBand = append(inBand, i)
				}
				bits[int(i)*w+x] |= 1 << k
			}
		}
		for n, i := range inBand {
			if n > 0 {
				buf.WriteByte('$') // back to the start of the band for the next colour
			}
			fmt.Fprintf(&buf, "#%d", i)
			line := bits[int(i)*w : int(i)*w+w]
			end := len(line)
			for end > 0 && line[end-1] == 0 {
				end--
			}
			for x := 0; x < end; {
				run := 1
				for x+run < end && line[x+run] == line[x] {
					run++
				}
				ch := line[x] + '?'
				if run > 3 {
					fmt.Fprintf(&buf, "!%d%c", run, ch)
				} else {
					for j := 0; j < run; j++ {
						buf.WriteByte(ch)
					}
				}
				x += run
			}
			clear(line)
			seen[i] = false
		}
		if y0+6 < r.Max.Y {
			buf.WriteByte('-') // next band
		}
	}
	buf.WriteString("\x1b\\")
	return buf.Bytes()
}

// pct turns a 16-bit channel into the 0–100 sixel colours use.
func pct(v uint32) int {
	return int((v*100 + 0x7fff) / 0xffff)
}
