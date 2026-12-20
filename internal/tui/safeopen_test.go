package tui

import (
	"testing"

	"maunium.net/go/mautrix/event"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

func TestOpenOrSaveKeepsRunnableFilesClosed(t *testing.T) {
	cases := []struct {
		name     string
		msg      messages.FileMessage
		wantOpen bool
	}{
		{"photo", messages.FileMessage{Type: event.MsgImage, FileName: "IMG_1.JPG", MimeType: "image/jpeg"}, true},
		{"pdf", messages.FileMessage{Type: event.MsgFile, FileName: "invoice.pdf", MimeType: "application/pdf"}, true},
		{"voice note", messages.FileMessage{Type: event.MsgAudio, Body: "voice", MimeType: "audio/ogg; codecs=opus"}, true},
		{"macOS script as image", messages.FileMessage{Type: event.MsgImage, FileName: "cat.command", MimeType: "image/jpeg"}, false},
		{"exe", messages.FileMessage{Type: event.MsgFile, FileName: "setup.exe"}, false},
		{"double extension", messages.FileMessage{Type: event.MsgFile, FileName: "photo.jpg.lnk"}, false},
		{"upper-case bat", messages.FileMessage{Type: event.MsgFile, FileName: "RUN.BAT"}, false},
		{"jar", messages.FileMessage{Type: event.MsgFile, FileName: "game.jar"}, false},
		{"html", messages.FileMessage{Type: event.MsgFile, FileName: "page.html"}, false},
		{"linux desktop entry", messages.FileMessage{Type: event.MsgFile, FileName: "x.desktop"}, false},
		{"no name, shell mime", messages.FileMessage{Type: event.MsgFile, MimeType: "application/x-sh"}, false},
		{"trailing dot and space", messages.FileMessage{Type: event.MsgFile, FileName: "evil.exe. "}, false},
	}
	for _, c := range cases {
		open, reason := openOrSave(&c.msg, true)
		if open != c.wantOpen {
			t.Errorf("%s: open = %v (%q), want %v", c.name, open, reason, c.wantOpen)
		}
		if !open && reason == "" {
			t.Errorf("%s: kept closed without a reason", c.name)
		}
		if open, reason := openOrSave(&c.msg, false); open || reason != "" {
			t.Errorf("%s: a plain download must stay a download (%v, %q)", c.name, open, reason)
		}
	}
}
