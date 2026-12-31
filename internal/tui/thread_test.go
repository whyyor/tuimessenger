package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/util/jsontime"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

const (
	priya = id.UserID("@slack_priya:x")
	sam   = id.UserID("@slack_sam:x")
)

// freshThreadSeen gives the test its own record of read threads: nothing read, saved into dir ("" = memory only).
func freshThreadSeen(t *testing.T, dir string) {
	t.Helper()
	old := threadSeen
	threadSeen = &threadSeenStore{}
	threadSeen.use(dir)
	t.Cleanup(func() { threadSeen = old })
}

type chatEvt struct {
	n      int // row, and minutes after the start
	from   id.UserID
	text   string
	thread int
	also   bool
	quote  int
}

func evtID(n int) id.EventID { return id.EventID(fmt.Sprintf("$%d", n)) }

func makeEvent(start time.Time, e chatEvt) *database.Event {
	content := map[string]any{"msgtype": "m.text", "body": e.text}
	evt := &database.Event{RowID: database.EventRowID(e.n), TimelineRowID: database.TimelineRowID(e.n), ID: evtID(e.n), RoomID: "!c:x",
		Sender: e.from, Type: "m.room.message", Timestamp: jsontime.UM(start.Add(time.Duration(e.n) * time.Minute))}
	if e.thread > 0 {
		evt.RelatesTo, evt.RelationType = evtID(e.thread), event.RelThread
		rel := map[string]any{"rel_type": "m.thread", "event_id": evtID(e.thread), "is_falling_back": e.quote == 0,
			"m.in_reply_to": map[string]any{"event_id": evtID(max(e.quote, e.thread))}}
		content["m.relates_to"] = rel
	}
	if e.also {
		content[broadcastKey] = true
	}
	evt.Content, _ = json.Marshal(content)
	return evt
}

func addEvents(room *store.RoomStore, start time.Time, evts ...chatEvt) {
	sync := &jsoncmd.SyncRoom{}
	for _, e := range evts {
		evt := makeEvent(start, e)
		sync.Events = append(sync.Events, evt)
		sync.Timeline = append(sync.Timeline, database.TimelineRowTuple{Timeline: evt.TimelineRowID, Event: evt.RowID})
	}
	room.ApplySync(sync)
}

func threadRoom(t *testing.T, network string, evts ...chatEvt) (*RoomView, time.Time) {
	t.Helper()
	freshDrafts(t, "")
	freshThreadSeen(t, "")
	gs := &store.Store{}
	gs.UserID = me
	name := "#engineering"
	room := store.NewRoomStore(gs, &database.Room{ID: "!c:x", Name: &name, LazyLoadSummary: &mautrix.LazyLoadSummary{
		Heroes: []id.UserID{id.UserID("@" + network + "_a:x"), id.UserID("@" + network + "_b:x")}}})
	start := time.Now().Add(-2 * time.Hour)
	addEvents(room, start, evts...)
	main := aliasMain(t)
	main.config.LoadKeybindings()
	view := NewRoomView(main, room)
	t.Cleanup(view.Unload)
	return view, start
}

// shownTexts is what's on screen, one entry per message or line across.
func shownTexts(view *RoomView) []string {
	mv := view.MessageView()
	mv.update(80)
	var out []string
	var prev *messages.UIMessage
	for _, m := range mv.msgBuffer {
		if m == prev {
			continue
		}
		prev = m
		if r, ok := mv.rules[m]; ok {
			out = append(out, "-- "+r.label)
		} else if !m.IsDateChange {
			out = append(out, m.PlainText())
		}
	}
	return out
}

func lineText(l *threadLine) string {
	if l == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range l.parts("off", time.Now()) {
		b.WriteString(p.text)
	}
	return b.String()
}

func wantShown(t *testing.T, view *RoomView, want ...string) {
	t.Helper()
	if got := shownTexts(view); !slices.Equal(got, want) {
		t.Errorf("shown:\n got %q\nwant %q", got, want)
	}
}

var deployThread = []chatEvt{
	{n: 1, from: priya, text: "deploy failed"},
	{n: 2, from: sam, text: "timed out", thread: 1},
	{n: 3, from: priya, text: "lunch?"},
	{n: 4, from: priya, text: "rerunning", thread: 1},
}

func TestThreadRepliesLeaveTheChat(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	wantShown(t, view, "deploy failed", "lunch?")
	line := view.content.threads[evtID(1)]
	if got := lineText(line); !strings.HasSuffix(got, " 2 replies 2 new") {
		t.Errorf("line: %q", got)
	}
	if len(line.faces) != 2 || line.faces[0].sender != sam {
		t.Errorf("faces: %+v", line.faces)
	}
	if lay := view.content.layouts[view.content.msgBuffer[1]]; lay.thread != line || lay.rows != 3 {
		t.Errorf("the line takes a row under the message (name, text, line): %+v", lay)
	}
	// Reading it draws the line again without "new".
	threadSeen.mark(evtID(1), time.Now())
	shownTexts(view)
	if got := lineText(view.content.threads[evtID(1)]); strings.Contains(got, "new") {
		t.Errorf("read: %q", got)
	}
}

func TestThreadLineCounts(t *testing.T) {
	view, start := threadRoom(t, "slack", chatEvt{n: 1, from: priya, text: "q"}, chatEvt{n: 2, from: sam, text: "a", thread: 1})
	shownTexts(view)
	if got := lineText(view.content.threads[evtID(1)]); !strings.HasSuffix(got, "1 reply 1 new") {
		t.Errorf("one: %q", got)
	}
	// Your own answer means you've read what was before it.
	addEvents(view.Room, start, chatEvt{n: 3, from: me, text: "ok", thread: 1}, chatEvt{n: 4, from: sam, text: "ty", thread: 1})
	shownTexts(view)
	if got := lineText(view.content.threads[evtID(1)]); !strings.HasSuffix(got, "3 replies 1 new") {
		t.Errorf("after answering: %q", got)
	}
	// A deleted reply isn't counted.
	view.Room.GetEventByID(evtID(2)).RedactedBy = "$r"
	addEvents(view.Room, start, chatEvt{n: 5, from: priya, text: "x"})
	shownTexts(view)
	if got := view.content.threads[evtID(1)].count; got != 2 {
		t.Errorf("deleted counted: %d", got)
	}
}

func TestThreadLineTime(t *testing.T) {
	now := time.Date(2026, 12, 31, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at          time.Time
		style, want string
	}{
		{now.Add(-140 * time.Minute), "absolute", "12:40"},
		{now.AddDate(0, 0, -3), "absolute", "28 Dec"},
		{now.Add(-5 * time.Minute), "", "5m"},
	} {
		if got := threadTime(c.at, c.style, now); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.at, c.style, got, c.want)
		}
	}
}

// The first message is older than what's loaded: the newest reply is shown, so a new reply isn't invisible.
func TestThreadWithoutItsFirstMessage(t *testing.T) {
	view, _ := threadRoom(t, "slack", chatEvt{n: 5, from: sam, text: "old thread", thread: 1},
		chatEvt{n: 6, from: priya, text: "hello"}, chatEvt{n: 7, from: priya, text: "still broken", thread: 1})
	wantShown(t, view, "hello", "still broken")
	line := view.content.threads[evtID(7)]
	if got := lineText(line); !strings.Contains(got, "in a thread 2 new") || line.root != evtID(1) {
		t.Errorf("line: %q", got)
	}
}

func TestReplyAlsoSentToTheChat(t *testing.T) {
	view, _ := threadRoom(t, "slack", chatEvt{n: 1, from: priya, text: "q"}, chatEvt{n: 2, from: sam, text: "fixed", thread: 1, also: true})
	wantShown(t, view, "q", "fixed")
	if got := lineText(view.content.threads[evtID(2)]); got != "in a thread" {
		t.Errorf("under the reply: %q", got)
	}
	if got := view.content.threads[evtID(1)].count; got != 1 {
		t.Errorf("it's still a reply: %d", got)
	}
}

// The other layouts can't draw the line, and a search needs its matches where they are.
func TestThreadsUnfolded(t *testing.T) {
	all := []string{"deploy failed", "timed out", "lunch?", "rerunning"}
	view, _ := threadRoom(t, "slack", deployThread...)
	view.OpenSearch()
	wantShown(t, view, all...)
	view.closeSearch(true)
	wantShown(t, view, "deploy failed", "lunch?")
	view.config.Preferences.ClassicLayout = true
	view.content.prevTimeline = nil
	wantShown(t, view, all...)
}

func TestThreadFallbackIsntAQuote(t *testing.T) {
	start := time.Now()
	if got := makeEvent(start, chatEvt{n: 2, thread: 1}).GetReplyTo(); got != "" {
		t.Errorf("fallback: %q", got)
	}
	if got := makeEvent(start, chatEvt{n: 3, thread: 1, quote: 2}).GetReplyTo(); got != evtID(2) {
		t.Errorf("a real quote in a thread: %q", got)
	}
}

func TestOpenThread(t *testing.T) {
	view, start := threadRoom(t, "slack", deployThread...)
	threadSeen.mark(evtID(1), start.Add(3*time.Minute))
	shownTexts(view)
	view.StartSelecting(SelectReply, "")
	view.content.FocusRow(1)
	view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEnter, 13, tcell.ModNone))
	if view.thread == nil || view.selecting {
		t.Fatal("Enter opens the thread")
	}
	wantShown(t, view, "deploy failed", "-- 2 replies", "timed out", "-- new", "rerunning")
	addEvents(view.Room, start, chatEvt{n: 5, from: priya, text: "elsewhere"}, chatEvt{n: 6, from: me, text: "nice", thread: 1})
	wantShown(t, view, "deploy failed", "-- 3 replies", "timed out", "-- new", "rerunning", "nice")
	view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if view.thread != nil {
		t.Fatal("Escape goes back to the chat")
	}
	wantShown(t, view, "deploy failed", "lunch?", "elsewhere")
}

func TestThreadLineClick(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread[:2]...)
	mv := view.content
	mv.update(80)
	mv.height.Store(uint32(len(mv.msgBuffer)))
	clickRow := func(y int) { mv.OnMouseEvent(click{tcell.NewEventMouse(4, y, tcell.Button1, tcell.ModNone)}) }
	clickRow(len(mv.msgBuffer) - 2)
	if view.thread != nil {
		t.Fatal("a click on the message only selects it")
	}
	clickRow(len(mv.msgBuffer) - 1)
	if view.thread == nil || view.thread.root != evtID(1) {
		t.Error("a click on the line opens the thread")
	}
}

// Slack has no quotes, so replying opens a thread; elsewhere it stays a quote.
func TestReplyStartsAThreadOnlyOnSlack(t *testing.T) {
	for network, opens := range map[string]bool{"slack": true, "whatsapp": false} {
		view, _ := threadRoom(t, network, deployThread...)
		shownTexts(view)
		view.StartSelecting(SelectReply, "")
		view.content.FocusRow(3)
		view.OnKeyEvent(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
		if opened := view.thread != nil; opened != opens || (view.replying != nil) == opens {
			t.Errorf("%s: thread %v, replying %v", network, opened, view.replying != nil)
		}
	}
}

// Enter opens a thread that's there on any network; a message without one is replied to as before.
func TestEnterOpensAThreadAnywhere(t *testing.T) {
	for row, opens := range map[database.EventRowID]bool{1: true, 3: false} {
		view, _ := threadRoom(t, "whatsapp", deployThread...)
		shownTexts(view)
		view.StartSelecting(SelectReply, "")
		view.content.FocusRow(row)
		view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEnter, 13, tcell.ModNone))
		if opened := view.thread != nil; opened != opens || (view.replying != nil) == opens {
			t.Errorf("message %d: thread %v, replying %v", row, opened, view.replying != nil)
		}
	}
}

// Each message box keeps its own text.
func TestThreadDrafts(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	view.SetInputText("for everyone")
	view.attached.items = []pendingFile{{path: "/tmp/photo.jpg"}}
	view.OpenThread(evtID(1))
	if len(view.Attachments()) != 0 {
		t.Error("the chat's files don't come along")
	}
	if got := view.GetInputText(); got != "" {
		t.Errorf("a new thread starts empty: %q", got)
	}
	view.SetInputText("just here")
	view.CloseThread()
	if got := view.GetInputText(); got != "for everyone" {
		t.Errorf("chat: %q", got)
	}
	if len(view.Attachments()) != 1 {
		t.Error("the chat's files are back")
	}
	view.OpenThread(evtID(1))
	open := view.thread
	if view.OpenThread(evtID(1)); view.thread != open {
		t.Error("it's already open")
	}
	if got := view.GetInputText(); got != "just here" {
		t.Errorf("thread: %q", got)
	}
}

func TestThreadRelation(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	if to := view.takeRelation(); to.relatesTo != nil || to.extra != nil {
		t.Errorf("in the chat: %+v", to)
	}
	view.OpenThread(evtID(1))
	alsoSend := tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl)
	if !view.onThreadKey(alsoSend) {
		t.Fatal("Ctrl+o is the thread's own key")
	}
	to := view.takeRelation()
	if to.relatesTo.GetThreadParent() != evtID(1) || to.relatesTo.GetReplyTo() != evtID(4) || !to.relatesTo.IsFallingBack || to.extra[broadcastKey] != true {
		t.Errorf("with Ctrl+o: %+v %v", to.relatesTo, to.extra)
	}
	if to = view.takeRelation(); to.relatesTo.GetThreadParent() != evtID(1) || to.extra != nil {
		t.Errorf("only that one message also goes to the chat: %+v", to)
	}
	view.editing = view.Room.GetEventByID(evtID(4))
	if to = view.takeRelation(); to.relatesTo.Type != event.RelReplace {
		t.Errorf("an edit stays an edit: %+v", to.relatesTo)
	}
	view.CloseThread()
	if view.onThreadKey(alsoSend) {
		t.Error("in the chat Ctrl+o switches the profile")
	}
	// /reply on Slack: the network makes it a thread, so it's one here too.
	view.replying = view.Room.GetEventByID(evtID(4))
	if to = view.takeRelation(); to.relatesTo.GetThreadParent() != evtID(1) {
		t.Errorf("a reply on Slack: %+v", to.relatesTo)
	}
}

func TestThreadFilesAreAllReplies(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	view.OpenThread(evtID(1))
	sent := make(chan sendTo, 2)
	orig := sendFile
	sendFile = func(_ *RoomView, _, _ string, to sendTo) { sent <- to }
	defer func() { sendFile = orig }()
	view.attached.items = []pendingFile{{path: "/a"}, {path: "/b"}}
	view.SendAttachments("")
	for range 2 {
		if to := <-sent; to.relatesTo.GetThreadParent() != evtID(1) {
			t.Errorf("not in the thread: %+v", to.relatesTo)
		}
	}
}

func TestMarkThreadRead(t *testing.T) {
	view, start := threadRoom(t, "slack", deployThread...)
	view.OpenThread(evtID(1))
	view.markThreadRead(readLocal)
	if got := threadSeen.at(evtID(1)); !got.Equal(start.Add(4 * time.Minute).Truncate(time.Millisecond)) {
		t.Errorf("read up to %v", got)
	}
	// The chat is hidden behind the thread: something new there keeps it unread, a new reply here doesn't.
	addEvents(view.Room, start, chatEvt{n: 200, from: sam, text: "more", thread: 1})
	if view.chatUnseen() {
		t.Error("a reply in the open thread is seen")
	}
	addEvents(view.Room, start, chatEvt{n: 201, from: sam, text: "in the chat"}, chatEvt{n: 202, from: sam, text: "again", thread: 1})
	if !view.chatUnseen() {
		t.Error("a message in the chat isn't seen while a thread covers it")
	}
	if view.split = true; view.chatUnseen() {
		t.Error("it is seen when the thread is beside the chat")
	}
}

func TestThreadSeenSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	freshThreadSeen(t, dir)
	since := threadSeen.at("$x")
	if time.Since(since) > time.Minute {
		t.Errorf("replies from before the first run aren't new: %v", since)
	}
	later := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	if !threadSeen.mark("$x", later) || threadSeen.mark("$x", later) {
		t.Error("mark reports whether it changed")
	}
	threadSeen.save()
	threadSeen = &threadSeenStore{}
	threadSeen.use(dir)
	if got := threadSeen.at("$x"); !got.Equal(later) {
		t.Errorf("after a restart: %v", got)
	}
	if got := threadSeen.at("$y"); !got.Equal(since) {
		t.Errorf("the start doesn't move: %v, was %v", got, since)
	}
	if _, err := os.Stat(filepath.Join(dir, "threads.json")); err != nil {
		t.Error(err)
	}
}

// Jumping to a quoted message that's folded into a thread opens that thread on it.
func TestJumpIntoThread(t *testing.T) {
	view, _ := threadRoom(t, "whatsapp", deployThread...)
	if !view.selectInThread(view.Room.GetEventByID(evtID(4))) {
		t.Fatal("not opened")
	}
	if view.thread == nil || !view.selecting || view.thread.content.selected != 4 {
		t.Error("the reply is selected in its thread")
	}
	if view.CloseThread(); view.selectInThread(view.Room.GetEventByID(evtID(3))) {
		t.Error("a message in the chat isn't in a thread")
	}
}

// Your own messages are on the right, and so is their thread's line.
func TestOwnThreadLineIsOnTheRight(t *testing.T) {
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(40, 1)
	line := &threadLine{count: 2}
	line.draw(sim, 5, 30, 0, true, "off", time.Now())
	if got := screenText(sim, 40, 1)[0]; got != strings.Repeat(" ", 21)+"2 replies" {
		t.Errorf("%q", got)
	}
}

// Keys and reading go through the main view: Ctrl+o belongs to the thread, and the chat behind it stays unread.
func TestThreadInMainView(t *testing.T) {
	view, start := threadRoom(t, "slack", deployThread...)
	main := view.parent
	view.peek = true // nothing is sent to a backend
	main.currentRoom = view
	view.OpenThread(evtID(1))
	main.OnKeyEvent(tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl))
	if !view.thread.alsoSend || main.modal != nil {
		t.Error("Ctrl+o in a thread also sends to the chat")
	}
	addEvents(view.Room, start, chatEvt{n: 201, from: sam, text: "in the chat"})
	view.peek = false
	main.MarkRead(view)
	if req := view.Room.GetMarkAsReadParams(); req == nil || req.EventID != evtID(201) {
		t.Error("the chat was marked read behind the thread")
	}
}

func TestSearchAndThreads(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	hits := func() (rows []database.EventRowID) {
		tl := *view.Room.TimelineCache.Current()
		for _, h := range view.visibleHits(tl) {
			rows = append(rows, h.row)
		}
		return
	}
	if got := hits(); len(got) != 4 {
		t.Errorf("in the chat: %v", got)
	}
	// Enter on a match that's a reply opens its thread there.
	orig := searchLocal
	searchLocal = func(*RoomView, string) ([]*database.Event, error) { return nil, nil }
	defer func() { searchLocal = orig }()
	view.OpenSearch()
	view.search.cur = 0
	shownTexts(view)
	view.content.FocusRow(2)
	view.OnKeyEvent(tcell.NewEventKey(tcell.KeyEnter, 13, tcell.ModNone))
	if view.thread == nil || view.thread.content.selected != 2 {
		t.Fatal("the match's thread isn't open on it")
	}
	if got := hits(); !slices.Equal(got, []database.EventRowID{1, 2, 4}) {
		t.Errorf("a search in a thread only finds what's in it: %v", got)
	}
}
