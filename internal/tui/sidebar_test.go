package tui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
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
	cfg.Preferences.ImageProtocol = "ansi" // never write to the terminal the tests run in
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

// Per chat avatar, name and time, then network, who said what and the unread count.
func TestDetailedSidebar(t *testing.T) {
	main := sidebarMain(t,
		sidebarRoom(1, "Maya", oneOther, oneOther[0], 4*time.Minute, `{"msgtype":"m.text","body":"dinner at 8?\nI booked"}`, 2),
		sidebarRoom(2, "Design team", twoOthers, twoOthers[0], time.Hour, `{"msgtype":"m.image","body":"logo.png","filename":"logo.png"}`, 0),
		sidebarRoom(3, "Rahul", oneOther, sidebarMe, 3*time.Hour, `{"msgtype":"m.text","body":"see you"}`, 0),
	)
	main.roomList.selected = "!Design team:x"
	sim, rows := drawSidebar(t, main, 38, 7)
	whatsapp, _ := BridgeIconColor("whatsapp")
	slack, _ := BridgeIconColor("slack")
	for i, want := range []string{
		"  MA   Maya                       4m", " ▁▁▁▁  " + whatsapp + " dinner at 8? I booked    2",
		"▌ DT   Design team                1h", "▌▁▁▁▁  " + slack + " Arjun: Photo",
		"  RA   Rahul                      3h", " ▁▁▁▁  " + whatsapp + " You: see you", "",
	} {
		if got := strings.TrimRight(rows[i], " "); got != want {
			t.Errorf("row %d:\n got %q\nwant %q", i, got, want)
		}
	}
	colors := func(x, y int) [2]tcell.Color {
		_, _, style, _ := sim.GetContent(x, y)
		fg, bg, _ := style.Decompose()
		return [2]tcell.Color{fg, bg}
	}
	text := avatarColor("!Maya:x")
	tile := mixColor(tcell.NewHexColor(0x0b0e13), text, avatarTint)
	for _, x := range []int{1, 4} {
		if got := colors(x, 0); got != [2]tcell.Color{text, tile} {
			t.Errorf("the avatar is tinted: %v", got)
		}
		if got := colors(x, 1); got != [2]tcell.Color{ColorPane, tile} {
			t.Errorf("a hairline of the list's background is under the avatar: %v", got)
		}
		if got := colors(x, 3); got[0] != ColorBarBackground {
			t.Errorf("the selected chat's hairline has the selection's background: %v", got)
		}
	}
	if got := colors(33, 1); got[1] != ColorUnreadBadge {
		t.Error("the unread count is a solid block")
	}
	if got := colors(35, 0); got[0] != ColorStatusText {
		t.Error("the time is dim, also of an unread chat")
	}
	for y := 2; y <= 3; y++ {
		if got := colors(0, y); got != [2]tcell.Color{ColorSelectionBackground, ColorBarBackground} {
			t.Errorf("the selection's line on row %d: %v", y, got)
		}
		if got := colors(37, y); got[1] != ColorBarBackground {
			t.Error("the selection reaches the right edge")
		}
	}
}

// Where the terminal shows images the initials are a picture, one for all chats that look the same.
func TestAvatarImage(t *testing.T) {
	type call struct {
		key        string
		x, y, w, h int
		behind     tcell.Color
	}
	var calls []call
	old := drawCellImage
	t.Cleanup(func() { drawCellImage = old })
	drawCellImage = func(_ mauview.Screen, _, key string, x, y, w, h int, behind tcell.Color, makePNG func() []byte) bool {
		calls = append(calls, call{key, x, y, w, h, behind})
		return len(makePNG()) > 0
	}
	main := sidebarMain(t,
		sidebarRoom(1, "Maya", oneOther, oneOther[0], time.Minute, `{"msgtype":"m.text","body":"a"}`, 0),
		sidebarRoom(2, "माया", oneOther, oneOther[0], time.Hour, `{"msgtype":"m.text","body":"b"}`, 0),
	)
	_, rows := drawSidebar(t, main, 38, 8)
	if len(calls) != 1 || calls[0].x != 1 || calls[0].y != 0 || calls[0].w != 4 || calls[0].h != 2 {
		t.Fatalf("one picture, for Maya: %+v", calls)
	}
	if strings.Contains(rows[0], "MA") {
		t.Error("the letters aren't written twice")
	}
	if !strings.Contains(rows[2], "मय") {
		t.Errorf("letters our font lacks are text: %q", rows[2])
	}
	main.roomList.selected = "!Maya:x"
	drawSidebar(t, main, 38, 8)
	if calls[0].behind != tcell.ColorDefault || calls[1].behind != ColorBarBackground {
		t.Error("the row's background shows in the gap above and below the tile")
	}
	if calls[1].key != calls[0].key {
		t.Error("the picture is reused")
	}
}

func TestAvatarPNGIsCentred(t *testing.T) {
	back, text := tcell.NewHexColor(0x202020), tcell.NewHexColor(0xffffff)
	for _, letters := range []string{"MA", "WM", "H"} {
		for _, cell := range [][2]int{{10, 20}, {17, 35}, {8, 17}} {
			img, err := png.Decode(bytes.NewReader(avatarPNG(letters, back, text, cell[0], cell[1])))
			if err != nil {
				t.Fatal(err)
			}
			b, ink := img.Bounds(), image.Rectangle{}
			for _, y := range []int{0, b.Dy() - 1} {
				if _, _, _, a := img.At(b.Dx()/2, y).RGBA(); a != 0 {
					t.Error("a see-through gap above and below the tile")
				}
			}
			if _, _, _, a := img.At(0, b.Dy()/2).RGBA(); a == 0 {
				t.Error("the tile is as wide as its cells")
			}
			for y := range b.Dy() {
				for x := range b.Dx() {
					if r, _, _, _ := img.At(x, y).RGBA(); r>>8 > 0x80 {
						ink = ink.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if ink.Empty() || b.Dx()*cell[1]*2 != b.Dy()*cell[0]*4 {
				t.Fatalf("%s %v: %v in %v", letters, cell, ink, b)
			}
			left, right, top, bottom := ink.Min.X, b.Dx()-ink.Max.X, ink.Min.Y, b.Dy()-ink.Max.Y
			if max(left-right, right-left) > 3 || max(top-bottom, bottom-top) > 2 || left < 2 {
				t.Errorf("%s %v: margins %d %d, %d %d", letters, cell, left, right, top, bottom)
			}
		}
	}
}

// All rows of a chat open it, also with a header row above and after scrolling.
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
	run("Avatars: photos → off")
	run("Avatars: off → initials")
	run("Avatars: initials → photos")
	if !strings.Contains(text(), "MA") {
		t.Error("a chat without a photo keeps its initials")
	}
	run("Avatars: photos → off")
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
	// Group chats show avatars too, so these stay in reach.
	run("Avatars: off → initials")
	run("Group chats: flat → bubbles")
	run("Group chats: bubbles → flat")
	if got := main.config.Preferences.GroupStyle; got != "flat" {
		t.Errorf("group style %q", got)
	}
}

// The detailed list has its own background, a little apart from the chat's; compact keeps the screen's.
func TestDetailedSidebarBackground(t *testing.T) {
	main := sidebarMain(t, sidebarRoom(1, "Maya", oneOther, oneOther[0], time.Hour, `{"msgtype":"m.text","body":"a"}`, 0))
	for style, want := range map[string]tcell.Color{"": ColorPane, "compact": tcell.ColorDefault} {
		main.config.Preferences.SidebarStyle = style
		sim := tcell.NewSimulationScreen("")
		_ = sim.Init()
		sim.SetSize(38, 8)
		newBufferedRoot(main.roomList).Draw(sim)
		for _, at := range [][2]int{{0, 0}, {37, 7}, {10, 1}} {
			_, _, cell, _ := sim.GetContent(at[0], at[1])
			if _, bg, _ := cell.Decompose(); bg != want {
				t.Errorf("%q at %v: %v, want %v", style, at, bg, want)
			}
		}
	}
}
