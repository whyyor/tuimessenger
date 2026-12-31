package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
	"go.mau.fi/util/ptr"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// addState puts a state event in the room, like the ones loaded when a chat is opened.
func addState(room *store.RoomStore, row int, evtType, key, content string) {
	room.ApplyState(&database.Event{RowID: database.EventRowID(row), ID: evtID(row), Type: evtType, StateKey: ptr.Ptr(key),
		Sender: "@bot:x", Content: json.RawMessage(content)})
}

func addMember(room *store.RoomStore, row int, user id.UserID, name, photo string) {
	content, _ := json.Marshal(map[string]string{"membership": "join", "displayname": name, "avatar_url": photo})
	addState(room, row, "m.room.member", string(user), string(content))
}

func groupRoom(t *testing.T, evts ...chatEvt) (*RoomView, time.Time) {
	view, start := threadRoom(t, "slack", evts...)
	view.config.Preferences.ImageProtocol = "ansi" // never write to the terminal the tests run in
	view.config.Preferences.TimestampStyle = "absolute"
	addMember(view.Room, 901, priya, "Priya", "")
	addMember(view.Room, 902, sam, "Sam", "")
	// Known status: no background lookup in tests.
	for _, e := range evts {
		deliveries.entries[evtID(e.n)] = &deliveryEntry{state: deliveryDelivered, checked: time.Now()}
	}
	return view, start
}

func drawChat(t *testing.T, view *RoomView, w, h int) (tcell.SimulationScreen, []string) {
	t.Helper()
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(w, h)
	view.content.autoLoads = maxAutoLoads
	view.content.Draw(sim)
	return sim, screenText(sim, w, h)
}

func TestFlatGroup(t *testing.T) {
	view, start := groupRoom(t,
		chatEvt{n: 1, from: priya, text: "deploy failed"},
		chatEvt{n: 2, from: priya, text: "again"},
		chatEvt{n: 3, from: me, text: "on it"},
		chatEvt{n: 4, from: sam, text: "thanks", thread: 1})
	at := func(n int) string { return start.Add(time.Duration(n) * time.Minute).Format("15:04") }
	_, lines := drawChat(t, view, 40, 9)
	want := []string{
		"  PR  Priya  " + at(1),
		"      deploy failed",
		"      SA 1 reply 1 new  last " + threadTime(start.Add(4*time.Minute), "absolute", time.Now()), // a day, just after midnight
		"      again",
		"",
		"  YO  You  " + at(3),
		"      on it  ✓✓",
	}
	if got := strings.Join(lines[len(lines)-len(want):], "\n"); got != strings.Join(want, "\n") {
		t.Errorf("drawn:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

// Small print that doesn't fit after the text gets a row of its own.
func TestFlatSmallPrint(t *testing.T) {
	view, start := groupRoom(t, chatEvt{n: 1, from: me, text: "short"}, chatEvt{n: 2, from: me, text: "exactly twenty-one ch"})
	mv := view.content
	width := flatTextX + 1 + 22
	mv.update(width)
	msg := func(n int) *messages.UIMessage {
		return view.Room.GetEventByID(evtID(n)).RenderMeta.(*messages.UIMessage)
	}
	if lay := mv.layouts[msg(1)]; lay.metaRow || lay.metaX != flatTextX+len("short")+2 {
		t.Errorf("fits: %+v", lay)
	}
	if lay := mv.layouts[msg(2)]; !lay.metaRow || lay.metaX != flatTextX || lay.rows != 2 {
		t.Errorf("doesn't fit: %+v", lay)
	}
	// A message under another one shows its own time when it's selected.
	if meta := mv.layouts[msg(2)].meta; meta != "" {
		t.Errorf("small print: %q", meta)
	}
	mv.selected = 2
	msg(2).RedactedBy = "$x"
	mv.update(width)
	if meta, want := mv.layouts[msg(2)].meta, "deleted "+start.Add(2*time.Minute).Format("15:04"); meta != want {
		t.Errorf("selected: %q, want %q", meta, want)
	}
}

func TestFlatSelection(t *testing.T) {
	view, _ := groupRoom(t, chatEvt{n: 1, from: priya, text: "deploy failed"}, chatEvt{n: 2, from: sam, text: "ok", thread: 1})
	view.content.selected = 1
	sim, _ := drawChat(t, view, 40, 3)
	for y := range 3 {
		bar, _, style, _ := sim.GetContent(0, y)
		if fg, _, _ := style.Decompose(); bar != '▌' || fg != ColorSelectionBackground {
			t.Errorf("row %d: no bar", y)
		}
		if _, _, style, _ = sim.GetContent(39, y); style != tcell.StyleDefault.Background(ColorBarBackground) {
			t.Errorf("row %d isn't highlighted to the end", y)
		}
	}
	if _, _, style, _ := sim.GetContent(flatTextX, 1); style == style.Background(messages.SelectionBackground) {
		t.Error("the bubbles' highlight is on the text")
	}
}

// What a chat is comes from the bridge: a Telegram channel with one poster is flat, a Slack chat with two accounts isn't.
func TestFlatOnlyInGroups(t *testing.T) {
	heroes := map[string][]id.UserID{"one": {"@telegram_1:x"}, "two": {"@slack_1:x", "@slack_2:x"}}
	for _, c := range []struct {
		name, others, bridge string
		flat, dm             bool
	}{
		{"one person, not loaded yet", "one", "", false, true},
		{"group, not loaded yet", "two", "", true, false},
		{"channel with one poster", "one", `{}`, true, false},
		{"direct chat", "one", `{"com.beeper.room_type.v2":"dm"}`, false, true},
		{"direct chat with two accounts", "two", `{"com.beeper.room_type.v2":"dm"}`, false, true},
		{"group direct message", "one", `{"com.beeper.room_type.v2":"group_dm"}`, true, false},
	} {
		view, _ := threadRoom(t, "slack", deployThread...)
		meta := *view.Room.Meta.Current()
		summary := *meta.LazyLoadSummary
		summary.Heroes = heroes[c.others]
		meta.LazyLoadSummary = &summary
		view.Room.ApplySync(&jsoncmd.SyncRoom{Meta: &meta})
		view.Room.Meta.SetCurrent(&meta)
		if c.bridge != "" {
			addState(view.Room, 900, event.StateBridge.Type, "x", c.bridge)
		}
		view.content.update(80)
		if view.content.flat != c.flat || view.content.isDM() != c.dm {
			t.Errorf("%s: flat %v dm %v", c.name, view.content.flat, view.content.isDM())
		}
	}
}

// The chat is laid out again when its state loads and shows it's a group after all.
func TestFlatAfterStateLoads(t *testing.T) {
	view, _ := threadRoom(t, "slack", deployThread...)
	meta := *view.Room.Meta.Current()
	meta.LazyLoadSummary = nil // nobody known yet
	view.Room.Meta.SetCurrent(&meta)
	view.content.update(80)
	addState(view.Room, 903, event.StateBridge.Type, "x", `{}`)
	view.content.update(80)
	for _, lay := range view.content.layouts {
		if !lay.service && !lay.flat {
			t.Error("still a bubble")
		}
	}
}

func TestFlatPhotos(t *testing.T) {
	_, loads := testPhotos(t, func(id.ContentURI) ([]byte, error) { return widePhoto(), nil })
	var keys []string
	oldDraw, oldUsable := drawCellImage, imagesUsable
	t.Cleanup(func() { drawCellImage, imagesUsable = oldDraw, oldUsable })
	imagesUsable = func(string) bool { return true }
	drawCellImage = func(_ mauview.Screen, _, key string, _, _, _, _ int, _ tcell.Color, _ func() []byte) bool {
		keys = append(keys, key)
		return true
	}
	view, _ := groupRoom(t, chatEvt{n: 1, from: priya, text: "hi"}, chatEvt{n: 2, from: sam, text: "hey"}, chatEvt{n: 3, from: priya, text: "lunch?"})
	addMember(view.Room, 903, priya, "Priya", "mxc://x/priya")
	drawChat(t, view, 40, 9)
	waitLoads(t, loads, 1)
	keys = nil
	drawChat(t, view, 40, 9)
	if len(keys) != 3 || !strings.HasPrefix(keys[0], "photo:mxc://x/priya") || !strings.HasPrefix(keys[1], "avatar:SA") || keys[2] != keys[0] {
		t.Errorf("tiles: %q", keys)
	}
	if loads.Load() != 1 {
		t.Errorf("the same photo loaded %d times", loads.Load())
	}
}

// Violet is yours alone, and someone keeps their colour.
func TestPersonColor(t *testing.T) {
	seen := map[tcell.Color]bool{}
	for _, user := range []id.UserID{"@a:x", "@b:x", "@c:x", "@d:x", "@e:x", "@f:x", "@g:x", "@h:x", "@i:x", "@j:x"} {
		if personColor(user) != personColor(user) || personColor(user) == ColorPillViolet {
			t.Errorf("%s: %v", user, personColor(user))
		}
		seen[personColor(user)] = true
	}
	if len(seen) < 3 {
		t.Errorf("only %d colours for ten people", len(seen))
	}
}

// The look before group chats became a flat list: no tiles, and bubbles.
func TestOldGroupLook(t *testing.T) {
	view, start := groupRoom(t, chatEvt{n: 1, from: priya, text: "deploy failed"}, chatEvt{n: 2, from: me, text: "on it"},
		chatEvt{n: 3, from: sam, text: "thanks", thread: 1})
	prefs := &view.config.Preferences
	bottom := func(n int) string {
		_, lines := drawChat(t, view, 40, 9)
		return strings.Join(lines[len(lines)-n:], "\n")
	}
	at := func(n int) string { return start.Add(time.Duration(n) * time.Minute).Format("15:04") }
	if !strings.Contains(bottom(6), "PR  Priya") {
		t.Fatal("no tile to begin with")
	}
	prefs.Avatars = "off" // in an open chat: the text moves at once
	want := strings.Join([]string{
		"  Priya  " + at(1),
		"  deploy failed",
		"  SA 1 reply 1 new  last " + threadTime(start.Add(3*time.Minute), "absolute", time.Now()),
		"",
		"  You  " + at(2),
		"  on it  ✓✓",
	}, "\n")
	if got := bottom(6); got != want {
		t.Errorf("without avatars:\n%s\nwant:\n%s", got, want)
	}
	sim, _ := drawChat(t, view, 40, 9)
	for y := range 9 {
		if _, _, style, _ := sim.GetContent(flatTileX, y); style != tcell.StyleDefault {
			t.Errorf("a tile is still drawn in row %d", y)
		}
	}
	prefs.Avatars, prefs.GroupStyle = "", "bubbles"
	got := bottom(5)
	if !strings.Contains(got, "┃ deploy failed") || !strings.HasSuffix(got, "✓✓ ┃") || !strings.Contains(got, "1 reply") || strings.Contains(got, "PR") {
		t.Errorf("bubbles:\n%s", got)
	}
	view.OpenThread(evtID(1))
	if _, lines := drawChat(t, view, 40, 9); view.thread == nil || !strings.Contains(strings.Join(lines, "\n"), "deploy failed") {
		t.Error("threads don't open from bubbles")
	}
	prefs.GroupStyle = "flat"
	view.CloseThread()
	if !strings.Contains(bottom(6), "PR  Priya") {
		t.Error("not back to the flat list")
	}
}
