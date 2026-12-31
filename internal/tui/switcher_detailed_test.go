package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
)

func drawSwitcherAt(fs *FuzzySearchModal, w, h int) (tcell.SimulationScreen, []string) {
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(w, h)
	fs.Draw(sim)
	return sim, screenText(sim, w, h)
}

// Ctrl+k shows chats like the sidebar, the best match right above the prompt; typing starts under the names.
func TestDetailedSwitcher(t *testing.T) {
	main := sidebarMain(t,
		sidebarRoom(1, "Maya", oneOther, oneOther[0], 4*time.Minute, `{"msgtype":"m.text","body":"dinner at 8?"}`, 2),
		sidebarRoom(2, "Design team", twoOthers, twoOthers[0], time.Hour, `{"msgtype":"m.image","body":"logo.png"}`, 0),
	)
	main.config.LoadKeybindings()
	main.openSwitcher()
	fs := main.modal.(*FuzzySearchModal)
	fs.search.SetText("m") // both have an m
	const w, h = 80, 30
	sim, rows := drawSwitcherAt(fs, w, h)
	find := func(text string) (x, y int) {
		t.Helper()
		for y, row := range rows {
			if i := strings.Index(row, text); i >= 0 {
				return len([]rune(row[:i])), y
			}
		}
		t.Fatalf("no %q in:\n%s", text, strings.Join(rows, "\n"))
		return 0, 0
	}
	nameX, nameY := find("Maya")
	previewX, previewY := find("dinner at 8?")
	_, otherY := find("Arjun: Photo")
	promptX, promptY := find("\U000f0349")
	if previewX != nameX+2 || previewY != nameY+1 {
		t.Errorf("the message is right under the name: %d,%d and %d,%d", nameX, nameY, previewX, previewY)
	}
	if promptY != previewY+2 || otherY != nameY-2 {
		t.Errorf("the list grows up from the prompt: rows %d, %d, prompt %d", otherY, nameY, promptY)
	}
	if typedX := promptX + strings.Index(string([]rune(rows[promptY])[promptX:]), "m") - len("\U000f0349") + 1; typedX != nameX {
		t.Errorf("typing starts at %d, the names at %d", typedX, nameX)
	}
	for _, y := range []int{nameY, previewY} {
		if r, _, style, _ := sim.GetContent(nameX-8, y); r != '▐' {
			t.Errorf("row %d of the selected chat has the marker, got %q", y, r)
		} else if fg, _, _ := style.Decompose(); fg != ColorTitlePill {
			t.Error("the marker has the title's colour")
		}
	}

	main.config.Preferences.SidebarStyle = "compact"
	main.openSwitcher()
	if _, rows = drawSwitcherAt(main.modal.(*FuzzySearchModal), w, h); strings.Contains(strings.Join(rows, "\n"), "dinner") {
		t.Error("compact keeps one row per chat")
	}
}

// Moving past the top scrolls by whole chats, and a small window still shows the selected one.
func TestDetailedSwitcherScrolls(t *testing.T) {
	var rooms []*jsoncmd.SyncRoom
	for i := range 20 {
		rooms = append(rooms, sidebarRoom(i+1, fmt.Sprintf("chat-%02d", i), oneOther, oneOther[0], time.Duration(i+1)*time.Hour, `{"msgtype":"m.text","body":"x"}`, 0))
	}
	main := sidebarMain(t, rooms...)
	main.config.LoadKeybindings()
	main.openSwitcher()
	fs := main.modal.(*FuzzySearchModal)
	for _, height := range []int{35, 11} {
		fs.selected, fs.scrollOffset = 0, 0
		for i := range 20 {
			_, rows := drawSwitcherAt(fs, 80, height)
			if text := strings.Join(rows, "\n"); !strings.Contains(text, fmt.Sprintf("chat-%02d", i)) {
				t.Fatalf("height %d: chat %d is selected but not shown:\n%s", height, i, text)
			}
			fs.OnKeyEvent(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
		}
		if fs.selected != 0 {
			t.Errorf("past the last comes the first, got %d", fs.selected)
		}
	}
	_, rows := drawSwitcherAt(fs, 80, 35)
	if n := strings.Count(strings.Join(rows, "\n"), "chat-"); n != 5 {
		t.Errorf("%d chats fit, want 5", n)
	}
}
