//go:build windows

package termapp

import (
	"errors"

	"github.com/gdamore/tcell/v2"
)

// openDevTty fails on Windows: there's no /dev/tty, and tcell's console driver reads keys with their modifiers
// already (Shift+Enter arrives as Shift+Enter), so there's nothing to translate.
func openDevTty() (tcell.Tty, error) {
	return nil, errors.New("no /dev/tty on Windows")
}
