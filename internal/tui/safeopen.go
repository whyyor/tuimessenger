package tui

import (
	"path/filepath"
	"strings"

	"github.com/whyyor/tuimessenger/internal/tui/lib/open"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// openableExts are files the system shows in a viewer, player or editor, or unpacks. Anything else (.command, .exe, .bat, .lnk,
// .jar, .desktop, .html…) may run code when opened, and file names come from whoever sent the file.
var openableExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".heif": true,
	".avif": true, ".bmp": true, ".tif": true, ".tiff": true,
	".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".mkv": true, ".avi": true, ".3gp": true,
	".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true, ".flac": true,
	".zip": true, ".json": true, ".log": true,
	".pdf": true, ".txt": true, ".md": true, ".csv": true, ".rtf": true, ".epub": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true, ".pages": true, ".numbers": true, ".key": true,
}

// safeToOpen reports whether a downloaded file can be handed to the system's opener.
func safeToOpen(path string) bool {
	return openableExts[strings.ToLower(filepath.Ext(path))]
}

// notOpenedReason is the service message for a file kept closed.
func notOpenedReason(path string) string {
	ext := filepath.Ext(path)
	if ext == "" {
		return "Not opened: it has no file type, so it could be a program"
	}
	return "Not opened: " + ext + " isn't on the list of file types we open"
}

// openFile is swapped in tests.
var openFile = open.Open

// openInDefaultPlayer hands a downloaded file to the system's player when none of ours is installed.
func (view *RoomView) openInDefaultPlayer(path string) {
	if !safeToOpen(path) {
		view.AddServiceMessage("%s", notOpenedReason(path))
		view.parent.parent.Render()
		return
	}
	if err := openFile(path); err != nil {
		view.AddServiceMessage("Couldn't open the default player: %v", err)
		view.parent.parent.Render()
	}
}

// openOrSave decides whether a media message is opened or only saved, judging by the name it's saved under. reason
// says why it isn't opened.
func openOrSave(msg *messages.FileMessage, openIt bool) (bool, string) {
	if !openIt {
		return false, ""
	}
	name := mediaFileName(msg.FileName, msg.Body, msg.URL.FileID, msg.MimeType, msg.Type)
	if !safeToOpen(name) {
		return false, notOpenedReason(name)
	}
	return true, ""
}
