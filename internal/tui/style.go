package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/gdamore/tcell/v2"

	backendconfig "github.com/whyyor/tuimessenger/internal/config"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
	"github.com/whyyor/tuimessenger/internal/tui/messages/html"
	"github.com/whyyor/tuimessenger/internal/tui/themes"
)

// styleFileName is tuimessenger.yaml, your settings file (see config.UserFilePath); an older copy next to
// terminal.yaml still works, and the one in ~/.config wins over it.
const styleFileName = config.UserFileName

// ColorBackground and ColorText replace the terminal's own background and text everywhere the UI uses them; the
// tuimessenger theme leaves them to the terminal (ColorDefault).
var ColorBackground, ColorText = tcell.ColorDefault, tcell.ColorDefault

// colorTargets are the variables each colour key sets.
func colorTargets() map[string][]*tcell.Color {
	return map[string][]*tcell.Color{
		"background":             {&ColorBackground, &messages.ImageBackground},
		"text":                   {&ColorText},
		"accent":                 {&ColorComposerBar},
		"selection":              {&messages.SelectionBackground, &ColorHighlight},
		"selection_text":         {&messages.SelectionForeground, &ColorOnHighlight},
		"sidebar_selection":      {&ColorSelectionBackground},
		"sidebar_selection_text": {&ColorSelectionText},
		"panel":                  {&ColorPanel},
		"pane_background":        {&ColorPane},
		"message_background":     {&ColorMessage},
		"own_message_background": {&ColorOwnMessage},
		"selection_bar":          {&ColorBarBackground},
		"border":                 {&ColorBorder},
		"dim_text":               {&ColorStatusText, &html.DimColor},
		"tick":                   {&ColorTick},
		"tick_read":              {&ColorReadTick},
		"bar_text":               {&ColorBarText},
		"switcher_pill":          {&ColorTitlePill},
		"switcher_pill_text":     {&ColorOnTitlePill},
		"palette_pill":           {&ColorPalettePill},
		"palette_accent":         {&ColorPaletteAccent},
		"palette_pill_text":      {&ColorOnPalettePill},
		"toast_success":          {&ColorMonokaiGreen},
		"toast_info":             {&ColorMonokaiPurple},
		"toast_warning":          {&ColorMonokaiYellow},
		"toast_error":            {&ColorMonokaiRed},
		"unread_badge":           {&ColorUnreadBadge},
		"unread_mention":         {&ColorUnreadHighlight},
		"pill_yellow":            {&ColorPillYellow},
		"pill_pink":              {&ColorPillPink},
		"pill_green":             {&ColorPillGreen},
		"pill_blue":              {&ColorPillBlue, &html.LinkColor},
		"pill_violet":            {&ColorPillViolet},
		"pill_text":              {&ColorOnPill},
		"code_background":        {&html.CodeBackground},
		"inline_code":            {&html.InlineCodeText},
	}
}

// builtinColors are the tuimessenger theme's colours: the variables' values before any theme or file changed them.
var builtinColors = func() map[string]tcell.Color {
	out := map[string]tcell.Color{}
	for key, targets := range colorTargets() {
		out[key] = *targets[0]
	}
	return out
}()

// pinnedPrefs are the preference keys tuimessenger.yaml sets ("theme" too when it sets the theme); pinnedFiles is
// the file that set each (the last one read wins), where a Ctrl+p change of that key is written back.
var (
	pinnedPrefs = map[string]bool{}
	pinnedFiles = map[string]string{}
	// styleConfig is the config the file was applied to, so a Ctrl+p change can be read back from it.
	styleConfig *config.Config
)

// userColors are tuimessenger.yaml's colours, kept so a theme change re-applies them on top.
var userColors = map[string]string{}

// currentTheme is the theme on screen, and the mode it uses.
var currentTheme, currentThemeMode = themes.Default, themes.Dark

// applyColors sets every colour: the built-in ones, then the theme's, then yours, then the ones that follow another
// colour unless the theme or you set them. It starts from scratch, so switching themes leaves nothing behind.
func applyColors(theme themes.Colors, yours map[string]string) {
	targets := colorTargets()
	set := map[string]tcell.Color{}
	apply := func(values map[string]string) {
		for key, raw := range values {
			if color, err := config.ParseColor(raw); err == nil && targets[key] != nil {
				set[key] = color
			}
		}
	}
	apply(theme)
	apply(yours)
	for key, color := range builtinColors {
		value, ok := set[key]
		if !ok {
			value = color
		}
		for _, target := range targets[key] {
			*target = value
		}
	}
	for _, c := range config.ColorOptions {
		if _, ok := set[c.Key]; ok || c.Follows == "" {
			continue
		}
		if parent, ok := set[c.Follows]; ok {
			set[c.Key] = parent
			for _, target := range targets[c.Key] {
				*target = parent
			}
		}
	}
	deriveSurfaces(set)
	rebuildToastColors()
}

// surfaceShares are the panel and message colours a theme with a solid background gets unless it or you set them:
// how far each lies from the background toward the text (or the accent), in percent.
var surfaceShares = []struct {
	key    string
	target *tcell.Color
	share  int
	accent bool
}{
	{"pane_background", &ColorPane, 5, false},
	{"message_background", &ColorMessage, 11, false},
	{"own_message_background", &ColorOwnMessage, 18, true},
}

// deriveSurfaces fits the panels and message cards to the theme's background; with the terminal's own background
// (the tuimessenger theme) they keep their built-in colours.
func deriveSurfaces(set map[string]tcell.Color) {
	if !ColorBackground.Valid() {
		return
	}
	text := ColorText
	if !text.Valid() {
		text = tcell.ColorWhite
		if luminance(ColorBackground) > 0.5 {
			text = tcell.ColorBlack
		}
	}
	for _, s := range surfaceShares {
		if _, ok := set[s.key]; ok {
			continue
		}
		toward := text
		if s.accent {
			toward = ColorComposerBar
		}
		*s.target = mixColor(ColorBackground, toward, s.share)
	}
}

// mixColor is a share percent of the way from a to b.
func mixColor(a, b tcell.Color, share int) tcell.Color {
	ar, ag, ab := a.TrueColor().RGB()
	br, bg, bb := b.TrueColor().RGB()
	mix := func(x, y int32) int32 { return x + (y-x)*int32(share)/100 }
	return tcell.NewRGBColor(mix(ar, br), mix(ag, bg), mix(ab, bb))
}

// luminance is a colour's brightness, 0 (black) to 1 (white).
func luminance(c tcell.Color) float64 {
	r, g, b := c.TrueColor().RGB()
	return (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)) / 255
}

// setTheme loads a theme and puts it on screen with your colours on top.
func setTheme(name string, mode themes.Mode) error {
	colors, err := themes.Load(name, mode, config.ThemesDir())
	if err != nil {
		return err
	}
	applyColors(colors, userColors)
	currentTheme, currentThemeMode = name, mode
	return nil
}

// applyStyleFile reads tuimessenger.yaml (the one next to terminal.yaml, then ~/.config's, which wins), writes the
// commented template when there's neither, and applies theme, colours, preferences and keys. It returns the
// problems found (shown as a toast once the UI is up).
func applyStyleFile(cfg *config.Config) []string {
	styleConfig = cfg
	cfg.Profiles = nil
	legacy := filepath.Join(cfg.Dir, styleFileName)
	paths := []string{legacy, config.UserFilePath()}
	found := false
	var problems []string
	theme, mode := cfg.Theme, cfg.ThemeMode
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			problems = append(problems, shortPath(path)+": "+err.Error())
			continue
		}
		found = true
		uf, fileProblems := config.ParseUserFile(data, config.ThemesDir())
		fileProblems = append(fileProblems, cfg.ApplyPreferences(uf)...)
		for _, p := range fileProblems {
			problems = append(problems, shortPath(path)+": "+p)
		}
		cfg.ApplyKeybindings(uf.Keybindings)
		for key := range uf.Preferences {
			pinnedPrefs[key], pinnedFiles[key] = true, path
		}
		for key, value := range uf.Colors {
			userColors[key] = value
		}
		if uf.Set["profiles"] {
			cfg.Profiles = uf.Profiles
		}
		if uf.Set["theme"] {
			theme = uf.Theme
			pinnedPrefs["theme"], pinnedFiles["theme"] = true, path
		}
		if uf.Set["theme_mode"] {
			mode = uf.ThemeMode
			pinnedPrefs["theme_mode"], pinnedFiles["theme_mode"] = true, path
		}
	}
	switch active := cfg.Preferences.Profile; {
	case active == "" || active == "all":
		// every chat
	case strings.HasPrefix(active, "network:"):
		// generated from logged-in networks; checked once the backend answers (step 4)
	case cfg.FindProfile(active) == nil:
		problems = append(problems, fmt.Sprintf("profile %q doesn't exist anymore; showing all chats", active))
		cfg.Preferences.Profile = ""
	}
	if !found {
		_ = config.WriteTemplate(config.UserFilePath())
	}
	if theme == "" {
		theme = themes.Default
	}
	if err := setTheme(theme, themeMode(mode)); err != nil {
		problems = append(problems, err.Error())
		_ = setTheme(themes.Default, themeMode(mode))
	}
	return problems
}

func themeMode(mode string) themes.Mode {
	if mode == string(themes.Light) {
		return themes.Light
	}
	return themes.Dark
}

// shortPath writes a path under your home folder as ~/….
func shortPath(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func rebuildToastColors() {
	toastColors[toastInfo] = ColorMonokaiPurple
	toastColors[toastSuccess] = ColorMonokaiGreen
	toastColors[toastWarning] = ColorMonokaiYellow
	toastColors[toastError] = ColorMonokaiRed
}

// pinnedNote is called after a Ctrl+p change: when tuimessenger.yaml sets that key, the new value is written there
// too (that one line, comments kept), so the file doesn't undo the change at the next start. Keys the file doesn't
// set are only saved in terminal.yaml, as before.
func pinnedNote(key string) {
	path := pinnedFiles[key]
	if path == "" || styleConfig == nil {
		return
	}
	section, value, ok := "preferences", any(nil), false
	switch key {
	case "theme":
		section, value, ok = "", styleConfig.Theme, true
	case "theme_mode":
		section, value, ok = "", styleConfig.ThemeMode, true
	default:
		value, ok = preferenceValue(styleConfig.Preferences, key)
	}
	if !ok {
		return
	}
	// A link into your dotfiles stays a link: write the file it points to.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	var err error
	switch v := value.(type) {
	case bool:
		err = backendconfig.SetBool(path, section, key, v)
	case string:
		err = backendconfig.SetString(path, section, key, v)
	case int:
		err = backendconfig.SetInt(path, section, key, v)
	}
	if err != nil {
		toasts.Show(toastWarning, "Changed until restart: couldn't update "+styleFileName+" ("+err.Error()+")")
	}
}

// preferenceValue is a preference by its tuimessenger.yaml key, as the file spells it: an empty string is the
// option's readable default ("" → "relative").
func preferenceValue(prefs config.UserPreferences, key string) (any, bool) {
	v, t := reflect.ValueOf(prefs), reflect.TypeOf(prefs)
	for i := range t.NumField() {
		f := t.Field(i)
		if strings.Split(f.Tag.Get("yaml"), ",")[0] != key {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Bool:
			return v.Field(i).Bool(), true
		case reflect.Int:
			return int(v.Field(i).Int()), true
		case reflect.String:
			if s := v.Field(i).String(); s != "" {
				return s, true
			}
			return f.Tag.Get("default"), f.Tag.Get("default") != ""
		}
	}
	return nil, false
}
