//go:build unix

package termapp

import "github.com/gdamore/tcell/v2"

// openDevTty opens /dev/tty, so key reports can be translated before tcell parses them.
func openDevTty() (tcell.Tty, error) {
	return tcell.NewDevTty()
}
