// gomuks - A terminal Matrix client written in Go.
// Copyright (C) 2020 Tulir Asokan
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

package tui

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/lithammer/fuzzysearch/fuzzy"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

type FuzzySearchModal struct {
	mauview.Component

	container *mauview.Box

	search  *mauview.InputArea
	results *fuzzyResultsView

	matches      fuzzy.Ranks
	selected     int
	scrollOffset int

	roomList    []*store.RoomListEntry
	roomTitles  []string
	roomLower   []string
	roomAliases []string
	roomRecency []time.Time

	parent *MainView

	// everything lists every chat for this search, not only the active profile's (Ctrl+o in Ctrl+k).
	everything bool
	frame      *panelFrame

	// detailed draws chats with initials, count and time; muted is for those rows. Both are as when this opened.
	detailed bool
	muted    map[id.RoomID]bool

	// The centred box and the size it wants; Draw fits it to the screen.
	center       *mauview.Centerer
	wantW, wantH int
}

// openSwitcher shows Ctrl+k.
func (view *MainView) openSwitcher() {
	width, height := 60, 18
	if view.roomList.detailed() {
		width, height = 44, 14 // nine chats
	}
	view.ShowModal(NewFuzzySearchModal(view, width, height))
}

func NewFuzzySearchModal(mainView *MainView, width int, height int) *FuzzySearchModal {
	fs := &FuzzySearchModal{parent: mainView, detailed: mainView.roomList.detailed(), muted: mainView.roomList.mutedSet()}
	promptText, promptWidth := searchPrompt, runewidth.StringWidth(searchPrompt)
	if fs.detailed {
		promptText = " " + searchPrompt // under the initials, and typing under the names
		promptWidth = fs.iconColumn() + 2
	}
	fs.loadRooms()

	fs.results = &fuzzyResultsView{parent: fs}
	fs.search = mauview.NewInputArea().
		SetChangedFunc(fs.changeHandler).
		SetTextColor(tcell.ColorDefault).
		SetBackgroundColor(tcell.ColorDefault)
	fs.search.Focus()

	// One row of space everywhere: under the pill, the list growing up to a
	// blank row, the prompt (a search icon just left of the chat icons, typing
	// under the names), then a padding row. The best match sits nearest it.
	prompt := mauview.NewTextView().
		// nf-md-magnify: a larger, bolder glyph than Font Awesome's search.
		SetText(promptText).
		SetTextColor(ColorComposerBar)
	inputRow := mauview.NewFlex().
		SetDirection(mauview.FlexColumn).
		AddFixedComponent(prompt, promptWidth).
		AddProportionalComponent(fs.search, 1)
	flex := mauview.NewFlex().
		SetDirection(mauview.FlexRow).
		AddFixedComponent(spacer{}, 1).
		AddProportionalComponent(fs.results, 1).
		AddFixedComponent(spacer{}, 1).
		AddFixedComponent(inputRow, 1)

	// A solid borderless panel with a centred pill title; the borderless box
	// only keeps "click outside closes".
	fs.frame = &panelFrame{inner: flex, title: fs.title()}
	fs.container = mauview.NewBox(fs.frame).
		SetBorder(false).
		SetBlurCaptureFunc(func() bool {
			fs.parent.HideModal()
			return true
		})

	fs.center = mauview.Center(fs.container, width, height).SetAlwaysFocusChild(true)
	fs.Component = fs.center
	fs.wantW, fs.wantH = width, height

	// SetChangedFunc only fires on edits, so seed the initial full list.
	fs.changeHandler("")

	return fs
}

// loadRooms lists the chats to search: not the open one, not logged-out networks', and only the active profile's
// unless everything is on. A new slice, as the store owns the old one.
func (fs *FuzzySearchModal) loadRooms() {
	mainView := fs.parent
	hidden := mainView.roomList.hiddenNetworksFor(!fs.everything)
	fs.roomList = nil
	for _, room := range applyLocalSeen(mainView.matrix, mainView.matrix.ReversedRoomList.Current()) {
		if (mainView.currentRoom == nil || room.RoomID != mainView.currentRoom.Room.ID) && !hidden(room.Bridge) {
			fs.roomList = append(fs.roomList, room)
		}
	}
	fs.roomTitles = make([]string, len(fs.roomList))
	fs.roomLower = make([]string, len(fs.roomList))
	fs.roomRecency = make([]time.Time, len(fs.roomList))
	fs.roomAliases = make([]string, len(fs.roomList))
	for i, room := range fs.roomList {
		fs.roomTitles[i] = room.Name
		fs.roomLower[i] = strings.ToLower(room.Name)
		fs.roomAliases[i] = strings.ToLower(aliasOf(mainView.matrix, room.RoomID))
		fs.roomRecency[i] = room.SortingTimestamp
	}
}

// title is the pill on top: the active profile, and the key that searches every chat instead (or back).
func (fs *FuzzySearchModal) title() string {
	if !fs.parent.roomList.profileShown() {
		return " \uf086 Chats "
	}
	key := keyHint(fs.parent.config.Keybindings.Main, "switch_profile")
	if fs.everything {
		return " \uf086 All chats · " + key + " " + activeProfileTitle(fs.parent) + " "
	}
	return " \uf086 Chats · " + activeProfileTitle(fs.parent) + " · " + key + " all "
}

// toggleEverything switches this search between the active profile's chats and every chat; typing is kept.
func (fs *FuzzySearchModal) toggleEverything() {
	fs.everything = !fs.everything
	fs.loadRooms()
	fs.frame.title = fs.title()
	fs.changeHandler(fs.search.GetText())
}

// Draw centres the box at its wanted size, shrunk to fit small screens.
func (fs *FuzzySearchModal) Draw(screen mauview.Screen) {
	sw, sh := screen.Size()
	fs.center.SetWidth(max(min(fs.wantW, sw-4), 1))
	fs.center.SetHeight(max(min(fs.wantH, sh-2), 1))
	fs.center.Draw(screen)
}

func (fs *FuzzySearchModal) Focus() {
	fs.container.Focus()
}

func (fs *FuzzySearchModal) Blur() {
	fs.container.Blur()
}

func (fs *FuzzySearchModal) changeHandler(str string) {
	// An empty query lists every room in room-list (recency) order. Ranking would
	// destroy that ordering, so only sort when there is an actual query.
	if str == "" {
		fs.matches = make(fuzzy.Ranks, len(fs.roomTitles))
		for i, title := range fs.roomTitles {
			fs.matches[i] = fuzzy.Rank{Source: str, Target: title, OriginalIndex: i}
		}
	} else {
		// A chat matches on its name or its alias.
		fs.matches = fs.matches[:0]
		for i, title := range fs.roomTitles {
			if fuzzy.MatchFold(str, title) || (fs.roomAliases[i] != "" && fuzzy.MatchFold(str, fs.roomAliases[i])) {
				fs.matches = append(fs.matches, fuzzy.Rank{Source: str, Target: title, OriginalIndex: i})
			}
		}
		sortRoomMatches(fs.matches, str, fs.roomLower, fs.roomAliases, fs.roomRecency)
	}
	fs.selected = 0
	fs.scrollOffset = 0
}

func (fs *FuzzySearchModal) OnKeyEvent(event mauview.KeyEvent) bool {
	// The list grows up from the prompt, so the arrows follow the screen:
	// ↑ moves away from the prompt (worse matches), ↓ back toward it.
	if len(fs.matches) > 0 && event.Modifiers() == 0 {
		switch event.Key() {
		case tcell.KeyUp:
			fs.selected = (fs.selected + 1) % len(fs.matches)
			return true
		case tcell.KeyDown:
			fs.selected = (fs.selected - 1 + len(fs.matches)) % len(fs.matches)
			return true
		}
	}
	// Ctrl+p peeks: opens the chat without sending seen this visit.
	if event.Key() == tcell.KeyCtrlP {
		if fs.selected < len(fs.matches) {
			fs.parent.PeekRoom(fs.roomList[fs.matches[fs.selected].OriginalIndex].RoomID)
		}
		fs.parent.HideModal()
		return true
	}
	kb := config.Keybind{
		Key: event.Key(),
		Ch:  event.Rune(),
		Mod: event.Modifiers(),
	}
	// The profile key searches every chat this time (and back); with no profile active there's nothing to widen.
	if fs.parent.config.Keybindings.Main[keyOf(event)] == "switch_profile" { // keyOf: control keys as the tables store them
		if fs.parent.roomList.profileShown() {
			fs.toggleEverything()
		}
		return true
	}
	switch fs.parent.config.Keybindings.Modal[kb] {
	case "cancel":
		fs.parent.HideModal()
		return true
	case "select_next":
		if len(fs.matches) > 0 {
			fs.selected = (fs.selected + 1) % len(fs.matches)
		}
		return true
	case "select_prev":
		if len(fs.matches) > 0 {
			fs.selected = (fs.selected - 1 + len(fs.matches)) % len(fs.matches)
		}
		return true
	case "confirm":
		if fs.selected < len(fs.matches) {
			room := fs.roomList[fs.matches[fs.selected].OriginalIndex]
			debug.Print("Fuzzy Selected Room:", room.Name)
			fs.parent.SwitchRoom(room.RoomID)
		}
		fs.parent.HideModal()
		return true
	}
	return fs.search.OnKeyEvent(event)
}

// fuzzyResultsView renders the match list. mauview's TextView highlight is
// hardcoded to reverse video, so drawing directly is the only way to give the
// selection the same treatment as the room list, and it allows per-network
// icon colors without pushing tag-like room names through a region parser.
type fuzzyResultsView struct {
	parent *FuzzySearchModal
}

func (fr *fuzzyResultsView) Draw(screen mauview.Screen) {
	fs := fr.parent
	width, height := screen.Size()
	// Keep the selection in view.
	if fs.selected < fs.scrollOffset {
		fs.scrollOffset = fs.selected
	} else if fs.selected >= fs.scrollOffset+height {
		fs.scrollOffset = fs.selected - height + 1
	}
	accentStyle := tcell.StyleDefault.Foreground(ColorTitlePill)
	now, timeWidth := time.Now(), 0
	if fs.detailed {
		for _, match := range fs.matches[min(fs.scrollOffset, len(fs.matches)):min(fs.scrollOffset+height, len(fs.matches))] {
			when := listTime(fs.roomList[match.OriginalIndex].SortingTimestamp, fs.parent.config.Preferences.TimestampStyle, now)
			timeWidth = max(timeWidth, runewidth.StringWidth(when)) // one column for all of them keeps the counts in line
		}
	}
	for visRow := 0; visRow < height; visRow++ {
		i := fs.scrollOffset + visRow
		// Best match at the bottom, right above the prompt.
		y := height - 1 - visRow
		if i >= len(fs.matches) {
			break
		}
		entry := fs.roomList[fs.matches[i].OriginalIndex]
		if fs.detailed {
			fr.drawDetailed(screen, y, width, entry, i == fs.selected, now, timeWidth)
			continue
		}
		// One grid for the whole switcher: ▌ and › in column 0, icons, the
		// count and typed text in 2, names in 4. The panel pads the edges.
		rowStyle := tcell.StyleDefault
		loggedOut := networkLoggedOut(entry.Bridge) // listed only when show_logged_out is on
		if loggedOut {
			rowStyle = rowStyle.Foreground(ColorStatusText)
		}
		if i == fs.selected {
			rowStyle = rowStyle.Background(ColorBarBackground).Bold(true)
			widget.WriteLinePadded(screen, mauview.AlignLeft, "", 0, y, width, rowStyle)
			screen.SetContent(0, y, '▌', nil, accentStyle.Background(ColorBarBackground))
		}
		icon, iconColor := BridgeIconColor(entry.Bridge)
		// Icons never bold: Nerd Font glyphs have no bold face and render oddly.
		iconStyle := rowStyle.Foreground(iconColor).Bold(false)
		if loggedOut {
			iconStyle = rowStyle.Bold(false)
		} else if i == fs.selected {
			iconStyle = iconStyle.Foreground(vivid(iconColor))
		}
		widget.WriteLine(screen, mauview.AlignLeft, icon, 2, y, 2, iconStyle)
		nameMax := width - 5
		marker := width - 2
		if entry.UnreadMessages > 0 || entry.UnreadNotifications > 0 || entry.UnreadHighlights > 0 || entry.MarkedUnread {
			nameMax -= 2
			widget.WriteLine(screen, mauview.AlignLeft, "●", marker, y, 1, rowStyle.Foreground(tcell.ColorWhite))
			marker -= 2
		}
		if drafts.has(entry.RoomID) {
			nameMax -= 2
			widget.WriteLine(screen, mauview.AlignLeft, draftIcon, marker, y, 1, rowStyle.Foreground(ColorStatusText).Bold(false))
		}
		writeNameAlias(screen, 4, y, nameMax, entry.Name, fs.parent.showAlias(entry.RoomID), rowStyle, aliasDim(rowStyle))
	}
}

// iconColumn is where the network icons start in the detailed look: after the initials, unless avatars are off.
func (fs *FuzzySearchModal) iconColumn() int {
	if fs.parent.config.Preferences.Avatars == "off" {
		return 2
	}
	return 5
}

// drawDetailed draws one chat on row y: photo, or initials in the colour of its avatar in the sidebar, network, name, unread
// count and time.
func (fr *fuzzyResultsView) drawDetailed(screen mauview.Screen, y, width int, entry *store.RoomListEntry, selected bool, now time.Time, timeWidth int) {
	fs := fr.parent
	prefs := &fs.parent.config.Preferences
	loggedOut, muted := networkLoggedOut(entry.Bridge), fs.muted[entry.RoomID]
	row := tcell.StyleDefault
	if selected {
		row = row.Background(ColorBarBackground)
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", 0, y, width, row)
		screen.SetContent(0, y, '▌', nil, row.Foreground(ColorTitlePill))
	}
	dim := row.Foreground(ColorStatusText)
	unread := (entry.MarkedUnread || !entry.UnreadCounts.IsZero()) && !muted
	name := row.Bold(unread || selected)
	icon, iconColor := BridgeIconColor(entry.Bridge)
	if loggedOut {
		name, iconColor = dim, ColorStatusText
	}
	x := fs.iconColumn()
	behind := tcell.ColorDefault
	if selected {
		behind = ColorBarBackground
	}
	if prefs.Avatars != "off" && !drawAvatarPhoto(screen, fs.parent.matrix, prefs, 2, y, 2, 1, entry.Avatar, behind, loggedOut) {
		color, _ := avatarColors(entry.RoomID, loggedOut)
		widget.WriteLine(screen, mauview.AlignLeft, initials(entry.Name), 2, y, 2, row.Foreground(color).Bold(true))
	}
	widget.WriteLine(screen, mauview.AlignLeft, icon, x, y, 2, row.Foreground(iconColor))
	x += 2

	end := width - 2 // as much space as before the initials
	if when := listTime(entry.SortingTimestamp, prefs.TimestampStyle, now); when != "" {
		writeRight(screen, when, end, y, dim)
	}
	if timeWidth > 0 {
		end -= timeWidth + 1
	}
	end = drawCounts(screen, entry, end, y, row, false, muted, drafts.has(entry.RoomID))
	writeNameAlias(screen, x, y, max(end-x, 0), entry.Name, fs.parent.showAlias(entry.RoomID), name, aliasDim(row))
}

// searchPrompt puts the magnifier in column 1 and typing in column 4,
// under the chat names.
const searchPrompt = " \U000f0349  "

func (fr *fuzzyResultsView) OnKeyEvent(_ mauview.KeyEvent) bool     { return false }
func (fr *fuzzyResultsView) OnPasteEvent(_ mauview.PasteEvent) bool { return false }
func (fr *fuzzyResultsView) OnMouseEvent(_ mauview.MouseEvent) bool { return false }

// Switcher panel colours: a solid dark panel, a filled pink title pill.
var (
	// Just above Ghostty's own background (#0b0e13): a deep, dark pane.
	ColorPanel = tcell.NewHexColor(0x0e0e13)
	// The pill is the selection's ▌ red, with the sidebar's off-white text.
	ColorTitlePill   = ColorSelectionBackground
	ColorOnTitlePill = ColorSelectionText
)

// panelFrame draws a component on a solid panel with no border: the title
// as a centred pill in the panel's top row, then the component with one
// cell of padding at the sides and one row at the bottom.
type panelFrame struct {
	inner mauview.Component
	title string
}

func (f *panelFrame) Draw(screen mauview.Screen) {
	w, h := screen.Size()
	panel := &panelScreen{Screen: screen, bg: ColorPanel}
	panel.Fill(' ', tcell.StyleDefault)
	if tw := runewidth.StringWidth(f.title); tw <= w {
		widget.WriteLine(screen, mauview.AlignLeft, f.title, (w-tw)/2, 0, tw,
			tcell.StyleDefault.Background(ColorTitlePill).Foreground(ColorOnTitlePill))
	}
	f.inner.Draw(&mauview.ProxyScreen{Parent: panel, OffsetX: 1, OffsetY: 1, Width: max(w-2, 0), Height: max(h-2, 0)})
}

func (f *panelFrame) OnKeyEvent(event mauview.KeyEvent) bool     { return f.inner.OnKeyEvent(event) }
func (f *panelFrame) OnPasteEvent(event mauview.PasteEvent) bool { return f.inner.OnPasteEvent(event) }
func (f *panelFrame) OnMouseEvent(event mauview.MouseEvent) bool { return f.inner.OnMouseEvent(event) }

func (f *panelFrame) Focus() {
	if fc, ok := f.inner.(mauview.Focusable); ok {
		fc.Focus()
	}
}

func (f *panelFrame) Blur() {
	if fc, ok := f.inner.(mauview.Focusable); ok {
		fc.Blur()
	}
}

// panelScreen paints the panel colour wherever a cell would otherwise show
// the (transparent) terminal background.
type panelScreen struct {
	mauview.Screen
	bg tcell.Color
}

func (p *panelScreen) style(st tcell.Style) tcell.Style {
	if _, bg, _ := st.Decompose(); bg == tcell.ColorDefault {
		return st.Background(p.bg)
	}
	return st
}

func (p *panelScreen) SetContent(x, y int, mainc rune, combc []rune, st tcell.Style) {
	p.Screen.SetContent(x, y, mainc, combc, p.style(st))
}

func (p *panelScreen) SetCell(x, y int, st tcell.Style, ch ...rune) {
	p.Screen.SetCell(x, y, p.style(st), ch...)
}

func (p *panelScreen) Fill(r rune, st tcell.Style) {
	w, h := p.Size()
	st = p.style(st)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p.Screen.SetContent(x, y, r, nil, st)
		}
	}
}

func (p *panelScreen) Clear() { p.Fill(' ', tcell.StyleDefault) }

// spacer is an empty row in a flex layout.
type spacer struct{}

func (spacer) Draw(mauview.Screen)                  {}
func (spacer) OnKeyEvent(mauview.KeyEvent) bool     { return false }
func (spacer) OnPasteEvent(mauview.PasteEvent) bool { return false }
func (spacer) OnMouseEvent(mauview.MouseEvent) bool { return false }
