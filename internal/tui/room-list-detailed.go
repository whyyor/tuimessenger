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
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// detailed says whether each chat gets two lines: avatar, name and time, then the last message and unread count.
func (list *RoomList) detailed() bool {
	return list.parent != nil && list.parent.config != nil && list.parent.config.Preferences.SidebarStyle != "compact"
}

// rowHeight is how many screen rows one chat takes.
func (list *RoomList) rowHeight() int {
	if list.detailed() {
		return avatarHeight
	}
	return 1
}

// visible is how many whole chats fit on screen.
func (list *RoomList) visible() int {
	return max(list.height/list.rowHeight(), 1)
}

// drawDetailed draws one chat on rows y and y+1. Columns: the selection's ▌ in 0, the avatar from 2, text after it,
// and one left empty at the right.
func (list *RoomList) drawDetailed(screen mauview.Screen, y int, room *store.RoomListEntry, muted bool, now time.Time) {
	prefs := &list.parent.config.Preferences
	selected := room.RoomID == list.selected
	loggedOut := networkLoggedOut(room.Bridge) // shown only by show_logged_out, or while open
	unread := (room.MarkedUnread || !room.UnreadCounts.IsZero()) && !muted

	row := tcell.StyleDefault
	if selected {
		row = row.Background(ColorBarBackground)
	}
	for line := range avatarHeight {
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", 0, y+line, list.width, row)
		if selected {
			screen.SetContent(0, y+line, '▌', nil, row.Foreground(ColorSelectionBackground))
		}
	}
	dim := row.Foreground(ColorStatusText)
	name, preview := row.Bold(unread || selected), dim
	if unread {
		preview = row
	}
	if loggedOut {
		name, preview = dim, dim
	}

	x := 2
	if prefs.Avatars == "off" {
		icon, color := BridgeIconColor(room.Bridge)
		if loggedOut {
			color = ColorStatusText
		}
		widget.WriteLine(screen, mauview.AlignLeft, icon, x, y, 2, row.Foreground(color))
		x += 2
	} else {
		drawAvatar(screen, x, y, room.RoomID, room.Name, room.Bridge, row, loggedOut)
		x += avatarWidth + 1
	}
	right := list.width - 1 // the text ends before this column

	end := right
	if when := listTime(room.SortingTimestamp, prefs.TimestampStyle, now); when != "" {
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
			count, style = " "+count+" ", tcell.StyleDefault.Background(color).Foreground(ColorOnPill).Bold(true)
		}
		end = writeRight(screen, count, end, y+1, style)
	}
	if muted {
		end = writeRight(screen, mutedIcon, end, y+1, dim)
	}
	if !selected && drafts.has(room.RoomID) {
		end = writeRight(screen, draftIcon, end, y+1, dim)
	}
	if prefs.MessagePreviews && end > x {
		text := runewidth.Truncate(list.chatPreview(room), end-x, "…")
		widget.WriteLine(screen, mauview.AlignLeft, text, x, y+1, end-x, preview)
	}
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
		cmd("Sidebar style: "+names[compact]+" → "+names[!compact], "", set("sidebar_style", func() {
			prefs.SidebarStyle = map[bool]string{true: "compact"}[!compact]
		})).with("chat list density rows"),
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
		cmd("Message previews in the sidebar: "+onOff(prefs.MessagePreviews)+" → "+onOff(!prefs.MessagePreviews), "", set("message_previews", func() {
			prefs.MessagePreviews = !prefs.MessagePreviews
		})).with("last message privacy hide"))
}
