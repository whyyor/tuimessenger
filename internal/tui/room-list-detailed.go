package tui

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// detailed says whether each chat gets two lines: avatar, name and time, then the last message and unread count.
func (list *RoomList) detailed() bool {
	return list.parent != nil && list.parent.config != nil && list.parent.config.Preferences.SidebarStyle != "compact"
}

// detailedRowHeight is an empty row, then the two rows of avatar and text.
const detailedRowHeight = 1 + avatarHeight

// rowHeight is how many screen rows one chat takes.
func (list *RoomList) rowHeight() int {
	if list.detailed() {
		return detailedRowHeight
	}
	return 1
}

// visible is how many whole chats fit on screen.
func (list *RoomList) visible() int {
	if list.detailed() {
		return detailedVisible(list.height)
	}
	return max(list.height, 1)
}

// detailedVisible is how many two-line chats fit in height rows, with half a row for the selection under the last.
func detailedVisible(height int) int {
	return max((height-1)/detailedRowHeight, 1)
}

// chatRow is how a two-line chat is drawn; the sidebar and Ctrl+k share it.
type chatRow struct {
	width    int
	selected bool
	marker   tcell.Color // the line beside the selection
	muted    bool
	draft    bool
	now      time.Time
}

// drawDetailed draws one chat from row y: an empty row, then its avatar beside name and time, and network, last
// message and unread count. Columns: the selection's line in 0, the avatar from 2, text after it, one empty at the
// right. The selection also takes half of the empty rows above and below.
func (list *RoomList) drawDetailed(screen mauview.Screen, y int, room *store.RoomListEntry, opts chatRow) {
	prefs := &list.parent.config.Preferences
	selected, muted := opts.selected, opts.muted
	loggedOut := networkLoggedOut(room.Bridge) // shown only by show_logged_out, or while open
	unread := (room.MarkedUnread || !room.UnreadCounts.IsZero()) && !muted

	row := tcell.StyleDefault
	if selected {
		row = row.Background(ColorBarBackground)
		drawSelection(screen, y, opts.width, opts.marker)
	}
	y++
	dim := row.Foreground(ColorStatusText)
	name, preview := row.Bold(unread || selected), dim
	if unread {
		preview = row.Foreground(softText())
	}
	if loggedOut {
		name, preview = dim, dim
	}

	x := chatTextColumn(prefs)
	if prefs.Avatars != "off" {
		drawAvatar(screen, prefs.ImageProtocol, avatarColumn, y, room.RoomID, room.Name, loggedOut)
	}
	right := opts.width - 1 // the text ends before this column

	end := right
	if when := listTime(room.SortingTimestamp, prefs.TimestampStyle, opts.now); when != "" {
		end = writeRight(screen, when, end, y, dim)
	}
	writeNameAlias(screen, x, y, max(end-x, 0), room.Name, list.parent.showAlias(room.RoomID), name, aliasDim(row))

	end = right
	if count := unreadLabel(room); count != "" {
		style := dim
		if !muted && !loggedOut {
			color := ColorUnreadBadge
			if room.UnreadHighlights > 0 {
				color = ColorUnreadHighlight
			}
			count, style = " "+count+" ", tcell.StyleDefault.Background(color).Foreground(textOn(color)).Bold(true)
		}
		end = writeRight(screen, count, end, y+1, style)
	}
	if muted {
		end = writeRight(screen, mutedIcon, end, y+1, dim)
	}
	if opts.draft {
		end = writeRight(screen, draftIcon, end, y+1, dim)
	}
	icon, iconColor := BridgeIconColor(room.Bridge)
	if loggedOut {
		iconColor = ColorStatusText
	}
	widget.WriteLine(screen, mauview.AlignLeft, icon, x, y+1, 2, row.Foreground(iconColor))
	x += 2
	if prefs.MessagePreviews && end > x {
		text := runewidth.Truncate(list.chatPreview(room), end-x, "…")
		widget.WriteLine(screen, mauview.AlignLeft, text, x, y+1, end-x, preview)
	}
}

// drawSelection draws the selected chat's background from the lower half of row y to the upper half of the one after
// the chat, and its line in the right half of column 0: touching the background, it needs no third colour in a cell.
func drawSelection(screen mauview.Screen, y, width int, marker tcell.Color) {
	line, half := tcell.StyleDefault.Foreground(marker), tcell.StyleDefault.Foreground(ColorBarBackground)
	bottom := y + detailedRowHeight
	for x := 1; x < width; x++ {
		screen.SetContent(x, y, '▄', nil, half)
		screen.SetContent(x, bottom, '▀', nil, half)
	}
	screen.SetContent(0, y, '▗', nil, line)
	screen.SetContent(0, bottom, '▝', nil, line)
	for row := y + 1; row < bottom; row++ {
		screen.SetContent(0, row, '▐', nil, line)
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", 1, row, width-1, tcell.StyleDefault.Background(ColorBarBackground))
	}
}

// softText lies between dim and normal text: an unread message, a little quieter than the name above it.
func softText() tcell.Color {
	text := ColorText
	if !text.Valid() {
		text = tcell.NewHexColor(0xe6e6e6)
	}
	return mixColor(ColorStatusText, text, 45)
}

// textOn is a readable text colour on a solid block of color.
func textOn(color tcell.Color) tcell.Color {
	if luminance(color) > 0.5 {
		return tcell.NewHexColor(0x1f1f28)
	}
	return tcell.NewHexColor(0xfff1f3)
}

// avatarColumn is where a two-line chat's avatar starts.
const avatarColumn = 2

// chatTextColumn is where a two-line chat's name and message start.
func chatTextColumn(prefs *config.UserPreferences) int {
	if prefs.Avatars == "off" {
		return avatarColumn
	}
	return avatarColumn + avatarWidth + 2
}

// writeRight writes text ending before column end, and returns where what's left of it must end (one space between).
func writeRight(screen mauview.Screen, text string, end, y int, style tcell.Style) int {
	width := runewidth.StringWidth(text)
	widget.WriteLine(screen, mauview.AlignLeft, text, end-width, y, width, style)
	return end - width - 1
}

// unreadLabel is a chat's unread count, ● when it's only marked unread, or "".
func unreadLabel(room *store.RoomListEntry) string {
	switch {
	case room.UnreadMessages > 99:
		return "99+"
	case room.UnreadMessages > 0:
		return strconv.Itoa(room.UnreadMessages)
	case room.MarkedUnread:
		return "●"
	}
	return ""
}

// listTime is when a chat's last message came, in the chat's own timestamp style; absolute shows the date for
// anything before today.
func listTime(at time.Time, style string, now time.Time) string {
	if at.Unix() <= 0 || style == "off" {
		return ""
	}
	if style != "absolute" {
		return formatRelative(at, now)
	}
	at = at.In(now.Location())
	switch {
	case at.YearDay() == now.YearDay() && at.Year() == now.Year():
		return at.Format("15:04")
	case at.Year() == now.Year():
		return at.Format("2 Jan")
	}
	return at.Format("Jan 2006")
}

// sidebarWidths are the widths Ctrl+p steps through; tuimessenger.yaml takes any from 20 to 80.
var sidebarWidths = []int{25, 32, 38, 44, 50}

// nextSidebarWidth is the next wider step, or the first after the widest.
func nextSidebarWidth(current int) int {
	if i := slices.IndexFunc(sidebarWidths, func(w int) bool { return w > current }); i >= 0 {
		return sidebarWidths[i]
	}
	return sidebarWidths[0]
}

// sidebarItems are Ctrl+p's settings for how the chat list looks.
func (view *MainView) sidebarItems() []*paletteItem {
	prefs := &view.config.Preferences
	set := func(key string, change func()) func() {
		return func() {
			change()
			pinnedNote(key)
			view.config.Save()
			if selected := view.roomList.SelectedRoom(); selected != "" {
				view.roomList.SetSelected(selected) // the rows' height may have changed: keep it in view
			}
			RequestRepaint()
		}
	}
	cmd := func(title, detail string, run func()) *paletteItem {
		return &paletteItem{section: sectionCommands, title: title, detail: detail, run: run}
	}
	names := map[bool]string{true: "compact", false: "detailed"}
	compact := prefs.SidebarStyle == "compact"
	width := sidebarWidthFor(prefs, 1<<20) // what's asked for, whatever the window
	next := nextSidebarWidth(width)
	items := []*paletteItem{
		cmd("Chat list and Ctrl+k: "+names[compact]+" → "+names[!compact], "", set("sidebar_style", func() {
			prefs.SidebarStyle = map[bool]string{true: "compact"}[!compact]
		})).with("sidebar style density rows switcher"),
		cmd(fmt.Sprintf("Sidebar width: %d → %d", width, next), "", set("sidebar_width", func() {
			prefs.SidebarWidth = next
		})).with("chat list wider narrower size"),
	}
	if compact {
		return items // the rest only shows in the detailed list
	}
	off := prefs.Avatars == "off"
	avatars := map[bool]string{true: "off", false: "initials"}
	return append(items,
		cmd("Avatars: "+avatars[off]+" → "+avatars[!off], "", set("avatars", func() {
			prefs.Avatars = map[bool]string{true: "off"}[!off]
		})).with("profile picture photo sidebar"),
		cmd("Message previews in the chat list and Ctrl+k: "+onOff(prefs.MessagePreviews)+" → "+onOff(!prefs.MessagePreviews), "", set("message_previews", func() {
			prefs.MessagePreviews = !prefs.MessagePreviews
		})).with("last message privacy hide"))
}
