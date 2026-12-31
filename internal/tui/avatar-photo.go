package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/rpc"
	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

const (
	photoLoads    = 4                // how many photos load at once
	photoTimeout  = 30 * time.Second // for one download
	photoRetry    = time.Minute      // before a failed one is tried again, doubling up to 64 minutes
	photoMaxBytes = 10 << 20
	photoMaxSide  = 8192
	photoSize     = 192 // the side of the copy we keep, enough for a tile on a sharp screen
)

type photoFailure struct {
	at    time.Time
	times int
}

// photoCache holds small copies of the profile photos shown so far; the backend keeps the originals on disk.
type photoCache struct {
	lock    sync.Mutex
	photos  map[id.ContentURI][]byte // JPEG
	failed  map[id.ContentURI]photoFailure
	loading map[id.ContentURI]bool
	fetch   func(matrix *client.Client, uri id.ContentURI) ([]byte, error)
}

func newPhotoCache() *photoCache {
	return &photoCache{
		photos: map[id.ContentURI][]byte{}, failed: map[id.ContentURI]photoFailure{}, loading: map[id.ContentURI]bool{},
		fetch: fetchPhoto,
	}
}

var avatarPhotos = newPhotoCache()

// get returns a photo, or nil while it isn't there and starts loading it. It's called for the chats on screen, and
// each finished load draws the screen again, so with every slot taken a photo simply gets its turn at a later draw:
// chats scrolled past are never waited for.
func (c *photoCache) get(matrix *client.Client, uri id.ContentURI, now time.Time) []byte {
	c.lock.Lock()
	defer c.lock.Unlock()
	if photo := c.photos[uri]; photo != nil {
		return photo
	}
	if c.loading[uri] || len(c.loading) >= photoLoads {
		return nil
	}
	if f, ok := c.failed[uri]; ok && now.Sub(f.at) < photoRetry<<min(f.times-1, 6) {
		return nil
	}
	c.loading[uri] = true
	go c.load(matrix, uri)
	return nil
}

func (c *photoCache) load(matrix *client.Client, uri id.ContentURI) {
	defer debug.Recover()
	var photo []byte
	err := errors.New("photo decoder panicked")
	defer func() {
		c.lock.Lock()
		delete(c.loading, uri)
		if err != nil {
			c.failed[uri] = photoFailure{time.Now(), c.failed[uri].times + 1}
		} else {
			delete(c.failed, uri)
			c.photos[uri] = photo
		}
		c.lock.Unlock()
		messages.RequestRender()
	}()
	var data []byte
	if data, err = c.fetch(matrix, uri); err == nil {
		photo, err = shrinkPhoto(data)
	}
	if err != nil {
		debug.Printf("Failed to load profile photo %s: %v", uri, err)
	}
}

func fetchPhoto(matrix *client.Client, uri id.ContentURI) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), photoTimeout)
	defer cancel()
	resp, err := matrix.Backend.DownloadMedia(ctx, rpc.DownloadMediaParams{MXC: uri})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, photoMaxBytes))
}

// shrinkPhoto is the middle square of a picture as a small JPEG.
func shrinkPhoto(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	} else if cfg.Width > photoMaxSide || cfg.Height > photoMaxSide {
		return nil, fmt.Errorf("%d×%d is too large", cfg.Width, cfg.Height)
	}
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, imaging.Fill(img, photoSize, photoSize, imaging.Center, imaging.Lanczos), &jpeg.Options{Quality: 90})
	return buf.Bytes(), err
}

// drawAvatarPhoto draws a chat's profile photo over cols×rows cells, in place of its initials. False when there's none
// (yet), when photos are off, or in a terminal that can't show images.
func drawAvatarPhoto(screen mauview.Screen, matrix *client.Client, prefs *config.UserPreferences, x, y, cols, rows int, uri id.ContentURI, behind tcell.Color, dim bool) bool {
	on := prefs.Avatars == "" || prefs.Avatars == "photos"
	if !on || prefs.DisableImages || prefs.DisableDownloads || uri.IsEmpty() || !imagesUsable(prefs.ImageProtocol) {
		return false
	}
	photo := avatarPhotos.get(matrix, uri, time.Now())
	if photo == nil {
		return false
	}
	cellW, cellH := messages.CellSize()
	key := fmt.Sprintf("photo:%s:%t:%dx%d:%dx%d", uri, dim, cols, rows, cellW, cellH)
	return drawCellImage(screen, prefs.ImageProtocol, key, x, y, cols, rows, behind, func() []byte {
		return photoPNG(photo, dim, cols, rows, cellW, cellH)
	})
}

// photoPNG is a photo cut to a tile, with the tile's gap above and below; grey for a logged-out network.
func photoPNG(photo []byte, dim bool, cols, rows, cellW, cellH int) []byte {
	src, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		return nil
	}
	canvas, tile := avatarCanvas(cols, rows, cellW, cellH)
	fitted := imaging.Fill(src, tile.Dx(), tile.Dy(), imaging.Center, imaging.Lanczos)
	if dim {
		fitted = imaging.AdjustBrightness(imaging.Grayscale(fitted), -30)
	}
	var buf bytes.Buffer
	if png.Encode(&buf, imaging.Paste(canvas, fitted, tile.Min)) != nil {
		return nil
	}
	return buf.Bytes()
}
