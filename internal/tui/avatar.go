package tui

import (
	"hash/fnv"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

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

// drawAvatar draws a chat's tile at x, y: its initials in the chat's colour on a dark tint of it. They're in the
// middle where the terminal shows images, else text on the first row.
func drawAvatar(screen mauview.Screen, protocol string, x, y int, roomID id.RoomID, name string, dim bool) {
	text := avatarColor(roomID)
	if dim {
		text = ColorStatusText
	}
	back := ColorBackground
	if !back.Valid() {
		back = tcell.NewHexColor(0x0b0e13) // the terminal's own, which we can't know: assume a dark one
	}
	tile := mixColor(back, text, avatarTint)
	letters := initials(name)
	if drawAvatarImage(screen, protocol, x, y, letters, tile, text) {
		return
	}
	style := tcell.StyleDefault.Background(tile).Foreground(text).Bold(true)
	for row := range avatarHeight {
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", x, y+row, avatarWidth, style)
	}
	width := runewidth.StringWidth(letters)
	widget.WriteLine(screen, mauview.AlignLeft, letters, x+(avatarWidth-width)/2, y, width, style)
}
