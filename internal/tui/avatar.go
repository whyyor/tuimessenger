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

// drawAvatar draws a chat's tile at x, y: its initials on a solid square, with the network's icon in a notch in the
// bottom right corner. row is the row's own style, whose background shows in the notch.
func drawAvatar(screen mauview.Screen, x, y int, roomID id.RoomID, name, bridge string, row tcell.Style, dim bool) {
	_, back, _ := row.Decompose()
	color, text := avatarColor(roomID), ColorOnPill
	if dim {
		color, text = ColorBorder, ColorStatusText
	}
	tile := tcell.StyleDefault.Background(color).Foreground(text).Bold(true)
	widget.WriteLinePadded(screen, mauview.AlignLeft, "", x, y, avatarWidth, tile)
	letters := initials(name)
	width := runewidth.StringWidth(letters)
	widget.WriteLine(screen, mauview.AlignLeft, letters, x+(avatarWidth-width)/2, y, width, tile)

	// A thin line of background under the tile keeps it apart from the next chat's. It's drawn reversed, because the
	// terminal's own background can't be used as a text colour.
	edge := tcell.StyleDefault.Foreground(color).Background(back).Reverse(true)
	for col := range avatarWidth - 1 {
		screen.SetContent(x+col, y+1, '▁', nil, edge)
	}
	icon, iconColor := BridgeIconColor(bridge)
	if dim {
		iconColor = ColorStatusText
	}
	widget.WriteLine(screen, mauview.AlignLeft, icon, x+avatarWidth-1, y+1, 1, tcell.StyleDefault.Foreground(iconColor).Background(back))
}
