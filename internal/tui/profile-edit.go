package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	backendconfig "github.com/whyyor/tuimessenger/internal/config"
	"github.com/whyyor/tuimessenger/internal/tui/config"
)

// profileFile is where profiles are written: tuimessenger.yaml, or the file it links to (a link into your
// dotfiles stays a link).
var profileFile = func() string {
	path := config.UserFilePath()
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// profileNameProblem says what's wrong with a new name for the profile now called old ("" for a new one).
func profileNameProblem(cfg *config.Config, name, old string) string {
	switch {
	case name == "":
		return "Give it a name"
	case strings.EqualFold(name, "all"):
		return `"all" is built in; pick another name`
	case strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == ':' || r == '#' }):
		return "No spaces, : or # in the name"
	case name != old && cfg.FindProfile(name) != nil:
		return fmt.Sprintf("There's already a profile called %s", name)
	}
	return ""
}

// saveProfile writes a profile into tuimessenger.yaml (renaming it from old, "" for a new one) and updates the
// config to match; renaming the active profile keeps it active.
func (view *MainView) saveProfile(old string, profile config.Profile) error {
	name, path := profile.Name, profileFile()
	if old != "" && old != name {
		if err := backendconfig.RenameKey(path, []string{"profiles", old}, name); err != nil {
			return err
		}
	}
	if err := backendconfig.SetStringsAt(path, []string{"profiles", name, "networks"}, profile.Networks); err != nil {
		return err
	}
	// false is the default: written only when on, so the file stays as you'd write it by hand.
	muteKey := []string{"profiles", name, "mute_others"}
	var err error
	if profile.MuteOthers {
		err = backendconfig.SetBoolAt(path, muteKey, true)
	} else {
		err = backendconfig.DeleteKey(path, muteKey)
	}
	if err != nil {
		return err
	}
	cfg := view.config
	profile.Networks = slices.Clone(profile.Networks)
	if i := slices.IndexFunc(cfg.Profiles, func(p config.Profile) bool { return old != "" && p.Name == old }); i >= 0 {
		cfg.Profiles[i] = profile // same place in the list, as in the file
	} else {
		cfg.Profiles = append(cfg.Profiles, profile)
	}
	if old != "" && old != name && cfg.Preferences.Profile == old {
		view.switchProfile(name, name)
	}
	return nil
}

// deleteProfile removes a profile from tuimessenger.yaml and the config; if it was active, All is shown.
func (view *MainView) deleteProfile(name string) error {
	if err := backendconfig.DeleteKey(profileFile(), []string{"profiles", name}); err != nil {
		return err
	}
	cfg := view.config
	cfg.Profiles = slices.DeleteFunc(cfg.Profiles, func(p config.Profile) bool { return p.Name == name })
	if cfg.Preferences.Profile == name {
		view.switchProfile("all", "All")
	}
	return nil
}
