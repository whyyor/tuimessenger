package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"

	"github.com/whyyor/tuimessenger/internal/rpc/client"
	"github.com/whyyor/tuimessenger/internal/tui/config"
)

// Which networks the active profile shows; anything unknown shows every chat, so nothing hides by mistake.
func TestProfileNetworks(t *testing.T) {
	cfg := &config.Config{Profiles: []config.Profile{{Name: "work", Networks: []string{"slack"}}}}
	for profile, want := range map[string][]string{
		"":                 nil, // no profile: all
		"all":              nil,
		"work":             {"slack"},
		"network:whatsapp": {"whatsapp"}, // a network profile (step 4)
		"gone":             nil,          // not defined (anymore): all
	} {
		cfg.Preferences.Profile = profile
		networks, all := cfg.ProfileNetworks()
		if all != (want == nil) || !slices.Equal(networks, want) {
			t.Errorf("%q: networks %v, all %v; want %v", profile, networks, all, want)
		}
	}
}

// The active profile hides other networks' chats, and chats with no network; logged-out hiding still applies on top.
func TestHiddenNetworksFollowsProfile(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t)
	main.config.Profiles = []config.Profile{{Name: "messenger", Networks: []string{"facebook"}}}
	hidden := func(bridge string) bool { return main.roomList.hiddenNetworks()(bridge) }

	if hidden("whatsapp") || hidden("facebook") || hidden("") {
		t.Error("no profile: nothing hidden")
	}

	main.config.Preferences.Profile = "messenger"
	if !hidden("whatsapp") || hidden("facebook") {
		t.Error("messenger profile: WhatsApp hidden, Messenger shown")
	}
	if !hidden("") {
		t.Error("chats with no network (notes, bridge bots) show only in all")
	}

	// Logged out of the profile's own network: hidden all the same, unless show_logged_out is on.
	noteNetworks([]client.Network{{Name: "facebook"}})
	if !hidden("facebook") {
		t.Error("a logged-out network stays hidden inside a profile")
	}
	main.config.Preferences.ShowLoggedOut = true
	if hidden("facebook") || !hidden("whatsapp") {
		t.Error("show_logged_out brings back logged-out chats, but doesn't switch the profile off")
	}
}

// The sidebar and Ctrl+k both follow the profile; the open chat stays in the sidebar.
func TestProfileFiltersSidebarAndSwitcher(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t) // "Peter" on WhatsApp (!wa:x), "Nadia" on Messenger (!fb:x)
	main.config.Profiles = []config.Profile{{Name: "messenger", Networks: []string{"facebook"}}}
	main.config.Preferences.Profile = "messenger"

	if got := switcherNames(NewFuzzySearchModal(main, 42, 12)); !slices.Equal(got, []string{"Nadia"}) {
		t.Errorf("Ctrl+k: %v, want only Nadia", got)
	}

	rooms := main.matrix.ReversedRoomList.Current()
	var names []string
	for _, r := range listedRooms(rooms, "!wa:x", main.roomList.hiddenNetworks()) {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"Nadia", "Peter"}) {
		t.Errorf("sidebar with Peter's chat open: %v (the open chat stays)", names)
	}
}

// The switcher lists All, your profiles in file order, then one per logged-in network (sorted, with its name).
func TestSwitcherProfiles(t *testing.T) {
	resetLoggedOut(t)
	cfg := &config.Config{Profiles: []config.Profile{
		{Name: "work", Networks: []string{"slack"}},
		{Name: "personal", Networks: []string{"whatsapp", "signal"}},
	}}
	ids := func() (out []string) {
		for _, e := range switcherProfiles(cfg) {
			out = append(out, e.ID)
		}
		return out
	}

	// Before the backend says which networks are logged in: no network profiles, rather than guessing.
	if got := ids(); !slices.Equal(got, []string{"all", "work", "personal"}) {
		t.Errorf("before the backend answered: %v", got)
	}

	// Map order is random, so run it a few times: the network part must come out the same, sorted.
	noteNetworks([]client.Network{
		{Name: "whatsapp", Logins: []client.NetworkLogin{{ID: "1"}}},
		{Name: "facebook", Logins: []client.NetworkLogin{{ID: "2"}}},
		{Name: "telegram"}, // logged out: no network profile
	})
	want := []string{"all", "work", "personal", "network:facebook", "network:whatsapp"}
	for range 20 {
		if got := ids(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	list := switcherProfiles(cfg)
	if fb := list[3]; fb.Title != networkName("facebook") || !fb.IsNetwork || !slices.Equal(fb.Networks, []string{"facebook"}) {
		t.Errorf("Messenger's network profile: %+v", fb)
	}
	if work := list[1]; work.IsNetwork || work.Title != "work" || !slices.Equal(work.Networks, []string{"slack"}) {
		t.Errorf("your profile: %+v", work)
	}
}

// A network profile whose network is logged out shows every chat instead of an empty list, unless
// show_logged_out keeps that network's chats on screen anyway.
func TestNetworkProfileLoggedOutShowsAll(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t) // "Peter" on WhatsApp, "Nadia" on Messenger
	main.config.Preferences.Profile = "network:facebook"
	hidden := func(bridge string) bool { return main.roomList.hiddenNetworks()(bridge) }

	noteNetworks([]client.Network{
		{Name: "facebook", Logins: []client.NetworkLogin{{ID: "1"}}},
		{Name: "whatsapp", Logins: []client.NetworkLogin{{ID: "2"}}},
	})
	if !hidden("whatsapp") || hidden("facebook") {
		t.Error("logged in: only Messenger's chats")
	}

	noteNetworks([]client.Network{{Name: "facebook"}, {Name: "whatsapp", Logins: []client.NetworkLogin{{ID: "2"}}}})
	if hidden("whatsapp") || hidden("") {
		t.Error("its network logged out: every chat shows instead of an empty list")
	}

	main.config.Preferences.ShowLoggedOut = true
	if hidden("facebook") || !hidden("whatsapp") {
		t.Error("show_logged_out: the network profile applies again, with Messenger's (dimmed) chats")
	}
}

// switcherRows is what the switcher shows: headers as "# name", items as "title|detail".
func switcherRows(p *CommandPalette) (rows []string) {
	for _, r := range p.rows {
		if r.item == nil {
			rows = append(rows, "# "+r.header)
		} else {
			rows = append(rows, r.item.title+"|"+r.item.detail)
		}
	}
	return rows
}

// Ctrl+o lists your profiles and the logged-in networks under their own headers, with the active one marked and
// selected; Enter switches the profile, saves it and the chat list follows.
func TestProfileSwitcher(t *testing.T) {
	resetLoggedOut(t)
	_, _, _ = fakeToasts(t)
	main := networksMain(t) // "Peter" on WhatsApp, "Nadia" on Messenger
	main.config.Dir = t.TempDir()
	main.config.Profiles = []config.Profile{{Name: "work", Networks: []string{"slack"}}}
	noteNetworks([]client.Network{
		{Name: "whatsapp", Logins: []client.NetworkLogin{{ID: "1"}}},
		{Name: "facebook", Logins: []client.NetworkLogin{{ID: "2"}}},
	})

	p := NewProfileSwitcher(main)
	want := []string{
		"# Profiles",
		"All|current",
		"work|" + BridgeIcon("slack"),
		"+ New profile|name it, tick networks",
		"# Networks",
		networkName("facebook") + "|" + BridgeIcon("facebook"),
		networkName("whatsapp") + "|" + BridgeIcon("whatsapp"),
	}
	if got := switcherRows(p); !slices.Equal(got, want) {
		t.Fatalf("rows:\n%v\nwant:\n%v", got, want)
	}
	if p.rows[p.selected].item.title != "All" {
		t.Errorf("selected %q, want the active profile, All", p.rows[p.selected].item.title)
	}

	// Enter on WhatsApp: the profile switches and is saved, the scroll resets, only Peter is left in Ctrl+k.
	main.roomList.scrollOffset = 5
	for i, r := range p.rows {
		if r.item != nil && r.item.title == networkName("whatsapp") {
			p.selected = i
		}
	}
	p.rows[p.selected].item.run()
	if main.config.Preferences.Profile != "network:whatsapp" || main.roomList.scrollOffset != 0 {
		t.Errorf("after Enter: profile %q, scroll %d", main.config.Preferences.Profile, main.roomList.scrollOffset)
	}
	if got := switcherNames(NewFuzzySearchModal(main, 42, 12)); !slices.Equal(got, []string{"Peter"}) {
		t.Errorf("Ctrl+k after switching: %v", got)
	}
	if data, err := os.ReadFile(filepath.Join(main.config.Dir, "terminal.yaml")); err != nil || !strings.Contains(string(data), "network:whatsapp") {
		t.Errorf("saved terminal.yaml: %s (%v)", data, err)
	}

	// Opened again: WhatsApp is now the one marked and selected, and Ctrl+p names it.
	p = NewProfileSwitcher(main)
	if sel := p.rows[p.selected].item; sel.title != networkName("whatsapp") || !strings.HasPrefix(sel.detail, "current") {
		t.Errorf("reopened: selected %+v", sel)
	}
	if !slices.ContainsFunc((&CommandPalette{parent: main}).commandItems(), func(i *paletteItem) bool {
		return i.title == "Profile: "+networkName("whatsapp")
	}) {
		t.Error("Ctrl+p should list the active profile")
	}
}

// Ctrl+o opens the switcher.
func TestCtrlOOpensProfileSwitcher(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t)
	main.config.LoadKeybindings()
	main.OnKeyEvent(tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl))
	if p, ok := main.modal.(*CommandPalette); !ok || p.title != " \uf0b0 Profiles " {
		t.Errorf("modal after Ctrl+o: %T", main.modal)
	}
}

// drawList draws the chat list on a 30×8 screen and returns its rows.
func drawList(main *MainView) []string {
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(30, 8)
	main.roomList.Draw(sim)
	return screenText(sim, 30, 8)
}

// With a profile active, the chat list names it on its first row (in panels, in the title) and clicks still land
// on the chat drawn there; with All nothing changes.
func TestChatListShowsProfile(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t) // "Peter" on WhatsApp, "Nadia" on Messenger
	main.config.Profiles = []config.Profile{{Name: "work", Networks: []string{"whatsapp"}}}
	main.config.Preferences.SidebarStyle = "compact"

	rows := drawList(main)
	if main.roomList.headerRows() != 0 || strings.Contains(strings.Join(rows, "\n"), "work") {
		t.Errorf("All: no profile row\n%s", strings.Join(rows, "\n"))
	}

	main.config.Preferences.Profile = "work"
	rows = drawList(main)
	if !strings.Contains(rows[0], profileIcon+" work") || !strings.Contains(rows[1], "Peter") {
		t.Errorf("profile row, then the chats:\n%s", strings.Join(rows, "\n"))
	}
	if _, ok := main.roomList.roomAt(0); ok {
		t.Error("the profile row isn't a chat")
	}
	if roomID, ok := main.roomList.roomAt(1); !ok || roomID != "!wa:x" {
		t.Errorf("row 1 is Peter's chat, got %q", roomID)
	}
	if _, ok := main.roomList.roomAt(2); ok {
		t.Error("below the last chat is no chat")
	}

	// Panels: the title names it, so there's still one header row.
	main.config.Preferences.EnablePanels = true
	rows = drawList(main)
	if !strings.Contains(rows[0], "Chats · work") || main.roomList.headerRows() != 1 {
		t.Errorf("panels title:\n%s", strings.Join(rows, "\n"))
	}
	if roomID, ok := main.roomList.roomAt(1); !ok || roomID != "!wa:x" {
		t.Errorf("panels: row 1 is Peter's chat, got %q", roomID)
	}
}

// Ctrl+k names the profile; Ctrl+o in it searches every chat this time, and again goes back; typing is kept.
func TestSwitcherSearchesEverything(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t)
	main.config.LoadKeybindings()
	main.config.Profiles = []config.Profile{{Name: "work", Networks: []string{"whatsapp"}}}
	main.config.Preferences.Profile = "work"
	ctrlO := tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl)

	fs := NewFuzzySearchModal(main, 60, 12)
	if !slices.Equal(switcherNames(fs), []string{"Peter"}) || !strings.Contains(fs.frame.title, "work") {
		t.Fatalf("profile: %v, title %q", switcherNames(fs), fs.frame.title)
	}
	fs.search.SetText("a") // matches Nadia, not Peter
	fs.OnKeyEvent(ctrlO)
	if !slices.Equal(switcherNames(fs), []string{"Nadia"}) || !strings.Contains(fs.frame.title, "All chats") {
		t.Errorf("everything, typing kept: %v, title %q", switcherNames(fs), fs.frame.title)
	}
	fs.OnKeyEvent(ctrlO)
	if len(switcherNames(fs)) != 0 || strings.Contains(fs.frame.title, "All chats") {
		t.Errorf("back to the profile: %v, title %q", switcherNames(fs), fs.frame.title)
	}
	if main.config.Preferences.Profile != "work" {
		t.Error("widening one search doesn't change the profile")
	}

	// No profile: the plain title, and Ctrl+o changes nothing.
	main.config.Preferences.Profile = ""
	fs = NewFuzzySearchModal(main, 60, 12)
	fs.OnKeyEvent(ctrlO)
	if fs.everything || fs.frame.title != " \uf086 Chats " || len(switcherNames(fs)) != 2 {
		t.Errorf("All: title %q, %v", fs.frame.title, switcherNames(fs))
	}
}

// editorMain is a main view whose profiles are written to a temporary tuimessenger.yaml.
func editorMain(t *testing.T, yaml string) (*MainView, string) {
	t.Helper()
	resetLoggedOut(t)
	_, _, _ = fakeToasts(t)
	main := networksMain(t)
	main.config.Dir = t.TempDir()
	main.config.LoadKeybindings()
	path := filepath.Join(t.TempDir(), "tuimessenger.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	old := profileFile
	profileFile = func() string { return path }
	t.Cleanup(func() { profileFile = old })
	return main, path
}

func typeKeys(e *ProfileEditor, keys ...any) {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			for _, r := range k {
				e.OnKeyEvent(tcell.NewEventKey(tcell.KeyRune, r, 0))
			}
		case tcell.Key:
			e.OnKeyEvent(tcell.NewEventKey(k, 0, 0))
		}
	}
}

// A new profile: type its name, tick networks with Space, Enter writes it into tuimessenger.yaml (comments kept)
// and switches to it.
func TestProfileEditorCreates(t *testing.T) {
	main, path := editorMain(t, "# mine\ntheme: tokyonight\n")
	e := NewProfileEditor(main, nil)
	main.ShowModal(e)

	typeKeys(e, tcell.KeyEnter)
	if e.err != "Give it a name" {
		t.Errorf("no name: %q", e.err)
	}
	typeKeys(e, "family", tcell.KeyEnter)
	if !strings.Contains(e.err, "Tick at least one") {
		t.Errorf("no network: %q", e.err)
	}
	// The cursor starts on the first network (WhatsApp); Space ticks it, Down + Space ticks Telegram.
	typeKeys(e, " ", tcell.KeyDown, " ", tcell.KeyEnter)
	if e.err != "" || main.modal != nil {
		t.Fatalf("saving: err %q, modal %T", e.err, main.modal)
	}
	p := main.config.FindProfile("family")
	if p == nil || !slices.Equal(p.Networks, []string{"whatsapp", "telegram"}) || main.config.Preferences.Profile != "family" {
		t.Errorf("in memory: %+v, active %q", p, main.config.Preferences.Profile)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); !strings.Contains(got, "# mine") || !strings.Contains(got, "networks: [whatsapp, telegram]") {
		t.Errorf("tuimessenger.yaml:\n%s", got)
	}
	// What was written reads back as the same profile.
	uf, problems := config.ParseUserFile(data, t.TempDir())
	if len(problems) > 0 || len(uf.Profiles) != 1 || uf.Profiles[0].Name != "family" {
		t.Errorf("parsed back: %+v %v", uf.Profiles, problems)
	}
}

// Names are checked before saving.
func TestProfileNameProblem(t *testing.T) {
	cfg := &config.Config{Profiles: []config.Profile{{Name: "work", Networks: []string{"slack"}}}}
	for name, want := range map[string]string{
		"":     "Give it a name",
		"All":  "built in",
		"a b":  "No spaces",
		"x:y":  "No spaces",
		"work": "already a profile",
		"play": "",
	} {
		if got := profileNameProblem(cfg, name, ""); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := profileNameProblem(cfg, "work", "work"); got != "" {
		t.Errorf("keeping its own name while editing: %q", got)
	}
}

// Editing renames in place (comments kept) and the active profile follows; deleting the active one shows All.
func TestProfileEditAndDelete(t *testing.T) {
	main, path := editorMain(t, "profiles:\n  # day job\n  work: {networks: [slack]}\n  family: {networks: [whatsapp]}\n")
	main.config.Profiles = []config.Profile{{Name: "work", Networks: []string{"slack"}}, {Name: "family", Networks: []string{"whatsapp"}}}
	main.config.Preferences.Profile = "work"

	// Ctrl+e in the switcher, on work, opens it in the editor; on All nothing happens.
	sw := NewProfileSwitcher(main)
	main.ShowModal(sw)
	for i, r := range sw.rows {
		if r.item != nil && r.item.title == "All" {
			sw.selected = i
		}
	}
	sw.OnKeyEvent(tcell.NewEventKey(tcell.KeyCtrlE, 0, tcell.ModCtrl))
	if main.modal != sw {
		t.Errorf("Ctrl+e on All: %T", main.modal)
	}
	for i, r := range sw.rows {
		if r.item != nil && r.item.title == "work" {
			sw.selected = i
		}
	}
	sw.OnKeyEvent(tcell.NewEventKey(tcell.KeyCtrlE, 0, tcell.ModCtrl))
	e, ok := main.modal.(*ProfileEditor)
	if !ok || string(e.name) != "work" || !e.chosen["slack"] {
		t.Fatalf("Ctrl+e on work: %T %+v", main.modal, e)
	}

	// Rename to office: Backspace ×4, type; the active profile follows; the file keeps place and comment.
	typeKeys(e, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2, "office", tcell.KeyEnter)
	if e.err != "" || main.config.FindProfile("work") != nil || main.config.Profiles[0].Name != "office" || main.config.Preferences.Profile != "office" {
		t.Fatalf("renamed: err %q, profiles %+v, active %q", e.err, main.config.Profiles, main.config.Preferences.Profile)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); !strings.Contains(got, "# day job") || strings.Contains(got, "work:") || strings.Index(got, "office") > strings.Index(got, "family") {
		t.Errorf("file after rename:\n%s", got)
	}

	if err := main.deleteProfile("office"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if main.config.FindProfile("office") != nil || main.config.Preferences.Profile != "all" || strings.Contains(string(data), "office") {
		t.Errorf("deleted the active one: profiles %+v, active %q, file:\n%s", main.config.Profiles, main.config.Preferences.Profile, data)
	}
}

// The name row shows what you typed as is; only a name too long for the row loses its start, marked with "…".
func TestProfileEditorNameRow(t *testing.T) {
	if got := fitNameLeft("work▏", 20); got != "work▏" {
		t.Errorf("short name: %q", got)
	}
	if got := fitNameLeft("abcdefghij▏", 6); got != "…ghij▏" || runewidth.StringWidth(got) != 6 {
		t.Errorf("long name: %q", got)
	}
	main, _ := editorMain(t, "")
	e := NewProfileEditor(main, nil)
	typeKeys(e, "work")
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(60, 20)
	e.Draw(sim)
	screen := strings.Join(screenText(sim, 60, 20), "\n")
	if !strings.Contains(screen, "Name  work▏") || strings.Contains(screen, "…work") {
		t.Errorf("name row:\n%s", screen)
	}
}

// A profile with mute_others mutes notifications from other networks' chats (and chats with no network), not its
// own; profiles without it, All and network profiles never mute.
func TestMutedByProfile(t *testing.T) {
	main := networksMain(t)
	main.config.Profiles = []config.Profile{
		{Name: "work", Networks: []string{"slack"}, MuteOthers: true},
		{Name: "play", Networks: []string{"whatsapp"}},
	}
	for _, tc := range []struct {
		profile, bridge string
		muted           bool
	}{
		{"work", "slack", false},   // its own network still pings
		{"work", "whatsapp", true}, // others don't
		{"work", "", true},         // bots, notes: outside it too
		{"play", "slack", false},   // no mute_others
		{"all", "slack", false},
		{"", "whatsapp", false},
		{"network:slack", "whatsapp", false}, // network profiles can't mute
		{"gone", "whatsapp", false},          // not defined: never mute
	} {
		main.config.Preferences.Profile = tc.profile
		if got := main.mutedByProfile(tc.bridge); got != tc.muted {
			t.Errorf("profile %q, %q chat: muted %v, want %v", tc.profile, tc.bridge, got, tc.muted)
		}
	}
}

// The editor's "Mute others" row: reached with Down after the networks, toggled with Space or a click, saved as
// mute_others: true (and removed again when unticked, as false is the default).
func TestProfileEditorMuteOthers(t *testing.T) {
	main, path := editorMain(t, "profiles:\n  work: {networks: [slack]}\n")
	main.config.Profiles = []config.Profile{{Name: "work", Networks: []string{"slack"}}}
	e := NewProfileEditor(main, main.config.FindProfile("work"))
	main.ShowModal(e)

	// Up from the first network wraps to the mute row; Space ticks it.
	typeKeys(e, tcell.KeyUp, " ")
	if e.cursor != muteRow || !e.mute {
		t.Fatalf("cursor %d (mute row %d), mute %v", e.cursor, muteRow, e.mute)
	}
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(60, 24)
	e.Draw(sim)
	rows := screenText(sim, 60, 24)
	muteY := -1
	for y, r := range rows {
		if strings.Contains(r, "[x] Mute others") {
			muteY = y
		}
	}
	if muteY < 0 {
		t.Fatalf("no ticked mute row:\n%s", strings.Join(rows, "\n"))
	}
	if e.rowAt(muteY) != muteRow || e.rowAt(muteY-1) != -1 {
		t.Errorf("clicks: row %d → %d, the blank row above → %d", muteY, e.rowAt(muteY), e.rowAt(muteY-1))
	}

	typeKeys(e, tcell.KeyEnter)
	data, _ := os.ReadFile(path)
	if p := main.config.FindProfile("work"); p == nil || !p.MuteOthers || !strings.Contains(string(data), "mute_others: true") {
		t.Fatalf("saved: %+v\n%s", p, data)
	}

	// Edit again: it opens ticked; untick (Up, Space) and save: the line goes.
	e = NewProfileEditor(main, main.config.FindProfile("work"))
	main.ShowModal(e)
	if !e.mute {
		t.Error("an existing mute_others opens ticked")
	}
	typeKeys(e, tcell.KeyUp, " ", tcell.KeyEnter)
	data, _ = os.ReadFile(path)
	if p := main.config.FindProfile("work"); p.MuteOthers || strings.Contains(string(data), "mute_others") || !strings.Contains(string(data), "slack") {
		t.Errorf("unticked: %+v\n%s", p, data)
	}
}

// A profile that mutes the others says so: 🔕 after its name in the chat list and in the switcher.
func TestMutedProfileShowsBell(t *testing.T) {
	resetLoggedOut(t)
	main := networksMain(t)
	main.config.Profiles = []config.Profile{
		{Name: "work", Networks: []string{"whatsapp"}, MuteOthers: true},
		{Name: "play", Networks: []string{"whatsapp"}},
	}
	main.config.Preferences.Profile = "work"
	if rows := drawList(main); !strings.Contains(rows[0], "work "+mutedIcon) {
		t.Errorf("chat list: %q", rows[0])
	}
	if got := switcherRows(NewProfileSwitcher(main)); !slices.Contains(got, "work|current "+BridgeIcon("whatsapp")+" "+mutedIcon) ||
		!slices.Contains(got, "play|"+BridgeIcon("whatsapp")) {
		t.Errorf("switcher: %v", got)
	}
	main.config.Preferences.Profile = "play"
	if rows := drawList(main); strings.Contains(rows[0], mutedIcon) {
		t.Errorf("play doesn't mute: %q", rows[0])
	}
}

// Every row of the editor fits its panel: nothing is cut off on a normal screen, and a narrow one ends rows with "…".
func TestProfileEditorFits(t *testing.T) {
	main, _ := editorMain(t, "")
	e := NewProfileEditor(main, nil)
	draw := func(w int) string {
		sim := tcell.NewSimulationScreen("")
		_ = sim.Init()
		sim.SetSize(w, 24)
		e.Draw(sim)
		return strings.Join(screenText(sim, w, 24), "\n")
	}
	screen := draw(100)
	for _, want := range []string{"Mute others  only these networks notify", "type a name  space tick  ⏎ save  esc cancel"} {
		if !strings.Contains(screen, want) {
			t.Errorf("cut off: %q\n%s", want, screen)
		}
	}
	if narrow := draw(36); !strings.Contains(narrow, "…") {
		t.Errorf("a narrow screen should mark cut rows:\n%s", narrow)
	}
}
