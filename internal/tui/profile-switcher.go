package tui

import "strings"

// profileIcon marks profiles: the switcher's title, the chat list's profile row, Ctrl+k's title.
const profileIcon = "\uf0b0"

// NewProfileSwitcher is Ctrl+o: pick which chats are listed. Your profiles, then one per logged-in network.
func NewProfileSwitcher(view *MainView) *CommandPalette {
	p := &CommandPalette{parent: view, grouped: true, title: " " + profileIcon + " Profiles ", hint: "⏎ switch  esc cancel"}
	active := view.config.Preferences.Profile
	if active == "" {
		active = "all"
	}
	var current *paletteItem
	for _, profile := range switcherProfiles(view.config) {
		group := "Profiles"
		if profile.IsNetwork {
			group = "Networks"
		}
		var icons []string
		for _, n := range profile.Networks {
			icons = append(icons, BridgeIcon(n))
		}
		detail := strings.Join(icons, " ")
		if profile.ID == active {
			detail = strings.TrimSpace("current " + detail)
		}
		item := &paletteItem{
			group:  group,
			title:  profile.Title,
			detail: detail,
			run:    func() { view.switchProfile(profile.ID, profile.Title) },
		}
		if profile.ID == active {
			current = item
		}
		p.items = append(p.items, item)
	}
	p.refilter()
	for i, row := range p.rows {
		if row.item != nil && row.item == current {
			p.selected = i
		}
	}
	return p
}

// activeProfileTitle names the active profile for Ctrl+p ("All", "work", "WhatsApp").
func activeProfileTitle(view *MainView) string {
	active := view.config.Preferences.Profile
	for _, profile := range switcherProfiles(view.config) {
		if profile.ID == active {
			return profile.Title
		}
	}
	return "All" // "", or a profile that isn't listed (anymore): every chat shows
}

// switchProfile makes id the active profile and saves it like any Ctrl+p change.
func (view *MainView) switchProfile(id, title string) {
	view.config.Preferences.Profile = id
	pinnedNote("profile")
	view.config.Save()
	view.roomList.scrollOffset = 0
	toasts.Show(toastSuccess, "Profile: "+title)
}
