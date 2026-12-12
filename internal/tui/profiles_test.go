package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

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
