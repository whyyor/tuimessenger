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
	return pickColor(string(roomID), ColorPillYellow, ColorPillPink, ColorPillGreen, ColorPillBlue, ColorPillViolet)
}

// personColor is someone's colour in a group, for their name and tile. Violet is yours.
func personColor(userID id.UserID) tcell.Color {
	return pickColor(string(userID), ColorPillYellow, ColorPillPink, ColorPillGreen, ColorPillBlue)
}

func pickColor(key string, colors ...tcell.Color) tcell.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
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
	return text, tileTint(text)
}

// tileTint is the dark tint of a colour behind letters in it.
func tileTint(color tcell.Color) tcell.Color {
	back := ColorBackground
	if !back.Valid() {
		back = tcell.NewHexColor(0x0b0e13) // the terminal's own, which we can't know: assume a dark one
	}
	return mixColor(back, color, avatarTint)
}

// drawAvatar draws a chat's tile at x, y: its photo if those are on and it has one, else its initials in the chat's
// colour. Where the terminal shows images they're in the middle and the tile is a little lower than its two rows, which
// leaves a gap to the next chat's; else they're text on the first row, and a hairline is the gap.
func drawAvatar(screen mauview.Screen, matrix *client.Client, prefs *config.UserPreferences, x, y int, room *store.RoomListEntry, selected, dim bool) {
	row, behind := tcell.ColorDefault, ColorPane
	if selected {
		row, behind = ColorBarBackground, ColorBarBackground
	}
	if drawAvatarPhoto(screen, matrix, prefs, x, y, avatarWidth, avatarHeight, room.Avatar, row, dim) {
		return
	}
	text, tile := avatarColors(room.RoomID, dim)
	drawInitials(screen, prefs, x, y, room.Name, text, tile, row, behind)
}

// drawTile is a sender's tile in a group: their photo, else their initials in the colour of their name.
func drawTile(screen mauview.Screen, matrix *client.Client, prefs *config.UserPreferences, x, y int, photo id.ContentURI, name string, color, row, behind tcell.Color) {
	if !drawAvatarPhoto(screen, matrix, prefs, x, y, avatarWidth, avatarHeight, photo, row, false) {
		drawInitials(screen, prefs, x, y, name, color, tileTint(color), row, behind)
	}
}

// drawInitials draws a tile with a name's initials. behind is the colour of the gap under it where the terminal shows
// no images; ColorDefault leaves none.
func drawInitials(screen mauview.Screen, prefs *config.UserPreferences, x, y int, name string, text, tile, row, behind tcell.Color) {
	letters := initials(name)
	if drawAvatarImage(screen, prefs.ImageProtocol, x, y, letters, tile, text, row) {
		return
	}
	style := tcell.StyleDefault.Background(tile).Foreground(text).Bold(true)
	widget.WriteLinePadded(screen, mauview.AlignLeft, "", x, y, avatarWidth, style)
	width := runewidth.StringWidth(letters)
	widget.WriteLine(screen, mauview.AlignLeft, letters, x+(avatarWidth-width)/2, y, width, style)
	if behind == tcell.ColorDefault {
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", x, y+1, avatarWidth, style)
		return
	}
	for col := range avatarWidth {
		screen.SetContent(x+col, y+1, '▁', nil, style.Foreground(behind).Bold(false))
	}
}
