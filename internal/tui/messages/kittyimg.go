package messages

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"github.com/disintegration/imaging"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/whyyor/tuimessenger/internal/tui/debug"
)

// Kitty graphics protocol, unicode placeholder flavor (U=1). The image is
// transmitted once over the raw tty; the timeline then draws ordinary cells
// of U+10EEEE whose combining diacritics encode the row/column and whose
// foreground color encodes the image ID. The terminal composites the pixels
// wherever those cells end up, so scrolling and clipping behave like text.

// kittyPlaceholder is the codepoint reserved for image placeholder cells.
const kittyPlaceholder rune = 0x10EEEE

// kittyRowColDiacritics is the start of the canonical diacritic table from
// kitty's rowcolumn-diacritics.txt; index n encodes row or column n. 48
// entries covers the maximum grid this renderer produces.
var kittyRowColDiacritics = [48]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1,
}

// kittyTerminalSupported sniffs whether the terminal speaks the protocol.
// Ghostty and kitty both implement unicode placeholders.
var kittyTerminalSupported = func() bool {
	term := os.Getenv("TERM")
	prog := os.Getenv("TERM_PROGRAM")
	return prog == "ghostty" || prog == "kitty" ||
		strings.Contains(term, "ghostty") || strings.Contains(term, "kitty")
}()

var (
	kittyTTY     *os.File
	kittyTTYOnce sync.Once
	kittyLock    sync.Mutex

	kittyNextID uint32 = 1
	// kittyImages tracks transmitted images by media key so the same sticker
	// is uploaded to the terminal once per session, shared across clones.
	kittyImages = map[string]*kittyImage{}
)

type kittyImage struct {
	id          uint32
	transmitted bool
	placedCols  int
	placedRows  int
}

// ttyPath is the terminal's device: /dev/tty, or the console's output on Windows.
func ttyPath() string {
	if runtime.GOOS == "windows" {
		return "CONOUT$"
	}
	return "/dev/tty"
}

func kittyTTYFile() *os.File {
	kittyTTYOnce.Do(func() {
		f, err := os.OpenFile(ttyPath(), os.O_WRONLY, 0)
		if err != nil {
			debug.Print("Kitty graphics disabled, cannot open tty:", err)
			return
		}
		kittyTTY = f
	})
	return kittyTTY
}

// KittyUsable reports whether the full-screen viewer can draw with kitty graphics for this image_protocol setting.
func KittyUsable(protocolPref string) bool {
	return viewerGraphics(protocolPref) == graphicsKitty
}

// kittyUsable reports whether placeholder rendering should be used at all: kitty graphics, or sixels drawn over the
// placeholders by the frame buffer.
func kittyUsable(protocolPref string) bool {
	return graphicsFor(protocolPref) != graphicsNone
}

// ForgetKittyImages marks every image as no longer in the terminal: programs that take it over (mpv, yazi) delete
// the images when they exit. Each is sent again when it's next drawn.
func ForgetKittyImages() {
	if SixelActive() {
		// Sixel images live here, not in the terminal: they only need drawing again.
		sixelScreenLost.Store(true)
		return
	}
	kittyLock.Lock()
	defer kittyLock.Unlock()
	for _, img := range kittyImages {
		img.transmitted, img.placedCols, img.placedRows = false, 0, 0
	}
}

// kittyTransmitted reports whether the terminal already has this image, so no PNG is needed to show it again.
func kittyTransmitted(key string) bool {
	kittyLock.Lock()
	defer kittyLock.Unlock()
	img, ok := kittyImages[key]
	return ok && img.transmitted
}

// kittyImageFor returns the session-wide state for a media key.
func kittyImageFor(key string) *kittyImage {
	kittyLock.Lock()
	defer kittyLock.Unlock()
	img, ok := kittyImages[key]
	if !ok {
		img = &kittyImage{id: kittyNextID}
		kittyNextID++
		kittyImages[key] = img
	}
	return img
}

// kittyEnsurePlaced transmits the PNG (once) and (re)creates the virtual
// placement whenever the requested cell box changes. Called from the render
// thread, so writes are sequenced with tcell's own output. q=2 suppresses
// terminal responses, which would otherwise land in tcell's input stream.
func kittyEnsurePlaced(img *kittyImage, pngData []byte, cols, rows int) bool {
	tty := kittyTTYFile()
	if tty == nil {
		return false
	}
	kittyLock.Lock()
	defer kittyLock.Unlock()
	if !img.transmitted && len(pngData) == 0 {
		return false // nothing to send: the caller fetches the preview again
	}
	var buf bytes.Buffer
	if !img.transmitted {
		b64 := base64.StdEncoding.EncodeToString(pngData)
		const chunkSize = 4096
		first := true
		for len(b64) > 0 {
			chunk := b64
			if len(chunk) > chunkSize {
				chunk = b64[:chunkSize]
			}
			b64 = b64[len(chunk):]
			more := 0
			if len(b64) > 0 {
				more = 1
			}
			if first {
				fmt.Fprintf(&buf, "\x1b_Ga=t,f=100,t=d,q=2,i=%d,m=%d;%s\x1b\\", img.id, more, chunk)
				first = false
			} else {
				fmt.Fprintf(&buf, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
			}
		}
	}
	if !img.transmitted || img.placedCols != cols || img.placedRows != rows {
		// p=1: reuse the placement ID so a resize replaces instead of stacking.
		fmt.Fprintf(&buf, "\x1b_Ga=p,U=1,q=2,i=%d,p=1,c=%d,r=%d\x1b\\", img.id, cols, rows)
	}
	if buf.Len() > 0 {
		if _, err := tty.Write(buf.Bytes()); err != nil {
			debug.Print("Failed to write kitty graphics:", err)
			return false
		}
	}
	img.transmitted = true
	img.placedCols = cols
	img.placedRows = rows
	return true
}

// previewMaxDim bounds the preview's longest side. The display box is at most
// 48x16 cells (~480x320 points), so 1024px stays sharp on retina while an HD
// original would push tens of megabytes of base64 through the tty and stall
// the render thread.
const previewMaxDim = 1024

// ffmpegFirstFramePNG extracts the first frame of media Go cannot decode,
// notably the animated webp that WhatsApp animated stickers use: the
// x/image/webp decoder only handles still images.
func ffmpegFirstFramePNG(data []byte) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		MissingTool("ffmpeg")
		return nil, err
	}
	in := filepath.Join(os.TempDir(), fmt.Sprintf("tuimessenger-frame-%d", time.Now().UnixNano()))
	out := in + ".png"
	defer os.Remove(in)
	defer os.Remove(out)
	if err = os.WriteFile(in, data, 0600); err != nil {
		return nil, err
	}
	if err = exec.Command(ffmpeg, "-y", "-loglevel", "quiet", "-i", in, "-frames:v", "1", out).Run(); err != nil {
		return nil, err
	}
	pngData, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	// Reuse the normal path for the size cap.
	return encodeToPNG(pngData)
}

// encodeToPNG converts image data (webp stickers, jpeg photos) into a
// display-sized PNG, which is also the only compressed format the kitty
// protocol accepts.
func encodeToPNG(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err == nil && cfg.Width <= previewMaxDim && cfg.Height <= previewMaxDim &&
		bytes.HasPrefix(data, []byte("\x89PNG")) {
		return data, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() > previewMaxDim || b.Dy() > previewMaxDim {
		img = imaging.Fit(img, previewMaxDim, previewMaxDim, imaging.Lanczos)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
