package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
	"go.mau.fi/util/jsontime"
	"go.mau.fi/util/ptr"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
)

const sidebarMe = id.UserID("@me:x")

// sidebarRoom is a synced chat whose last message is content from sender, sent ago.
func sidebarRoom(row int, name string, heroes []id.UserID, sender id.UserID, ago time.Duration, content string, unread int) *jsoncmd.SyncRoom {
	at := jsontime.UM(time.Now().Add(-ago))
	msg, member := database.EventRowID(row*10+1), database.EventRowID(row*10+2)
	return &jsoncmd.SyncRoom{
		Meta: &database.Room{
			ID: id.RoomID("!" + name + ":x"), Name: ptr.Ptr(name), SortingTimestamp: at, PreviewEventRowID: msg,
			CreationContent: &event.CreateEventContent{}, LazyLoadSummary: &mautrix.LazyLoadSummary{Heroes: heroes},
			UnreadCounts: database.UnreadCounts{UnreadMessages: unread},
		},
		Events: []*database.Event{
			{RowID: msg, ID: id.EventID("$" + name), Sender: sender, Type: "m.room.message", Timestamp: at, Content: json.RawMessage(content)},
			{RowID: member, ID: id.EventID("$m" + name), Sender: sender, Type: "m.room.member", StateKey: ptr.Ptr(string(sender)),
				Content: json.RawMessage(`{"membership":"join","displayname":"Arjun Mehta"}`)},
		},
		State: map[event.Type]map[string]database.EventRowID{event.StateMember: {string(sender): member}},
	}
}

func sidebarMain(t *testing.T, rooms ...*jsoncmd.SyncRoom) *MainView {
	t.Helper()
	resetLoggedOut(t)
	gs := store.NewStore()
	gs.UserID = sidebarMe
	sync := &jsoncmd.SyncComplete{Rooms: map[id.RoomID]*jsoncmd.SyncRoom{}}
	for _, room := range rooms {
		sync.Rooms[room.Meta.ID] = room
	}
	gs.ApplySync(sync)
	cfg := config.NewConfigAt(t.TempDir(), t.TempDir())
	main := &MainView{matrix: &client.Client{Store: gs}, config: cfg, parent: &App{}}
	main.roomList = NewRoomList(main)
	main.roomView = mauview.NewBox(nil).SetBorder(false)
	return main
}

func drawSidebar(t *testing.T, main *MainView, w, h int) (tcell.SimulationScreen, []string) {
	t.Helper()
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(w, h)
	main.roomList.Draw(sim)
	return sim, screenText(sim, w, h)
}

var (
	oneOther  = []id.UserID{"@whatsapp_1:x"}
	twoOthers = []id.UserID{"@slackgo_1:x", "@slackgo_2:x"}
)

// Two rows per chat: avatar, name and time; then who said what, and the unread count.
func TestDetailedSidebar(t *testing.T) {
	main := sidebarMain(t,
		sidebarRoom(1, "Maya", oneOther, oneOther[0], 4*time.Minute, `{"msgtype":"m.text","body":"dinner at 8?\nI booked"}`, 2),
		sidebarRoom(2, "Design team", twoOthers, twoOthers[0], time.Hour, `{"msgtype":"m.image","body":"logo.png","filename":"logo.png"}`, 0),
		sidebarRoom(3, "Rahul", oneOther, sidebarMe, 3*time.Hour, `{"msgtype":"m.text","body":"see you"}`, 0),
	)
	main.roomList.selected = "!Rahul:x"
	sim, rows := drawSidebar(t, main, 38, 8)
	for i, want := range [][]string{
		{" MA ", " Maya ", "4m"}, {"dinner at 8? I booked", " 2"},
		{" DT ", " Design team ", "1h"}, {"Arjun: Photo"},
		{"▌", " RA ", " Rahul ", "3h"}, {"▌", "You: see you"},
	} {
		for _, text := range want {
			if !strings.Contains(rows[i], text) {
				t.Errorf("row %d lacks %q: %q", i, text, rows[i])
			}
		}
	}
	icon, _ := BridgeIconColor("whatsapp")
	if r, _, style, _ := sim.GetContent(5, 1); string(r) != icon {
		t.Errorf("the network's badge is in the avatar's corner, got %q", r)
	} else if _, bg, _ := style.Decompose(); bg != tcell.ColorDefault {
		t.Error("the badge sits in a notch showing the row's background")
	}
	if _, _, style, _ := sim.GetContent(2, 0); style != tcell.StyleDefault.Background(avatarColor("!Maya:x")).Foreground(ColorOnPill).Bold(true) {
		t.Error("the avatar is a solid tile in the chat's colour")
	}
	if _, _, style, _ := sim.GetContent(36, 1); style == tcell.StyleDefault {
		t.Error("the unread count is a pill")
	}
	if r, _, _, _ := sim.GetContent(37, 1); r != ' ' {
		t.Errorf("the last column stays empty, got %q", r)
	}
}

// Both rows of a chat open it, also with a header row above and after scrolling.
func TestDetailedSidebarClicks(t *testing.T) {
	var rooms []*jsoncmd.SyncRoom
	for i, name := range []string{"a", "b", "c", "d", "e"} {
		rooms = append(rooms, sidebarRoom(i+1, name, oneOther, oneOther[0], time.Duration(i+1)*time.Hour, `{"msgtype":"m.text","body":"x"}`, 0))
	}
	main := sidebarMain(t, rooms...)
	main.config.Preferences.EnablePanels = true
	list := main.roomList
	drawSidebar(t, main, 38, 7) // a title and three chats
	if list.addScrollOffset(1); list.scrollOffset != 1 {
		t.Errorf("scrolled one chat: offset %d", list.scrollOffset)
	}
	list.scrollOffset = 0
	check := func(y int, want id.RoomID) {
		t.Helper()
		if got, _ := list.roomAt(y); got != want {
			t.Errorf("row %d is %q, want %q", y, got, want)
		}
	}
	check(0, "")
	check(1, "!a:x")
	check(2, "!a:x")
	check(3, "!b:x")
	list.SetSelected("!e:x")
	if list.scrollOffset != 2 {
		t.Errorf("the selected chat is scrolled into view: offset %d", list.scrollOffset)
	}
	check(1, "!c:x")
	check(6, "!e:x")
	check(7, "")
	list.addScrollOffset(100)
	if list.scrollOffset != 2 {
		t.Errorf("scrolling stops at the last chat: offset %d", list.scrollOffset)
	}
}

// Previews follow edits and deletions, and leave out what you cleared.
func TestPreviewFollowsTheMessage(t *testing.T) {
	main := sidebarMain(t, sidebarRoom(1, "Maya", oneOther, oneOther[0], time.Hour, `{"msgtype":"m.text","body":"frist"}`, 0))
	entry := main.matrix.ReversedRoomList.Current()[0]
	preview := func() string { return main.roomList.chatPreview(entry) }
	if preview() != "frist" {
		t.Fatalf("got %q", preview())
	}
	update := func(room *jsoncmd.SyncRoom) {
		main.matrix.ApplySync(&jsoncmd.SyncComplete{Rooms: map[id.RoomID]*jsoncmd.SyncRoom{"!Maya:x": room}})
	}
	at := entry.PreviewEvent.Timestamp
	original := func() *database.Event {
		return &database.Event{RowID: 11, ID: "$Maya", Sender: oneOther[0], Type: "m.room.message", Timestamp: at, Content: json.RawMessage(`{"msgtype":"m.text","body":"frist"}`)}
	}
	edited := original()
	edited.LastEditRowID = 19
	update(&jsoncmd.SyncRoom{Events: []*database.Event{
		{RowID: 19, ID: "$edit", Sender: oneOther[0], Type: "m.room.message", RelatesTo: "$Maya", RelationType: event.RelReplace, Timestamp: at,
			Content: json.RawMessage(`{"msgtype":"m.text","body":"* first","m.new_content":{"msgtype":"m.text","body":"first"}}`)},
		edited,
	}})
	if preview() != "first" {
		t.Errorf("after an edit: %q", preview())
	}
	deleted := original()
	deleted.RedactedBy = "$gone"
	update(&jsoncmd.SyncRoom{Events: []*database.Event{deleted}})
	if preview() != "Message deleted" {
		t.Errorf("after deleting: %q", preview())
	}
	cleared, _ := json.Marshal(store.ClearState{TS: time.Now().UnixMilli()})
	update(&jsoncmd.SyncRoom{AccountData: map[event.Type]*database.AccountData{store.AccountDataCleared: {Content: cleared}}})
	if preview() != "" {
		t.Errorf("cleared history shows in the list: %q", preview())
	}
}

func TestPreviewText(t *testing.T) {
	for _, c := range []struct{ kind, content, want string }{
		{"m.room.message", `{"msgtype":"m.text","body":"  a\n\n b\tc "}`, "a b c"},
		{"m.room.message", `{"msgtype":"m.image","body":"look!","filename":"a.jpg"}`, "Photo · look!"},
		{"m.room.message", `{"msgtype":"m.image","body":"a.gif","info":{"mimetype":"image/gif"}}`, "GIF"},
		{"m.room.message", `{"msgtype":"m.video","body":"a.mp4","info":{"fi.mau.gif":true}}`, "GIF"},
		{"m.room.message", `{"msgtype":"m.video","body":"a.mp4"}`, "Video"},
		{"m.room.message", `{"msgtype":"m.audio","body":"a.ogg","org.matrix.msc3245.voice":{}}`, "Voice message"},
		{"m.room.message", `{"msgtype":"m.audio","body":"song.mp3"}`, "Audio"},
		{"m.room.message", `{"msgtype":"m.file","body":"","filename":"cv.pdf"}`, "cv.pdf"},
		{"m.room.message", `{"msgtype":"m.file","body":""}`, "File"},
		{"m.sticker", `{"body":"smile"}`, "Sticker"},
		{"m.room.message", `{}`, ""},
	} {
		if got := previewText(&database.Event{Type: c.kind, Content: json.RawMessage(c.content)}); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.kind, c.content, got, c.want)
		}
	}
	long := "é" + strings.Repeat("€", 40_000)
	if got := oneLine(long); len(got) > maxPreviewBytes || strings.Trim(got, "é€") != "" {
		t.Errorf("a long message is cut between letters: %d bytes", len(got))
	}
}

func TestInitials(t *testing.T) {
	for name, want := range map[string]string{
		"Maya": "MA", "Maya Rao": "MR", "maya de rao": "MD", "J": "J", "+91 98765 43210": "#", "🎉 Party": "PA",
		"": "#", "#general": "GE", "李雷": "李", "Émile Zola": "ÉZ",
	} {
		if got := initials(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestListTime(t *testing.T) {
	now := time.Date(2026, 12, 31, 15, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at          time.Time
		style, want string
	}{
		{now.Add(-5 * time.Minute), "", "5m"},
		{now.Add(-5 * time.Minute), "absolute", "14:55"},
		{now.AddDate(0, 0, -1), "absolute", "30 Dec"},
		{now.AddDate(-1, 0, 0), "absolute", "Dec 2025"},
		{now, "off", ""},
		{time.UnixMilli(0), "", ""},
		{time.Time{}, "", ""},
	} {
		if got := listTime(c.at, c.style, now); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.at, c.style, got, c.want)
		}
	}
}

func TestSidebarWidth(t *testing.T) {
	for _, c := range []struct {
		style       string
		set, window int
		want        int
	}{
		{"", 0, 200, 38}, {"compact", 0, 200, 25}, {"", 50, 200, 50}, {"compact", 40, 200, 40},
		{"", 0, 90, 30}, {"", 50, 120, 50}, {"", 50, 80, 40}, {"", 0, 60, 25}, {"", 20, 60, 20},
	} {
		prefs := &config.UserPreferences{SidebarStyle: c.style, SidebarWidth: c.set}
		if got := sidebarWidthFor(prefs, c.window); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	if nextSidebarWidth(38) != 44 || nextSidebarWidth(33) != 38 || nextSidebarWidth(50) != 25 {
		t.Error("Ctrl+p steps wider, then starts over")
	}
}

// Ctrl+p's items change how the list is drawn right away.
func TestSidebarSettings(t *testing.T) {
	main := sidebarMain(t, sidebarRoom(1, "Maya", oneOther, oneOther[0], time.Hour, `{"msgtype":"m.text","body":"secret"}`, 0))
	run := func(prefix string) {
		t.Helper()
		for _, item := range main.sidebarItems() {
			if strings.HasPrefix(item.title, prefix) {
				item.run()
				return
			}
		}
		t.Fatalf("no %q in Ctrl+p", prefix)
	}
	text := func() string {
		_, rows := drawSidebar(t, main, 38, 4)
		return strings.Join(rows, "\n")
	}
	if !strings.Contains(text(), "secret") {
		t.Fatal("previews are on by default")
	}
	run("Message previews")
	if strings.Contains(text(), "secret") {
		t.Error("the message still shows with previews off")
	}
	run("Avatars")
	if strings.Contains(text(), "MA") {
		t.Error("the avatar still shows with avatars off")
	}
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(160, 20)
	main.Draw(sim)
	run("Sidebar width: 38 → 44")
	main.Draw(sim)
	if main.sidebarWidth != 44 || main.roomList.width != 44 {
		t.Errorf("width %d, drawn %d", main.sidebarWidth, main.roomList.width)
	}
	run("Chat list and Ctrl+k: detailed → compact")
	if main.roomList.rowHeight() != 1 {
		t.Error("compact is one row per chat")
	}
}
