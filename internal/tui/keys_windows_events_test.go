package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/tui/config"
)

// windowsKey is the event tcell's Windows driver sends for a key: one with a character arrives as that character,
// control characters like Escape (27) included.
func windowsKey(kb config.Keybind) *tcell.EventKey {
	switch {
	case kb.Key == tcell.KeyRune:
		return tcell.NewEventKey(tcell.KeyRune, kb.Ch, kb.Mod)
	case kb.Key > tcell.KeyNUL && kb.Key < ' ':
		return tcell.NewEventKey(tcell.KeyRune, rune(kb.Key), kb.Mod)
	}
	return tcell.NewEventKey(kb.Key, 0, kb.Mod)
}

// Every default key does its action on Windows too: Escape did nothing in chats, visual mode and some pop-ups.
func TestDefaultKeysWithWindowsEvents(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.LoadKeybindings()
	tables := map[string]map[config.Keybind]string{
		"main": cfg.Keybindings.Main, "room": cfg.Keybindings.Room, "visual": cfg.Keybindings.Visual, "modal": cfg.Keybindings.Modal,
	}
	for name, table := range tables {
		if len(table) == 0 {
			t.Errorf("no %s keys", name)
		}
		for kb, action := range table {
			if got := table[keyOf(windowsKey(kb))]; got != action {
				t.Errorf("%s: the key for %s (%+v) does %q on Windows", name, action, kb, got)
			}
		}
	}
	// Mac and Linux send Escape without a character.
	if got := cfg.Keybindings.Room[keyOf(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))]; got != "clear" {
		t.Errorf("Escape elsewhere does %q", got)
	}
}
