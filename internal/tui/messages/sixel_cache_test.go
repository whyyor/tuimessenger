package messages

import (
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"time"
)

// withFakeSixelScale makes preparing an image instant (or failing), counts renders, and empties the cache.
func withFakeSixelScale(t *testing.T, fail bool) (renders *atomic.Int32, release chan struct{}) {
	renders, release = &atomic.Int32{}, make(chan struct{})
	oldScale, oldRender := sixelScale, RequestRender
	sixelScale = func(_ []byte, w, h int) (*image.Paletted, error) {
		<-release
		if fail {
			return nil, errors.New("not an image")
		}
		return image.NewPaletted(image.Rect(0, 0, w, h), nil), nil
	}
	RequestRender = func() { renders.Add(1) }
	reset := func() {
		sixelLock.Lock()
		sixelImages, sixelPending, sixelFailed = map[uint32]*sixelImage{}, map[uint32]sixelSize{}, map[uint32]bool{}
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
	return s != nil && s.cols == cols && s.rows == rows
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
	sixelScale = func(data []byte, w, h int) (*image.Paletted, error) {
		if string(data) == "old" {
			<-oldDone
		}
		return fast(data, w, h)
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
