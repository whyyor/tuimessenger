package tui

import (
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
)

// profileIcon marks profiles: the switcher's title, the chat list's profile row, Ctrl+k's title.
const profileIcon = "\uf0b0"

// mutedIcon (nf-md-bell_off, as on muted chats) follows a profile that mutes the others.
const mutedIcon = "\U000f009b"

// NewProfileSwitcher is Ctrl+o: pick which chats are listed. Your profiles, then one per logged-in network.
func NewProfileSwitcher(view *MainView) *CommandPalette {
	p := &CommandPalette{parent: view, grouped: true, title: " " + profileIcon + " Profiles ",
		hint: "⏎ switch  ^e edit  ^d delete  esc cancel"}
	yours := map[*paletteItem]string{} // items of profiles from tuimessenger.yaml → their name (editable)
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
		if p := view.config.FindProfile(profile.ID); p != nil && p.MuteOthers && !profile.IsNetwork {
			detail = strings.TrimSpace(detail + " " + mutedIcon)
		}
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
		if !profile.IsNetwork && profile.ID != "all" {
			yours[item] = profile.ID
		}
		p.items = append(p.items, item)
		if profile.ID == lastOwnProfile(view.config) {
			p.items = append(p.items, newProfileItem(view))
		}
	}
	if len(view.config.Profiles) == 0 {
		// No profiles of your own yet: "New profile" right after All.
		p.items = slices.Insert(p.items, 1, newProfileItem(view))
	}
	// Ctrl+e edits and Ctrl+d deletes the selected profile, if it's one of yours.
	p.keyHook = func(event mauview.KeyEvent) bool {
		if event.Key() != tcell.KeyCtrlE && event.Key() != tcell.KeyCtrlD || p.selected >= len(p.rows) {
			return false
		}
		name, ok := yours[p.rows[p.selected].item]
		if !ok {
			return true // All and network profiles can't be edited
		}
		view.HideModal()
		if event.Key() == tcell.KeyCtrlE {
			view.ShowModal(NewProfileEditor(view, view.config.FindProfile(name)))
		} else {
			go view.confirmDeleteProfile(name)
		}
		return true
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

// newProfileItem opens the editor for a new profile.
func newProfileItem(view *MainView) *paletteItem {
	return &paletteItem{group: "Profiles", title: "+ New profile", detail: "name it, tick networks",
		run: func() { view.ShowModal(NewProfileEditor(view, nil)) }}
}

// lastOwnProfile is the last profile from tuimessenger.yaml, after which "New profile" is listed.
func lastOwnProfile(cfg *config.Config) string {
	if len(cfg.Profiles) == 0 {
		return ""
	}
	return cfg.Profiles[len(cfg.Profiles)-1].Name
}

// confirmDeleteProfile asks, then removes the profile from tuimessenger.yaml. Confirm blocks: run it in a goroutine.
func (view *MainView) confirmDeleteProfile(name string) {
	defer debug.Recover()
	if !view.Confirm("Delete profile?", []string{"Delete the profile " + name + "?", "Its chats stay; only the filter goes."}, "Delete") {
		return
	}
	if err := view.deleteProfile(name); err != nil {
		toasts.Show(toastError, "Couldn't delete "+name+": "+err.Error())
	} else {
		toasts.Show(toastSuccess, "Deleted profile "+name)
	}
	view.parent.Render()
}

// switchProfile makes id the active profile and saves it like any Ctrl+p change.
func (view *MainView) switchProfile(id, title string) {
	view.config.Preferences.Profile = id
	pinnedNote("profile")
	view.config.Save()
	view.roomList.scrollOffset = 0
	toasts.Show(toastSuccess, "Profile: "+title)
}
