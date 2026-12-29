package messages

import (
	"errors"
	"image"
	"image/color"
	"slices"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// withFakeSixelScale makes preparing an image instant (or failing), counts renders, and empties the cache.
func withFakeSixelScale(t *testing.T, fail bool) (renders *atomic.Int32, release chan struct{}) {
	renders, release = &atomic.Int32{}, make(chan struct{})
	oldScale, oldRender := sixelScale, RequestRender
	sixelScale = func(data []byte, w, h int, _ color.RGBA) (*image.Paletted, bool, error) {
		<-release
		if fail {
			return nil, false, errors.New("not an image")
		}
		return image.NewPaletted(image.Rect(0, 0, w, h), nil), string(data) == "soft", nil
	}
	RequestRender = func() { renders.Add(1) }
	reset := func() {
		sixelLock.Lock()
		sixelImages, sixelPending, sixelFailed = map[uint32]*sixelImage{}, map[uint32]sixelSpec{}, map[uint32]bool{}
		sixelStale = map[uint32]bool{}
		sixelScreenLost.Store(false)
		sixelLock.Unlock()
	}
	reset()
	t.Cleanup(func() {
		sixelJobs.Wait()
		sixelScale, RequestRender = oldScale, oldRender
		reset()
	})
	return renders, release
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func cached(id uint32, cols, rows int) bool {
	sixelLock.Lock()
	defer sixelLock.Unlock()
	s := sixelImages[id]
	return s != nil && s.spec.cols == cols && s.spec.rows == rows
}

// Preparing an image happens off the UI thread: Draw gets an answer at once, keeps the cells, doesn't fetch the
// picture again while it's being made, and a render draws it when it's ready.
func TestSixelEnsurePreparesInBackground(t *testing.T) {
	renders, release := withFakeSixelScale(t, false)
	img := kittyImageFor("mxc://test/bg")
	done := make(chan bool)
	go func() { done <- sixelEnsure(img, []byte("png"), 4, 2) }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("refused an image it has the picture for")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sixelEnsure waited for the image to be prepared")
	}
	if !kittyTransmitted("mxc://test/bg") {
		t.Error("not marked as held while preparing: Draw would fetch the preview again every frame")
	}
	if !sixelEnsure(img, nil, 4, 2) {
		t.Error("asked again while preparing (without the PNG): should wait, not ask for the picture")
	}
	close(release)
	waitFor(t, "the prepared image", func() bool { return cached(img.id, 4, 2) })
	waitFor(t, "a render", func() bool { return renders.Load() > 0 })
	if !sixelEnsure(img, nil, 4, 2) {
		t.Error("a prepared image needs the picture again")
	}
}

// An image that can't be decoded falls back to text instead of an empty box, and isn't retried every frame.
func TestSixelEnsureFailure(t *testing.T) {
	_, release := withFakeSixelScale(t, true)
	close(release)
	img := kittyImageFor("mxc://test/broken")
	sixelEnsure(img, []byte("png"), 4, 2)
	waitFor(t, "the failure", func() bool {
		sixelLock.Lock()
		defer sixelLock.Unlock()
		return sixelFailed[img.id]
	})
	if sixelEnsure(img, []byte("png"), 4, 2) {
		t.Error("a broken image still reported ready")
	}
	if kittyTransmitted("mxc://test/broken") {
		t.Error("a broken image still marked as held")
	}
}

// A resize while an older size is being prepared: the old result, finishing last, is thrown away.
func TestSixelEnsureNewSizeWins(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	oldDone := make(chan struct{})
	fast := sixelScale
	sixelScale = func(data []byte, w, h int, bg color.RGBA) (*image.Paletted, bool, error) {
		if string(data) == "old" {
			<-oldDone
		}
		return fast(data, w, h, bg)
	}
	img := kittyImageFor("mxc://test/resize")
	sixelEnsure(img, []byte("old"), 4, 2)
	sixelEnsure(img, []byte("new"), 6, 3)
	waitFor(t, "the new size", func() bool { return cached(img.id, 6, 3) })
	close(oldDone)
	sixelJobs.Wait()
	if !cached(img.id, 6, 3) {
		t.Error("the older size's result replaced the newer one")
	}
}

// The cache keeps the images used most recently; one dropped is fetched again when it shows.
func TestSixelCacheEvictsLeastRecentlyUsed(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	var imgs []*kittyImage
	for i := range maxSixelImages + 1 {
		img := kittyImageFor("mxc://test/evict/" + string(rune('a'+i)))
		imgs = append(imgs, img)
		sixelEnsure(img, []byte("png"), 2, 1)
		waitFor(t, "image prepared", func() bool { return cached(img.id, 2, 1) })
		if i == 0 {
			continue
		}
		sixelEnsure(imgs[0], nil, 2, 1) // the first stays in use
	}
	sixelLock.Lock()
	n := len(sixelImages)
	sixelLock.Unlock()
	if n != maxSixelImages {
		t.Fatalf("%d images kept, want %d", n, maxSixelImages)
	}
	if !cached(imgs[0].id, 2, 1) {
		t.Error("dropped the image in use")
	}
	if cached(imgs[1].id, 2, 1) {
		t.Error("kept the image unused longest")
	}
	if kittyTransmitted("mxc://test/evict/b") {
		t.Error("a dropped image is still marked as held: it would stay blank instead of being fetched again")
	}
}

func withCellSize(t *testing.T, w, h int) (set func(w, h int)) {
	old := cellSize
	set = func(w, h int) { cellSize = func() (int, int) { return w, h } }
	set(w, h)
	t.Cleanup(func() { cellSize = old })
	return set
}

// A font zoom that keeps the same columns and rows still changes the cell's pixels: the picture is made again for
// them, and drawn again although it stays at the same place on screen.
func TestSixelEnsureCellSizeChange(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	setCell := withCellSize(t, 10, 20)
	const key = "mxc://test/zoom"
	img := kittyImageFor(key)
	sixelEnsure(img, []byte("png"), 4, 2)
	sixelJobs.Wait()
	if TakeSixelScreenLost() {
		t.Error("a first picture asked for a full redraw")
	}

	setCell(15, 30)
	if sixelEnsure(img, nil, 4, 2) || kittyTransmitted(key) {
		t.Fatal("after a zoom the old pixels were reused")
	}
	sixelEnsure(img, []byte("png"), 4, 2)
	sixelJobs.Wait()
	sixelLock.Lock()
	got := sixelImages[img.id].pix.Bounds()
	sixelLock.Unlock()
	if want := image.Rect(0, 0, 60, 60); got != want {
		t.Errorf("picture is %v after the zoom, want %v", got, want)
	}
	if !TakeSixelScreenLost() {
		t.Error("the new picture isn't drawn over the old one")
	}
}

// A zoom while a picture is being prepared: the result for the old cell size is thrown away.
func TestSixelEnsureCellSizeChangeWhilePreparing(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	setCell := withCellSize(t, 10, 20)
	img := kittyImageFor("mxc://test/zoom-pending")
	sixelEnsure(img, []byte("png"), 4, 2)
	setCell(15, 30)
	sixelEnsure(img, []byte("png"), 4, 2)
	close(release)
	sixelJobs.Wait()
	sixelLock.Lock()
	defer sixelLock.Unlock()
	if s := sixelImages[img.id]; s == nil || s.spec.cellW != 15 || s.pix.Bounds().Dx() != 60 {
		t.Errorf("kept %+v, want the picture for 15×30 cells", s)
	}
}

// Zooming in and back before the picture was fetched again: it's still right, and must count as held, or every
// frame would fetch it again.
func TestSixelEnsureBackToOldSpecIsHeld(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	setCell := withCellSize(t, 10, 20)
	const key = "mxc://test/zoom-back"
	img := kittyImageFor(key)
	sixelEnsure(img, []byte("png"), 4, 2)
	sixelJobs.Wait()
	setCell(15, 30)
	sixelEnsure(img, nil, 4, 2)
	setCell(10, 20)
	if !sixelEnsure(img, nil, 4, 2) || !kittyTransmitted(key) {
		t.Error("a picture that fits isn't held")
	}
}

// A theme change remakes only pictures with half-transparent pixels.
func TestSixelEnsureThemeChange(t *testing.T) {
	_, release := withFakeSixelScale(t, false)
	close(release)
	old := ImageBackground
	t.Cleanup(func() { ImageBackground = old })
	soft, solid := kittyImageFor("mxc://test/soft"), kittyImageFor("mxc://test/solid")
	sixelEnsure(soft, []byte("soft"), 4, 2)
	sixelEnsure(solid, []byte("png"), 4, 2)
	sixelJobs.Wait()
	ImageBackground = tcell.NewRGBColor(250, 250, 250)
	if sixelEnsure(soft, nil, 4, 2) {
		t.Error("a sticker with soft edges kept the old theme's background")
	}
	if !sixelEnsure(solid, nil, 4, 2) {
		t.Error("a solid picture was made again for nothing")
	}
}

// Soft edges take the theme's background, not black.
func TestSixelPalettizeBlendsWithBackground(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 128 // half-transparent black
	}
	pix, blended := sixelPalettize(src, color.RGBA{250, 250, 250, 0xff})
	if r, _, _, _ := pix.At(4, 4).RGBA(); !blended || r>>8 < 115 || r>>8 > 135 {
		t.Errorf("half black on near-white came out as %d (blended %v), want about 125", r>>8, blended)
	}
}

// The part of a picture drawn last is kept, and a different part is made for itself.
func TestSixelImageKeepsLastCrop(t *testing.T) {
	pix := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	for i := range pix.Pix {
		pix.Pix[i] = uint8(i / 40 / 12 % 2)
	}
	s := &sixelImage{pix: pix}
	top, bottom := image.Rect(0, 0, 40, 20), image.Rect(0, 20, 40, 40)
	first := s.data(top)
	if again := s.data(top); &first[0] != &again[0] {
		t.Error("the same part was encoded again")
	}
	if got := s.data(bottom); !slices.Equal(got, encodeSixel(pix, bottom)) {
		t.Error("a different part got the wrong data")
	}
	if s.data(image.Rectangle{}) != nil {
		t.Error("an empty part has data")
	}
}

// Measuring each box once picks exactly the colours that measuring every box each round did.
func TestMedianCutSamePalette(t *testing.T) {
	for seed := range 4 {
		img := noisyImage(120+seed*30, 80, uint32(seed+1))
		if got, want := medianCut(img, 255), slowMedianCut(img, 255); !slices.Equal(got, want) {
			t.Errorf("seed %d: palette changed", seed)
		}
	}
}

func noisyImage(w, h int, x uint32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		img.Pix[i] = uint8(int(x%64) + i*190/len(img.Pix))
		if i%4 == 3 {
			img.Pix[i] = 0xff
		}
	}
	return img
}

// slowMedianCut is medianCut without remembered widths (images small enough not to be sampled).
func slowMedianCut(img *image.RGBA, n int) color.Palette {
	var pts [][3]uint8
	for i := 0; i < len(img.Pix); i += 4 {
		pts = append(pts, [3]uint8(img.Pix[i:i+3]))
	}
	boxes := [][][3]uint8{pts}
	for len(boxes) < n {
		best, bestCh, bestRange := -1, 0, 0
		for i, box := range boxes {
			if ch, r := widestChannel(box); len(box) > 1 && r > bestRange {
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
	var pal color.Palette
	for _, box := range boxes {
		var sum [3]int
		for _, p := range box {
			sum[0], sum[1], sum[2] = sum[0]+int(p[0]), sum[1]+int(p[1]), sum[2]+int(p[2])
		}
		pal = append(pal, color.RGBA{uint8(sum[0] / len(box)), uint8(sum[1] / len(box)), uint8(sum[2] / len(box)), 0xff})
	}
	return pal
}

func BenchmarkMedianCut(b *testing.B) {
	img := noisyImage(240, 160, 1)
	b.Run("remembered", func(b *testing.B) {
		for b.Loop() {
			medianCut(img, 255)
		}
	})
	b.Run("every round", func(b *testing.B) {
		for b.Loop() {
			slowMedianCut(img, 255)
		}
	})
}

func BenchmarkSixelCrop(b *testing.B) {
	pix, _ := sixelPalettize(noisyImage(480, 320, 1), color.RGBA{A: 0xff})
	crop := image.Rect(0, 0, 480, 200)
	b.Run("kept", func(b *testing.B) {
		s := &sixelImage{pix: pix}
		for b.Loop() {
			s.data(crop)
		}
	})
	b.Run("encoded", func(b *testing.B) {
		for b.Loop() {
			encodeSixel(pix, crop)
		}
	})
}
