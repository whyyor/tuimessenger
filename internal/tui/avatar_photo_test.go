package tui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// widePhoto is 400×200: red, with a blue square in the middle.
func widePhoto() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(100, 0, 300, 200), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// testPhotos is an empty cache with its own fetch, and counts finished loads.
func testPhotos(t *testing.T, fetch func(uri id.ContentURI) ([]byte, error)) (*photoCache, *atomic.Int32) {
	t.Helper()
	cache := newPhotoCache()
	cache.fetch = func(_ *client.Client, uri id.ContentURI) ([]byte, error) { return fetch(uri) }
	loads := &atomic.Int32{}
	oldRender, oldPhotos := messages.RequestRender, avatarPhotos
	messages.RequestRender = func() { loads.Add(1) }
	avatarPhotos = cache
	t.Cleanup(func() { messages.RequestRender, avatarPhotos = oldRender, oldPhotos })
	return cache, loads
}

func waitLoads(t *testing.T, loads *atomic.Int32, want int32) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); loads.Load() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d loads finished, want %d", loads.Load(), want)
		}
	}
}

func photoURI(name string) id.ContentURI { return id.ContentURI{Homeserver: "x", FileID: name} }

// The initials show until the photo is there; then it takes the tile's place.
func TestAvatarPhoto(t *testing.T) {
	var fetched atomic.Int32
	_, loads := testPhotos(t, func(id.ContentURI) ([]byte, error) { fetched.Add(1); return widePhoto(), nil })
	var keys []string
	oldDraw, oldUsable := drawCellImage, imagesUsable
	t.Cleanup(func() { drawCellImage, imagesUsable = oldDraw, oldUsable })
	usable := true
	imagesUsable = func(string) bool { return usable }
	drawCellImage = func(_ mauview.Screen, _, key string, _, _, _, _ int, _ tcell.Color, makePNG func() []byte) bool {
		keys = append(keys, key)
		return len(makePNG()) > 0
	}
	room := sidebarRoom(1, "Maya", oneOther, oneOther[0], time.Minute, `{"msgtype":"m.text","body":"a"}`, 0)
	uri := photoURI("maya")
	room.Meta.Avatar = &uri
	main := sidebarMain(t, room)
	last := func() string {
		drawSidebar(t, main, 38, 4)
		return keys[len(keys)-1]
	}
	main.config.Preferences.Avatars = "initials"
	if got := last(); !strings.HasPrefix(got, "avatar:MA") {
		t.Errorf("initials when chosen: %s", got)
	}
	time.Sleep(20 * time.Millisecond)
	if fetched.Load() != 0 {
		t.Error("photos are only loaded when they're on")
	}
	main.config.Preferences.Avatars = ""
	if got := last(); !strings.HasPrefix(got, "avatar:MA") {
		t.Errorf("initials while it loads: %s", got)
	}
	waitLoads(t, loads, 1)
	if got := last(); !strings.HasPrefix(got, "photo:mxc://x/maya") {
		t.Errorf("then the photo: %s", got)
	}
	main.config.LoadKeybindings()
	main.openSwitcher()
	drawSwitcher := func() string {
		drawSwitcherAt(main.modal.(*FuzzySearchModal), 60, 20)
		return keys[len(keys)-1]
	}
	if got := drawSwitcher(); !strings.HasPrefix(got, "photo:mxc://x/maya:false:2x1:") {
		t.Errorf("Ctrl+k has the photo in one row: %s", got)
	}
	for _, off := range []*bool{&main.config.Preferences.DisableImages, &main.config.Preferences.DisableDownloads} {
		*off = true
		if got := last(); strings.HasPrefix(got, "photo:") {
			t.Error("no photos when images or downloads are off")
		}
		*off = false
	}
	usable = false
	if got := last(); strings.HasPrefix(got, "photo:") {
		t.Error("no photos in a terminal without images")
	}
	if loads.Load() != 1 {
		t.Errorf("loaded %d times", loads.Load())
	}
}

// A few load at once, the rest when asked for again; one that failed waits longer each time.
func TestPhotoLoads(t *testing.T) {
	release := make(chan struct{})
	var fetched atomic.Int32
	cache, loads := testPhotos(t, func(uri id.ContentURI) ([]byte, error) {
		fetched.Add(1)
		<-release
		if uri.FileID == "bad" {
			return nil, errors.New("gone")
		}
		return widePhoto(), nil
	})
	now := time.Now()
	names := []string{"bad", "b", "c", "d", "e", "f"}
	for range 2 {
		for _, name := range names {
			if cache.get(nil, photoURI(name), now) != nil {
				t.Fatal("there before it was fetched")
			}
		}
	}
	close(release)
	waitLoads(t, loads, photoLoads)
	if n := fetched.Load(); n != photoLoads {
		t.Errorf("%d at once, want %d", n, photoLoads)
	}
	for _, name := range names {
		cache.get(nil, photoURI(name), now)
	}
	waitLoads(t, loads, 6)
	if n := fetched.Load(); n != 6 {
		t.Errorf("the other two are next: %d fetched", n)
	}
	for _, name := range names {
		if got := cache.get(nil, photoURI(name), now) != nil; got != (name != "bad") {
			t.Errorf("%s: %v", name, got)
		}
	}
	cache.get(nil, photoURI("bad"), time.Now().Add(photoRetry+time.Second))
	waitLoads(t, loads, 7)
	cache.get(nil, photoURI("bad"), time.Now().Add(photoRetry+time.Second))
	if fetched.Load() != 7 || len(cache.loading) != 0 {
		t.Error("after a second failure it waits longer")
	}
}

func TestPhotoPNG(t *testing.T) {
	photo, err := shrinkPhoto(widePhoto())
	if err != nil {
		t.Fatal(err)
	}
	at := func(dim bool, x, y int) (r, g, b, a uint32) {
		img, err := png.Decode(bytes.NewReader(photoPNG(photo, dim, avatarWidth, avatarHeight, 20, 40)))
		if err != nil {
			t.Fatal(err)
		}
		if size := img.Bounds().Size(); size != image.Pt(80, 80) {
			t.Fatalf("size %v", size)
		}
		r, g, b, a = img.At(x, y).RGBA()
		return r >> 8, g >> 8, b >> 8, a >> 8
	}
	for _, p := range []image.Point{{1, 40}, {40, 40}, {78, 40}, {40, 7}, {40, 72}} {
		if r, _, b, a := at(false, p.X, p.Y); r > 40 || b < 200 || a != 255 {
			t.Errorf("the middle of the photo fills the tile, at %v: %d %d %d", p, r, b, a)
		}
	}
	for _, y := range []int{0, 5, 74, 79} {
		if _, _, _, a := at(false, 40, y); a != 0 {
			t.Errorf("row %d belongs to the gap", y)
		}
	}
	if r, g, b, _ := at(true, 40, 40); r != g || g != b {
		t.Errorf("grey for a logged-out network: %d %d %d", r, g, b)
	}
	for name, data := range map[string][]byte{"not a picture": []byte("hello"), "empty": nil} {
		if _, err := shrinkPhoto(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
