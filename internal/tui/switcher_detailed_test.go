package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
)

func drawSwitcherAt(fs *FuzzySearchModal, w, h int) (tcell.SimulationScreen, []string) {
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(w, h)
	fs.Draw(sim)
	return sim, screenText(sim, w, h)
}

// One row per chat: initials in the avatar's colour, network, name, unread count and time; no messages.
func TestDetailedSwitcher(t *testing.T) {
	main := sidebarMain(t,
		sidebarRoom(1, "Maya", oneOther, oneOther[0], 4*time.Minute, `{"msgtype":"m.text","body":"dinner"}`, 2),
		sidebarRoom(2, "Mom", oneOther, oneOther[0], 5*time.Minute, `{"msgtype":"m.text","body":"dinner"}`, 7),
		sidebarRoom(3, "Design team", twoOthers, twoOthers[0], 120*24*time.Hour, `{"msgtype":"m.text","body":"dinner"}`, 1),
	)
	main.config.LoadKeybindings()
	main.openSwitcher()
	fs := main.modal.(*FuzzySearchModal)
	fs.muted = map[id.RoomID]bool{"!Mom:x": true}
	fs.search.SetText("m") // all have an m
	sim, rows := drawSwitcherAt(fs, 60, 20)
	const left, bottom = 9, 13 // the panel's first inner column, and the best match's row
	whatsapp, _ := BridgeIconColor("whatsapp")
	slack, _ := BridgeIconColor("slack")
	for y, want := range map[int]string{
		bottom - 2: "  DT " + slack + " Design team                1 120d",
		bottom - 1: "  MO " + whatsapp + " Mom                      " + mutedIcon + " 7   5m",
		bottom:     "▌ MA " + whatsapp + " Maya                       2   4m",
		bottom + 1: "",
		bottom + 2: "  \U000f0349    m",
	} {
		if got := strings.TrimRight(string([]rune(rows[y])[min(left, len([]rune(rows[y]))):]), " "); got != want {
			t.Errorf("row %d:\n got %q\nwant %q", y, got, want)
		}
	}
	_, _, style, _ := sim.GetContent(left+2, bottom)
	if fg, _, _ := style.Decompose(); fg != avatarColor("!Maya:x") {
		t.Error("the initials have the colour of the chat's avatar")
	}

	for _, x := range []int{34, 35} { // where the count is, and beside it
		_, _, style, _ = sim.GetContent(left+x, bottom-2)
		if fg, bg, _ := style.Decompose(); fg == ColorUnreadBadge || bg == ColorUnreadBadge {
			t.Error("counts are in the text's colour here")
		}
	}
	if title := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "Chats") }); strings.TrimSpace(rows[title+1]) != "" {
		t.Error("an empty row under the title")
	}

	main.config.Preferences.Avatars, main.config.Preferences.TimestampStyle = "off", "off"
	main.openSwitcher()
	_, rows = drawSwitcherAt(main.modal.(*FuzzySearchModal), 60, 20)
	if want := "▌ " + whatsapp + " Maya" + strings.Repeat(" ", 31) + "2"; !slices.ContainsFunc(rows, func(row string) bool {
		return strings.TrimSpace(row) == want
	}) {
		t.Errorf("without avatars and times:\n%s", strings.Join(rows, "\n"))
	}

	main.config.Preferences.SidebarStyle = "compact"
	main.openSwitcher()
	if fs = main.modal.(*FuzzySearchModal); fs.detailed || fs.wantW != 60 || fs.wantH != 18 {
		t.Error("compact keeps the old box")
	}
}

// Moving past the top scrolls, and a small window still shows the selected chat.
func TestDetailedSwitcherScrolls(t *testing.T) {
	var rooms []*jsoncmd.SyncRoom
	for i := range 20 {
		rooms = append(rooms, sidebarRoom(i+1, fmt.Sprintf("chat-%02d", i), oneOther, oneOther[0], time.Duration(i+1)*time.Hour, `{"msgtype":"m.text","body":"x"}`, 0))
	}
	main := sidebarMain(t, rooms...)
	main.config.LoadKeybindings()
	main.openSwitcher()
	fs := main.modal.(*FuzzySearchModal)
	for _, height := range []int{30, 9} {
		fs.selected, fs.scrollOffset = 0, 0
		for i := range 20 {
			_, rows := drawSwitcherAt(fs, 80, height)
			if text := strings.Join(rows, "\n"); !strings.Contains(text, fmt.Sprintf("chat-%02d", i)) {
				t.Fatalf("height %d: chat %d is selected but not shown:\n%s", height, i, text)
			}
			fs.OnKeyEvent(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
		}
	}
	_, rows := drawSwitcherAt(fs, 80, 30)
	if n := strings.Count(strings.Join(rows, "\n"), "chat-"); n != 9 {
		t.Errorf("%d chats fit, want 9", n)
	}
}
