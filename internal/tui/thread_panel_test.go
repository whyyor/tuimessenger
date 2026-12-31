package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
)

// panelChat is a drawn Slack channel: click finds text on screen (the last match right of column from) and clicks it.
func panelChat(t *testing.T, w, h int) (view *RoomView, draw func() []string, clickOn func(text string, from int)) {
	view, _ = groupRoom(t,
		chatEvt{n: 1, from: priya, text: "deploy failed"},
		chatEvt{n: 2, from: sam, text: "standup at eleven"},
		chatEvt{n: 3, from: sam, text: "in the big room"},
		chatEvt{n: 4, from: sam, text: "looking now", thread: 1})
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	t.Cleanup(sim.Fini)
	sim.SetSize(w, h)
	draw = func() []string {
		sim.Clear()
		view.content.autoLoads = maxAutoLoads
		view.Draw(sim)
		return screenText(sim, w, h)
	}
	clickOn = func(text string, from int) {
		t.Helper()
		lines := draw()
		for y := h - 1; y >= 0; y-- {
			row := []rune(lines[y])
			if from >= len(row) {
				continue
			}
			if i := strings.Index(string(row[from:]), text); i != -1 {
				view.OnMouseEvent(click{tcell.NewEventMouse(from+len([]rune(string(row[from:])[:i])), y, tcell.Button1, 0)})
				return
			}
		}
		t.Fatalf("%q isn't on screen:\n%s", text, strings.Join(lines, "\n"))
	}
	return
}

func TestThreadPanel(t *testing.T) {
	const w, h = 120, 20
	view, draw, clickOn := panelChat(t, w, h)
	panelX := w - panelWidth(w)
	view.input.SetText("half a thought")
	clickOn("1 reply", 0)
	lines := draw()
	left, right := "", ""
	for _, line := range lines {
		row := []rune(line + strings.Repeat(" ", w))
		left += string(row[:panelX-1]) + "\n"
		right += string(row[panelX:w]) + "\n"
	}
	for _, want := range []string{"deploy failed", "standup at eleven", "half a thought"} {
		if !strings.Contains(left, want) {
			t.Errorf("%q isn't in the chat beside the thread:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	for _, want := range []string{"Thread #engineering", "deploy failed", "looking now", "Reply in thread…", "also send to"} {
		if !strings.Contains(right, want) {
			t.Errorf("%q isn't in the panel:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	if strings.Contains(right, "standup") || strings.Contains(left, "looking now") {
		t.Errorf("messages on the wrong side:\n%s", strings.Join(lines, "\n"))
	}
	if view.thread == nil || view.input.GetText() != "" {
		t.Fatal("not typing in the thread")
	}

	// A click on a chat message moves there without selecting it; the thread stays, and keeps its draft.
	view.input.SetText("on my way")
	clickOn("standup", 0)
	if view.thread != nil || view.side == nil || view.selecting || view.input.GetText() != "half a thought" {
		t.Errorf("after a click on the chat: thread %v, side %v, selecting %v, box %q", view.thread, view.side, view.selecting, view.input.GetText())
	}
	if lines = draw(); !strings.Contains(strings.Join(lines, "\n"), "on my way") {
		t.Errorf("the thread's draft isn't shown:\n%s", strings.Join(lines, "\n"))
	}
	clickOn("on my way", panelX)
	if view.thread == nil || view.input.GetText() != "on my way" {
		t.Error("a click on the thread's message box didn't go there")
	}
	view.switchPane()
	if view.thread != nil {
		t.Error("Alt+t didn't go to the chat")
	}
	draw()
	view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if view.side != nil {
		t.Error("Escape in the chat didn't close the panel")
	}
	clickOn("1 reply", 0)
	clickOn("esc", panelX)
	if view.side != nil || view.thread != nil {
		t.Error("a click on esc ✕ didn't close the panel")
	}
	clickOn("1 reply", 0)
	draw()
	view.focusChat()
	clickOn("esc", panelX)
	if view.side != nil {
		t.Error("nor from the chat")
	}
}

// Each side is read when its own newest messages are on screen.
func TestReadBesideThread(t *testing.T) {
	for _, c := range []struct {
		name         string
		chat, thread int32
	}{{"both at the bottom", 0, 0}, {"scrolled up in the chat", 3, 0}, {"scrolled up in the thread", 0, 3}} {
		view, draw, clickOn := panelChat(t, 120, 20)
		clickOn("1 reply", 0)
		draw()
		view.focusChat()
		before := threadSeen.at(evtID(1))
		view.content.ScrollOffset.Store(c.chat)
		view.side.content.ScrollOffset.Store(c.thread)
		chatRead := false
		orig := markLocally
		markLocally = func(*MainView, *store.RoomStore, *jsoncmd.MarkReadParams) { chatRead = true }
		view.parent.currentRoom = view
		view.parent.MarkRead(view)
		markLocally = orig
		if got := threadSeen.at(evtID(1)).After(before); got != (c.thread == 0) {
			t.Errorf("%s: thread read = %v", c.name, got)
		}
		if chatRead != (c.chat == 0) {
			t.Errorf("%s: chat read = %v", c.name, chatRead)
		}
	}
}

func TestThreadPanelNarrow(t *testing.T) {
	for w, want := range map[int]int{80: 0, 94: 0, 95: 44, 120: 48, 300: 80} {
		if got := panelWidth(w); got != want {
			t.Errorf("panel in %d columns = %d, want %d", w, got, want)
		}
	}
	view, draw, clickOn := panelChat(t, 80, 20)
	clickOn("1 reply", 0)
	if text := strings.Join(draw(), "\n"); strings.Contains(text, "standup") || !strings.Contains(text, "looking now") {
		t.Errorf("the thread should take the chat's place:\n%s", text)
	}
	view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if text := strings.Join(draw(), "\n"); view.side != nil || !strings.Contains(text, "standup") {
		t.Errorf("Escape should go back to the chat:\n%s", text)
	}
}

func TestReplyButton(t *testing.T) {
	const w = 120
	for _, text := range []string{"standup at eleven", "in the big room"} { // first of a run, and below it
		view, draw, clickOn := panelChat(t, w, 20)
		if strings.Contains(strings.Join(draw(), "\n"), replyButton) {
			t.Fatal("shown with nothing selected")
		}
		clickOn(text, 0)
		clickOn(replyButton, 0)
		if view.thread == nil || view.selecting {
			t.Fatalf("%q: the button didn't open its thread", text)
		}
		if evt := view.Room.GetEventByID(view.thread.root); !strings.Contains(string(evt.Content), text) {
			t.Errorf("%q: opened the thread of %s", text, evt.Content)
		}
		if strings.Contains(strings.Join(draw(), "\n"), replyButton) {
			t.Error("still there after opening")
		}
	}
	// Where there are no threads, it quotes.
	view, _ := threadRoom(t, "whatsapp", chatEvt{n: 1, from: "@whatsapp_a:x", text: "lunch?"})
	view.config.Preferences.ImageProtocol = "ansi"
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	defer sim.Fini()
	sim.SetSize(60, 12)
	for _, target := range []string{"lunch?", replyButton} {
		view.content.autoLoads = maxAutoLoads
		sim.Clear()
		view.Draw(sim)
		for y, line := range screenText(sim, 60, 12) {
			if i := strings.Index(line, target); i != -1 {
				view.OnMouseEvent(click{tcell.NewEventMouse(len([]rune(line[:i])), y, tcell.Button1, 0)})
				break
			}
		}
	}
	if view.replying == nil || view.replying.ID != evtID(1) || view.thread != nil || view.selecting {
		t.Errorf("replying to %v, thread %v, selecting %v", view.replying, view.thread, view.selecting)
	}
}

func TestReplyButtonHides(t *testing.T) {
	view, draw, clickOn := panelChat(t, 120, 20)
	shown := func() bool { return strings.Contains(strings.Join(draw(), "\n"), replyButton) }
	clickOn("in the big room", 0)
	if !shown() {
		t.Fatal("not shown on the selected message")
	}
	if view.content.ToggleAnchor(); shown() {
		t.Error("shown while selecting a range")
	}
	view.StopSelecting()
	clickOn("1 reply", 0)
	draw()
	side := view.side
	clickOn("looking now", 120-panelWidth(120))
	if !view.selecting || shown() {
		t.Error("shown inside a thread, where typing is replying")
	}
	// The line of the thread that's already open goes to it, without loading it again.
	view.focusChat()
	view.OpenThread(evtID(1))
	if view.thread == nil || view.side != side {
		t.Error("the open thread's line didn't go to it")
	}
}

// Closing the panel marks the chat read before the next redraw: that used the thread that was just closed, and crashed.
func TestClosePanelInOpenChat(t *testing.T) {
	orig := markLocally
	markLocally = func(*MainView, *store.RoomStore, *jsoncmd.MarkReadParams) {}
	defer func() { markLocally = orig }()
	esc := func(view *RoomView) { view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)) }
	for name, leave := range map[string]func(view *RoomView, clickOn func(string, int)){
		"Escape in the thread": func(view *RoomView, _ func(string, int)) { esc(view) },
		"Escape in the chat":   func(view *RoomView, _ func(string, int)) { view.switchPane(); esc(view) },
		"click in the thread":  func(_ *RoomView, clickOn func(string, int)) { clickOn("esc", 72) },
		"click from the chat":  func(view *RoomView, clickOn func(string, int)) { view.switchPane(); clickOn("esc", 72) },
	} {
		view, draw, clickOn := panelChat(t, 120, 20)
		view.parent.currentRoom = view
		clickOn("1 reply", 0)
		draw()
		if !view.split {
			t.Fatal("no panel")
		}
		leave(view, clickOn)
		if view.side != nil || view.thread != nil || view.split {
			t.Errorf("%s: still open", name)
		}
		// More input before the redraw.
		view.parent.MarkRead(view)
		view.OnMouseEvent(click{tcell.NewEventMouse(100, 5, tcell.Button1, 0)})
		draw()
	}
}

// The sidebar (Ctrl+s) changes the width and the members list (Ctrl+b) wants room, with keys and clicks in between.
func TestPanelSurvivesLayoutChanges(t *testing.T) {
	orig := markLocally
	markLocally = func(*MainView, *store.RoomStore, *jsoncmd.MarkReadParams) {}
	defer func() { markLocally = orig }()
	view, _, _ := panelChat(t, 120, 20)
	view.parent.currentRoom = view
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	defer sim.Fini()
	draw := func(w int) {
		sim.SetSize(w, 20)
		view.content.autoLoads = maxAutoLoads
		view.Draw(sim)
	}
	steps := []func(){
		func() { view.OpenThread(evtID(1)) },
		func() { view.OpenThread(evtID(2)) },
		func() { view.switchPane() },
		func() { view.CloseThread() },
		func() { view.OnKeyEvent(tcell.NewEventKey(tcell.KeyCtrlU, 0, tcell.ModCtrl)) },
		func() { view.config.Preferences.ShowUserList = !view.config.Preferences.ShowUserList },
		func() { view.OnMouseEvent(click{tcell.NewEventMouse(100, 12, tcell.Button1, 0)}) },
		func() { view.OnMouseEvent(click{tcell.NewEventMouse(10, 12, tcell.Button1, 0)}) },
		func() { view.OnMouseEvent(click{tcell.NewEventMouse(90, 12, tcell.WheelDown, 0)}) },
		func() { view.parent.MarkRead(view) },
		func() { draw(120) },
		func() { draw(80) },
		func() { draw(97) },
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		steps[rnd.IntN(len(steps))]()
	}
}
