package tui

import (
	"os"
	"strings"

	"golang.org/x/term"
	"maunium.net/go/mautrix/event"

	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// isViewableImage covers photos, stickers and link-post thumbnails.
func isViewableImage(msg *messages.FileMessage) bool {
	return msg.Type == event.MsgImage || strings.HasPrefix(msg.MimeType, "image/")
}

// PreviewImage shows the original image full screen. The chat steps aside
// as it does for video; any key brings it back.
func (view *RoomView) PreviewImage(msg *messages.FileMessage) {
	defer debug.Recover()
	if !isViewableImage(msg) {
		return
	}
	sixel := false
	if view.config != nil {
		pref := view.config.Preferences.ImageProtocol
		sixel = messages.SixelUsable(pref)
		if !sixel && !messages.KittyUsable(pref) {
			// The viewer draws with kitty graphics or sixels; elsewhere open the image in the system's viewer.
			view.SaveOrOpenMedia(msg, true)
			return
		}
	}
	if sixel {
		view.previewSixel(msg)
		return
	}
	data, err := view.parent.matrix.Download(msg.URL, msg.IsEncrypted)
	if err != nil {
		view.AddServiceMessage("Failed to fetch image: %v", err)
		view.parent.parent.Render()
		return
	}
	fd := int(os.Stdin.Fd())
	termCols, termRows, xpixel, ypixel, err := termSize()
	if err != nil || termCols == 0 || termRows == 0 {
		view.AddServiceMessage("Can't measure the terminal for the image viewer")
		view.parent.parent.Render()
		return
	}
	// Pixel size lets the image fill the window sharply; without it, assume
	// the usual 1:2 cell shape.
	cellW, cellH := 10, 20
	if w, h := xpixel/termCols, ypixel/termRows; w > 0 && h > 0 {
		cellW, cellH = w, h
	}
	pngData, w, h, err := messages.FullscreenPNG(data, termCols*cellW, termRows*cellH)
	if err != nil {
		view.AddServiceMessage("Can't display that image: %v", err)
		view.parent.parent.Render()
		return
	}
	cols, rows := messages.FitCells(w, h, termCols, termRows, cellW, cellH)

	view.parent.parent.app.Suspend(func() {
		if err := messages.WriteFullscreen(os.Stdout, pngData, cols, rows, termCols, termRows); err != nil {
			debug.Print("Failed to draw image viewer:", err)
		}
		// tcell restored cooked mode on suspend; raw mode returns on the
		// first key press without echoing it.
		if state, err := term.MakeRaw(fd); err == nil {
			// One read takes a whole key sequence (arrows are 3 bytes), so
			// nothing leaks into the chat after it resumes.
			buf := make([]byte, 64)
			_, _ = os.Stdin.Read(buf)
			_ = term.Restore(fd, state)
		}
		messages.ClearFullscreen(os.Stdout)
	})
	RequestRepaint()
	view.parent.parent.Render()
}

// previewSixel is PreviewImage for sixel terminals (Windows Terminal): the image fills the screen until a key.
func (view *RoomView) previewSixel(msg *messages.FileMessage) {
	data, err := view.parent.matrix.Download(msg.URL, msg.IsEncrypted)
	if err != nil {
		view.AddServiceMessage("Failed to fetch image: %v", err)
		view.parent.parent.Render()
		return
	}
	termCols, termRows, _, _, err := termSize()
	if err != nil || termCols == 0 || termRows == 0 {
		view.AddServiceMessage("Can't measure the terminal for the image viewer")
		view.parent.parent.Render()
		return
	}
	out, err := messages.FullscreenSixel(data, termCols, termRows)
	if err != nil {
		view.AddServiceMessage("Can't display that image: %v", err)
		view.parent.parent.Render()
		return
	}
	fd := int(os.Stdin.Fd())
	view.parent.parent.app.Suspend(func() {
		restore := enableVT(os.Stdout)
		defer restore()
		if _, err := os.Stdout.Write(out); err != nil {
			debug.Print("Failed to draw image viewer:", err)
		}
		if state, err := term.MakeRaw(fd); err == nil {
			buf := make([]byte, 64)
			_, _ = os.Stdin.Read(buf)
			_ = term.Restore(fd, state)
		}
		_, _ = os.Stdout.WriteString("\x1b[2J\x1b[?25h\x1b[?1049l")
	})
	messages.ForgetKittyImages() // the screen was cleared: draw the chat's images again
	RequestRepaint()
	view.parent.parent.Render()
}
