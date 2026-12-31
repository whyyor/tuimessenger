package tui

import (
	"hash/fnv"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// An avatar tile is 4×2 cells, which is about square on screen.
const (
	avatarWidth  = 4
	avatarHeight = 2
)

// initials are one or two letters for a chat's name: "Maya Rao" → MR, "Maya" → MA, a phone number → #.
func initials(name string) string {
	var words [][]rune
	for _, word := range strings.Fields(name) {
		var letters []rune
		for _, r := range word {
			if unicode.IsLetter(r) {
				letters = append(letters, unicode.ToUpper(r))
			}
		}
		if len(letters) > 0 {
			words = append(words, letters)
		}
	}
	var out string
	switch {
	case len(words) == 0:
		return "#"
	case len(words) > 1:
		out = string([]rune{words[0][0], words[1][0]})
	default:
		out = string(words[0][:min(2, len(words[0]))])
	}
	// Two wide letters (李雷) would fill the tile edge to edge.
	return runewidth.Truncate(out, 2, "")
}

// avatarColor is a chat's tile colour: always the same one, from the theme's pill colours.
func avatarColor(roomID id.RoomID) tcell.Color {
	colors := [...]tcell.Color{ColorPillYellow, ColorPillPink, ColorPillGreen, ColorPillBlue, ColorPillViolet}
	h := fnv.New32a()
	_, _ = h.Write([]byte(roomID))
	return colors[h.Sum32()%uint32(len(colors))]
}

// avatarTint is how much of the chat's colour is in its tile, in percent; the rest is the background.
const avatarTint = 26

// avatarColors are a chat's letter colour and the dark tint of it behind them.
func avatarColors(roomID id.RoomID, dim bool) (text, tile tcell.Color) {
	text = avatarColor(roomID)
	if dim {
		text = ColorStatusText
	}
	back := ColorBackground
	if !back.Valid() {
		back = tcell.NewHexColor(0x0b0e13) // the terminal's own, which we can't know: assume a dark one
	}
	return text, mixColor(back, text, avatarTint)
}

// drawAvatar draws a chat's tile at x, y: its photo if those are on and it has one, else its initials in the chat's
// colour. Where the terminal shows images they're in the middle and the tile is a little lower than its two rows, which
// leaves a gap to the next chat's; else they're text on the first row, and a hairline is the gap.
func drawAvatar(screen mauview.Screen, matrix *client.Client, prefs *config.UserPreferences, x, y int, room *store.RoomListEntry, selected, dim bool) {
	row, behind := tcell.ColorDefault, ColorPane
	if selected {
		row, behind = ColorBarBackground, ColorBarBackground
	}
	protocol := prefs.ImageProtocol
	photos := prefs.Avatars == "photos" && !prefs.DisableImages && !prefs.DisableDownloads
	if photos && drawAvatarPhoto(screen, matrix, protocol, x, y, room.Avatar, row, dim) {
		return
	}
	text, tile := avatarColors(room.RoomID, dim)
	letters := initials(room.Name)
	if drawAvatarImage(screen, protocol, x, y, letters, tile, text, row) {
		return
	}
	style := tcell.StyleDefault.Background(tile).Foreground(text).Bold(true)
	widget.WriteLinePadded(screen, mauview.AlignLeft, "", x, y, avatarWidth, style)
	width := runewidth.StringWidth(letters)
	widget.WriteLine(screen, mauview.AlignLeft, letters, x+(avatarWidth-width)/2, y, width, style)
	for col := range avatarWidth {
		screen.SetContent(x+col, y+1, '▁', nil, style.Foreground(behind).Bold(false))
	}
}
