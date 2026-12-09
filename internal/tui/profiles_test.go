package tui

import (
	"slices"
	"testing"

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
