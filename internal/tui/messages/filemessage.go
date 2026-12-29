// gomuks - A terminal Matrix client written in Go.
// Copyright (C) 2025 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package messages

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/tidwall/gjson"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/lib/ansimage"
	"github.com/whyyor/tuimessenger/internal/tui/messages/tstring"
)

type FileMessage struct {
	Type event.MessageType
	Body string
	// FileName is the event's filename field. When it's set, Body is a
	// caption rather than the file name.
	FileName string
	MimeType string
	// LinkURL is the post this media came from (e.g. an Instagram reel):
	// the bridge's external_url, else the first URL in the caption. Bridged
	// reels often attach only a thumbnail, so this is the playable source.
	LinkURL  string
	linkLine tstring.TString
	// captionLines is the caption wrapped under an inline image.
	captionLines []tstring.TString

	URL         id.ContentURI
	IsEncrypted bool

	eventID id.EventID

	downloading bool
	downloaded  bool
	buffer      []tstring.TString

	// kittyPNG is the display-sized preview. The original isn't kept, and in kitty mode the preview is dropped
	// too once the terminal has it: images are only sent once, so keeping them would just pile up memory.
	kittyPNG  []byte
	imgW      int
	imgH      int
	kittyCols int
	kittyRows int

	// IsSticker draws it small, like chat apps do, instead of photo-sized.
	IsSticker bool

	// IsGIF: WhatsApp and Telegram send GIFs as short silent videos (fi.mau.gif), others as image/gif.
	IsGIF bool
	// thumbURL is the preview picture a bridge sent with a video.
	thumbURL       id.ContentURI
	thumbEncrypted bool
	// size is the file's size in bytes, 0 when the bridge didn't say.
	size int

	// Audio: duration, 16 bar levels (made up when the bridge sent none).
	Duration  time.Duration
	levels    []int
	synthetic bool
	voiceTail string
	voiceRow  bool

	matrix *client.Client
}

// NewFileMessage creates a new FileMessage object with the provided values and the default state.
func NewFileMessage(room *store.RoomStore, matrix *client.Client, evt *database.Event, content *event.MessageEventContent) *UIMessage {
	var url id.ContentURI
	var isEncrypted bool
	if content.File != nil {
		url = content.File.URL.ParseOrIgnore()
		isEncrypted = true
	} else {
		url = content.URL.ParseOrIgnore()
	}
	mimeType := ""
	if content.Info != nil {
		mimeType = content.Info.MimeType
	}
	link := gjson.GetBytes(evt.GetContent(), "external_url").Str
	if link == "" {
		link = FirstURL(content.Body)
	}
	fm := &FileMessage{
		Type:        content.MsgType,
		Body:        content.Body,
		FileName:    content.FileName,
		MimeType:    mimeType,
		LinkURL:     link,
		URL:         url,
		IsEncrypted: isEncrypted,
		eventID:     evt.ID,
		matrix:      matrix,
	}
	if info := content.Info; info != nil {
		fm.IsGIF = info.MauGIF || info.MimeType == "image/gif"
		fm.size = info.Size
		if info.ThumbnailFile != nil {
			fm.thumbURL, fm.thumbEncrypted = info.ThumbnailFile.URL.ParseOrIgnore(), true
		} else {
			fm.thumbURL = info.ThumbnailURL.ParseOrIgnore()
		}
		if content.MsgType == event.MsgVideo && info.Duration > 0 {
			fm.Duration = time.Duration(info.Duration) * time.Millisecond
		}
	}
	if content.MsgType == event.MsgAudio {
		fm.setAudio(content, evt.ID)
	}
	return newUIMessage(room, evt, content, "", fm)
}

func (msg *FileMessage) setAudio(content *event.MessageEventContent, eventID id.EventID) {
	ms := 0
	if content.Info != nil {
		ms = content.Info.Duration
	}
	var wave []int
	if content.MSC1767Audio != nil {
		ms = max(ms, content.MSC1767Audio.Duration)
		wave = content.MSC1767Audio.Waveform
	}
	msg.Duration = time.Duration(ms) * time.Millisecond
	msg.levels = waveformLevels(wave)
	if len(wave) == 0 {
		msg.levels, msg.synthetic = syntheticLevels(eventID.String()), true
	}
	// Voice notes need no label; other audio shows its name.
	if content.MSC3245Voice == nil {
		name := content.FileName
		if name == "" {
			name = content.Body
		}
		msg.voiceTail = " · " + name
	}
}

func (msg *FileMessage) Clone() MessageRenderer {
	return &FileMessage{
		Type:        msg.Type,
		Body:        msg.Body,
		FileName:    msg.FileName,
		MimeType:    msg.MimeType,
		LinkURL:     msg.LinkURL,
		URL:         msg.URL,
		IsEncrypted: msg.IsEncrypted,
		kittyPNG:    msg.kittyPNG, // never modified, only replaced, so sharing it is safe
		imgW:        msg.imgW,
		imgH:        msg.imgH,
		downloaded:  msg.downloaded,
		eventID:     msg.eventID,
		IsSticker:   msg.IsSticker,
		Duration:    msg.Duration,
		levels:      msg.levels,
		synthetic:   msg.synthetic,
		voiceTail:   msg.voiceTail,
		matrix:      msg.matrix,
	}
}

// EventID is the message's event, used to match the playing voice note.
func (msg *FileMessage) EventID() id.EventID {
	return msg.eventID
}

func (msg *FileMessage) NotificationContent() string {
	if msg.IsGIF {
		return "Sent a GIF"
	}
	switch msg.Type {
	case event.MsgImage:
		return "Sent an image"
	case event.MsgAudio:
		return "Sent an audio file"
	case event.MsgVideo:
		return "Sent a video"
	case event.MsgFile:
		fallthrough
	default:
		return "Sent a file"
	}
}

// PlainText is the file's name and its caption, for copying and search. The download URL is left out: it's the
// local backend's, which needs your login, so it only works from inside the app (Space opens the file).
func (msg *FileMessage) PlainText() string {
	if caption := msg.Caption(); caption != "" {
		return msg.DisplayName() + "\n" + caption
	}
	return msg.DisplayName()
}

// DisplayName is what to call the file: its filename, else the body (older bridges put the name there), else its
// kind. Bridges like WhatsApp's send documents with the name in filename and an empty body when there's no caption.
func (msg *FileMessage) DisplayName() string {
	switch {
	case msg.FileName != "":
		return msg.FileName
	case strings.TrimSpace(msg.Body) != "":
		return msg.Body
	}
	switch {
	case msg.IsSticker:
		return "Sticker"
	case msg.IsGIF:
		return "GIF"
	case msg.Type == event.MsgImage:
		return "Image"
	case msg.Type == event.MsgVideo:
		return "Video"
	case msg.Type == event.MsgAudio:
		return "Audio"
	}
	return "File"
}

// fileIcons are Nerd Font file glyphs by kind (Font Awesome's file-*-o set).
var fileIcons = map[string]string{
	"pdf": "\uf1c1", "image": "\uf1c5", "audio": "\uf1c7", "video": "\uf1c8", "archive": "\uf1c6",
	"doc": "\uf1c2", "sheet": "\uf1c3", "slides": "\uf1c4", "code": "\uf1c9", "file": "\uf15b",
}

// fileKind sorts a file into one of fileIcons' kinds, by type and then by extension.
func (msg *FileMessage) fileKind() string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(msg.DisplayName()), "."))
	switch {
	case msg.Type == event.MsgImage || strings.HasPrefix(msg.MimeType, "image/"):
		return "image"
	case msg.Type == event.MsgVideo || strings.HasPrefix(msg.MimeType, "video/"):
		return "video"
	case msg.Type == event.MsgAudio || strings.HasPrefix(msg.MimeType, "audio/"):
		return "audio"
	case ext == "pdf" || msg.MimeType == "application/pdf":
		return "pdf"
	}
	switch ext {
	case "zip", "rar", "7z", "tar", "gz", "tgz", "xz", "bz2":
		return "archive"
	case "doc", "docx", "odt", "rtf", "txt", "md", "pages":
		return "doc"
	case "xls", "xlsx", "ods", "csv", "numbers":
		return "sheet"
	case "ppt", "pptx", "odp", "key":
		return "slides"
	case "go", "py", "js", "ts", "json", "html", "css", "sh", "c", "cpp", "rs", "java", "yaml", "yml":
		return "code"
	}
	return "file"
}

// fileLine is the one-line form of a file: "  AI_Engineer_Interview_Questions.pdf · PDF · 1.2 MB".
func (msg *FileMessage) fileLine() string {
	name := msg.DisplayName()
	parts := []string{fileIcons[msg.fileKind()] + " " + name}
	if ext := strings.TrimPrefix(filepath.Ext(name), "."); ext != "" && len(ext) <= 5 && ext != name {
		parts = append(parts, strings.ToUpper(ext))
	}
	if msg.size > 0 {
		parts = append(parts, humanFileSize(int64(msg.size)))
	}
	return strings.Join(parts, " · ")
}

func humanFileSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func (msg *FileMessage) String() string {
	return fmt.Sprintf(`&messages.FileMessage{Body="%s", URL="%s", Encrypted=%t}`, msg.Body, msg.URL, msg.IsEncrypted)
}

// DownloadPreview fetches the image in the background; when it lands, the
// message buffer is invalidated and a repaint requested, so the "Download
// media" placeholder upgrades to an inline rendering.
func (msg *FileMessage) DownloadPreview(uiMsg *UIMessage) {
	src, encrypted := msg.previewSource()
	if src.IsEmpty() || msg.downloaded || msg.downloading {
		return
	}
	msg.downloading = true
	go func() {
		defer debug.Recover()
		defer func() { msg.downloading = false }()
		data, err := msg.matrix.Download(src, encrypted)
		if err != nil {
			debug.Printf("Failed to download preview %s: %v", src, err)
			return
		}
		// Pre-encode a display-sized preview off the render thread; both the
		// kitty and the half-block path render from it so HD originals are
		// decoded at full resolution exactly once. The original is dropped.
		previewSlots <- struct{}{}
		pngData, err := encodeToPNG(data)
		if err != nil {
			// Animated webp and friends: let ffmpeg take the first frame.
			pngData, err = ffmpegFirstFramePNG(data)
		}
		<-previewSlots
		if err == nil {
			err = msg.setPreview(pngData)
		}
		if err != nil {
			debug.Print("Failed to prepare image preview:", err)
		}
		msg.downloaded = true
		uiMsg.bufferedWidth = -1
		RequestRender()
	}()
}

// videoPreviewMaxBytes caps the videos downloaded just to show their first frame (when the bridge sent no thumbnail).
const videoPreviewMaxBytes = 16 << 20

// previewSource is what the inline picture is made from: an image itself; a video's thumbnail, else for GIFs and
// small videos the video, whose first frame ffmpeg takes. Empty means no picture.
func (msg *FileMessage) previewSource() (src id.ContentURI, encrypted bool) {
	switch msg.Type {
	case event.MsgImage:
		return msg.URL, msg.IsEncrypted
	case event.MsgVideo:
		if !msg.thumbURL.IsEmpty() {
			return msg.thumbURL, msg.thumbEncrypted
		}
		if msg.IsGIF || (msg.size > 0 && msg.size <= videoPreviewMaxBytes) {
			return msg.URL, msg.IsEncrypted
		}
	}
	return id.ContentURI{}, false
}

// previewSlots limits how many images are decoded at once: a phone photo takes ~50 MB at full size, and opening a
// chat starts one decode per image.
var previewSlots = make(chan struct{}, 2)

// setPreview stores the display-sized PNG and its size, which layout needs even after the PNG is dropped.
func (msg *FileMessage) setPreview(pngData []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pngData))
	if err != nil {
		return err
	}
	msg.kittyPNG, msg.imgW, msg.imgH = pngData, cfg.Width, cfg.Height
	return nil
}

func (msg *FileMessage) ThumbnailPath() string {
	return "" // FIXME
	//return msg.matrix.GetCachePath(msg.Thumbnail)
}

func (msg *FileMessage) CalculateBuffer(prefs config.UserPreferences, width int, uiMsg *UIMessage) {
	if width < 2 {
		return
	}
	// Only image renderings get the link row; the text fallback already
	// shows the caption, which contains the link.
	msg.linkLine = nil
	msg.captionLines = nil
	msg.voiceRow = false

	// Reply previews keep the one-line text form.
	if msg.levels != nil && !prefs.BareMessageView && !uiMsg.IsReplyBubble {
		msg.voiceRow = true
		msg.buffer = nil
		msg.kittyRows = 0
		return
	}

	if prefs.BareMessageView || prefs.DisableImages || msg.imgW == 0 || msg.imgH == 0 {
		// The name, type and size; Space opens it. No download URL: it's the local backend's and needs your login.
		text := tstring.NewTString(msg.fileLine())
		if caption := msg.Caption(); caption != "" {
			text = text.Append("\n" + caption)
		}
		msg.buffer = calculateBufferWithText(prefs, text, width, uiMsg)
		return
	}

	// The preview's size was stored when it was made, so layout works even after the PNG was dropped.
	img := image.Config{Width: msg.imgW, Height: msg.imgH}

	// Kitty placeholder path: real pixels instead of half-blocks. Reply
	// bubbles keep the text fallback; a virtual placement has one geometry
	// per image, and the bubble preview would fight the full-size one.
	if (len(msg.kittyPNG) > 0 || kittyTransmitted(msg.URL.String())) && !uiMsg.IsReplyBubble && kittyUsable(prefs.ImageProtocol) {
		limitCols, maxRows := msg.imageLimits()
		maxCols := min(width-2, limitCols)
		cols := maxCols
		// A cell is roughly twice as tall as wide.
		rows := (img.Height*cols + img.Width) / (img.Width * 2)
		if rows > maxRows {
			rows = maxRows
			cols = rows * 2 * img.Width / img.Height
			if cols > maxCols {
				cols = maxCols
			}
		}
		if rows < 1 {
			rows = 1
		}
		if cols < 1 {
			cols = 1
		}
		msg.kittyCols = cols
		msg.kittyRows = rows
		msg.buffer = nil
		msg.linkLine = msg.makeLinkLine(prefs, width)
		msg.captionLines = msg.makeCaption(prefs, width, uiMsg)
		return
	}
	msg.kittyRows = 0
	// Fit into a bounding box: each terminal row is two pixels tall, so a
	// 16-row cap means 32 pixels of height. Never upscale.
	limitCols, limitRows := msg.imageLimits()
	maxCols := min(width-2, limitCols)
	maxRowsPx := limitRows * 2
	pxWidth := img.Width
	if pxWidth > maxCols {
		pxWidth = maxCols
	}
	if h := img.Height * pxWidth / img.Width; h > maxRowsPx {
		pxWidth = maxRowsPx * img.Width / img.Height
	}
	if pxWidth < 1 {
		pxWidth = 1
	}

	if len(msg.kittyPNG) == 0 {
		// The PNG went to the terminal and was dropped; half-blocks need it again, so fetch it once more.
		msg.downloaded = false
		msg.DownloadPreview(uiMsg)
		msg.buffer = []tstring.TString{tstring.NewTString("Loading image…")}
		return
	}
	ansFile, err := ansimage.NewScaledFromReader(bytes.NewReader(msg.kittyPNG), 0, pxWidth, color.Black)
	if err != nil {
		msg.buffer = []tstring.TString{tstring.NewColorTString("Failed to display image", tcell.ColorRed)}
		debug.Print("Failed to display image:", err)
		return
	}

	msg.buffer = ansFile.Render()
	msg.linkLine = msg.makeLinkLine(prefs, width)
	msg.captionLines = msg.makeCaption(prefs, width, uiMsg)
	if !uiMsg.IsReplyBubble && (prefs.ImageProtocol == "" || prefs.ImageProtocol == "auto") {
		noteLowResImages()
	}
}

// OnLowResImages is called once per session, the first time an image is drawn in half-blocks because the terminal
// can't show kitty graphics (not when you chose image_protocol: ansi, nor for reply previews, which always are).
var OnLowResImages func()

var lowResOnce sync.Once

func noteLowResImages() {
	lowResOnce.Do(func() {
		if OnLowResImages != nil {
			go OnLowResImages()
		}
	})
}

// Caption is the text sent with the media: the body when a filename is set
// separately. A caption that only repeats the link row is dropped.
func (msg *FileMessage) Caption() string {
	if msg.FileName == "" || msg.Body == msg.FileName {
		return ""
	}
	caption := msg.Body
	if msg.LinkURL != "" {
		caption = strings.ReplaceAll(caption, "["+msg.LinkURL+"]("+msg.LinkURL+")", "")
		caption = strings.ReplaceAll(caption, msg.LinkURL, "")
	}
	return strings.TrimSpace(caption)
}

func (msg *FileMessage) makeCaption(prefs config.UserPreferences, width int, uiMsg *UIMessage) []tstring.TString {
	caption := msg.Caption()
	if caption == "" {
		return nil
	}
	return calculateBufferWithText(prefs, tstring.NewTString(caption), width, uiMsg)
}

// Image size caps in cells: photos up to 48×16; stickers about 150px square,
// their usual size in chat apps.
const (
	photoMaxCols, photoMaxRows     = 48, 16
	stickerMaxCols, stickerMaxRows = 16, 8
)

func (msg *FileMessage) imageLimits() (cols, rows int) {
	if msg.IsSticker {
		return stickerMaxCols, stickerMaxRows
	}
	return photoMaxCols, photoMaxRows
}

// makeLinkLine renders the source post as a dim, clickable row under the
// thumbnail, e.g. "▶ instagram.com/reel/AbCdEfGhIjK".
func (msg *FileMessage) makeLinkLine(prefs config.UserPreferences, width int) tstring.TString {
	if msg.LinkURL == "" {
		if badge := msg.MediaBadge(); badge != "" {
			return tstring.NewStyleTString(badge, tcell.StyleDefault.Foreground(tcell.ColorGray))
		}
		return nil
	}
	label := "▶ " + shortLink(msg.LinkURL)
	style := tcell.StyleDefault.Foreground(tcell.ColorGray)
	if prefs.EnableInlineURLs() {
		style = style.Url(msg.LinkURL).UrlId(msg.eventID.String() + "-link")
	} else {
		// Without hyperlinks the full URL has to be visible to be usable.
		label = "▶ " + msg.LinkURL
	}
	if runewidth.StringWidth(label) > width-1 {
		label = runewidth.Truncate(label, width-1, "…")
	}
	return tstring.NewStyleTString(label, style)
}

// MediaBadge is the row under a GIF or video's picture, so it isn't mistaken for a photo: "GIF" or "▶ 0:12".
func (msg *FileMessage) MediaBadge() string {
	switch {
	case msg.IsGIF:
		return "GIF"
	case msg.Type != event.MsgVideo:
		return ""
	case msg.Duration <= 0:
		return "▶ Video"
	}
	secs := int(msg.Duration.Round(time.Second) / time.Second)
	if secs >= 3600 {
		return fmt.Sprintf("▶ %d:%02d:%02d", secs/3600, secs/60%60, secs%60)
	}
	return fmt.Sprintf("▶ %d:%02d", secs/60, secs%60)
}

// shortLink drops the scheme, www., query string and trailing slash.
func shortLink(link string) string {
	link = strings.TrimPrefix(strings.TrimPrefix(link, "https://"), "http://")
	link = strings.TrimPrefix(link, "www.")
	if i := strings.IndexAny(link, "?#"); i != -1 {
		link = link[:i]
	}
	return strings.TrimSuffix(link, "/")
}

// FirstURL returns the first http(s) URL in a message body. Bridged link
// posts, like Instagram reels, carry it bracketed: "[https://…](https://…)".
// Anything that isn't a real web address is skipped: it would be handed to
// the system's opener, which runs files and other schemes.
func FirstURL(body string) string {
	for rest := body; ; {
		idx := strings.Index(rest, "http")
		if idx == -1 {
			return ""
		}
		link := rest[idx:]
		if end := strings.IndexAny(link, " ]\n)"); end != -1 {
			link = link[:end]
		}
		if IsWebURL(link) {
			return link
		}
		rest = rest[idx+len("http"):]
	}
}

// IsWebURL reports whether s is an http or https address with a host.
func IsWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !strings.Contains(s, `\`)
}

func (msg *FileMessage) Height() int {
	if msg.voiceRow {
		return 1
	}
	base := len(msg.buffer)
	if msg.kittyRows > 0 {
		base = msg.kittyRows
	}
	if msg.linkLine != nil {
		base++
	}
	return base + len(msg.captionLines)
}

func (msg *FileMessage) Draw(screen mauview.Screen, uiMsg *UIMessage) {
	if msg.voiceRow {
		msg.drawVoice(screen)
		return
	}
	rows := len(msg.buffer)
	drewKitty := false
	if msg.kittyRows > 0 && measuring {
		for y := 0; y < msg.kittyRows; y++ {
			for x := 0; x < msg.kittyCols; x++ {
				screen.SetContent(x, y, kittyPlaceholder, nil, tcell.StyleDefault)
			}
		}
		rows, drewKitty = msg.kittyRows, true
	} else if msg.kittyRows > 0 {
		img := kittyImageFor(msg.URL.String())
		if len(msg.kittyPNG) == 0 && !kittyTransmitted(msg.URL.String()) {
			// The terminal lost it (see ForgetKittyImages) and our copy was dropped: fetch it again, keep its space.
			msg.downloaded = false
			msg.DownloadPreview(uiMsg)
			rows, drewKitty = msg.kittyRows, true
		} else if graphicsEnsurePlaced(img, msg.kittyPNG, msg.kittyCols, msg.kittyRows) {
			msg.kittyPNG = nil // the terminal keeps the image now
			// Foreground color carries the image ID; diacritics carry the
			// cell's position in the virtual placement grid.
			style := tcell.StyleDefault.Foreground(tcell.NewRGBColor(
				int32(img.id>>16&0xff), int32(img.id>>8&0xff), int32(img.id&0xff)))
			for y := 0; y < msg.kittyRows; y++ {
				for x := 0; x < msg.kittyCols; x++ {
					screen.SetContent(x, y, kittyPlaceholder,
						[]rune{kittyRowColDiacritics[y], kittyRowColDiacritics[x]}, style)
				}
			}
			rows = msg.kittyRows
			drewKitty = true
		} else if len(msg.kittyPNG) == 0 && !kittyTransmitted(msg.URL.String()) {
			// It has to be made anew (zoom, theme) and our copy was dropped: fetch it again, keep its space.
			msg.downloaded = false
			msg.DownloadPreview(uiMsg)
			rows, drewKitty = msg.kittyRows, true
		}
		// Terminal refused; fall back to text until the next recalculation.
	}
	if !drewKitty {
		for y, line := range msg.buffer {
			line.Draw(screen, 0, y)
		}
	}
	if msg.linkLine != nil {
		msg.linkLine.Draw(screen, 0, rows)
		rows++
	}
	for i, line := range msg.captionLines {
		line.Draw(screen, 0, rows+i)
	}
}
