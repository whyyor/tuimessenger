package tui

import (
	"slices"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

const profileNameMax = 32

// ProfileEditor creates or edits a profile: type its name, tick its networks (Space), Enter saves it into
// tuimessenger.yaml.
type ProfileEditor struct {
	view   *MainView
	old    string // the profile's name before editing; "" for a new one
	name   []rune
	chosen map[string]bool
	mute   bool // mute_others: notifications only from the chosen networks
	cursor int  // the selected row: a network, or muteRow
	err    string
	frame  *panelFrame
	top    int // the panel's last drawn top row, for mouse clicks
}

// NewProfileEditor edits p, or makes a new profile when p is nil.
func NewProfileEditor(view *MainView, p *config.Profile) *ProfileEditor {
	e := &ProfileEditor{view: view, chosen: map[string]bool{}}
	title := " " + profileIcon + " New profile "
	if p != nil {
		e.old, e.name = p.Name, []rune(p.Name)
		for _, n := range p.Networks {
			e.chosen[n] = true
		}
		e.mute = p.MuteOthers
		title = " " + profileIcon + " Edit " + p.Name + " "
	}
	e.frame = &panelFrame{inner: &profileEditorBody{e}, title: title}
	return e
}

// editorWidth fits the longest row ("[ ] Mute others  only these networks notify") and the hint, with the panel's
// one-cell padding on each side.
const editorWidth = 52

// The rows the cursor moves over: one per network, then "Mute others" (drawn after a blank row).
var (
	muteRow    = len(config.KnownNetworks)
	editorRows = muteRow + 1
)

// Draw centres the panel: a name row, a gap, one row per network, a gap, the mute row, a gap and the hint or error.
func (e *ProfileEditor) Draw(screen mauview.Screen) {
	sw, sh := screen.Size()
	w, h := min(editorWidth, sw-2), min(len(config.KnownNetworks)+8, sh)
	e.top = max((sh-h)/2, 0)
	e.frame.Draw(&mauview.ProxyScreen{Parent: screen, OffsetX: max((sw-w)/2, 0), OffsetY: e.top, Width: max(w, 1), Height: max(h, 1)})
}

func (e *ProfileEditor) OnKeyEvent(event mauview.KeyEvent) bool {
	switch event.Key() {
	case tcell.KeyEscape:
		e.view.HideModal()
	case tcell.KeyEnter:
		e.save()
	case tcell.KeyUp, tcell.KeyBacktab:
		e.cursor = (e.cursor - 1 + editorRows) % editorRows
	case tcell.KeyDown, tcell.KeyTab:
		e.cursor = (e.cursor + 1) % editorRows
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(e.name) > 0 {
			e.name = e.name[:len(e.name)-1]
		}
	case tcell.KeyRune:
		if event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
			return true
		}
		if r := event.Rune(); r == ' ' {
			e.toggle(e.cursor)
		} else {
			e.typeRune(r)
		}
	}
	return true
}

func (e *ProfileEditor) typeRune(r rune) {
	if unicode.IsPrint(r) && !unicode.IsSpace(r) && len(e.name) < profileNameMax {
		e.name = append(e.name, r)
		e.err = ""
	}
}

func (e *ProfileEditor) OnPasteEvent(event mauview.PasteEvent) bool {
	for _, r := range event.Text() {
		e.typeRune(r)
	}
	return true
}

// toggle ticks or unticks a row: Space and clicks both come here, so they can't disagree.
func (e *ProfileEditor) toggle(row int) {
	if row == muteRow {
		e.mute = !e.mute
	} else {
		n := config.KnownNetworks[row]
		e.chosen[n] = !e.chosen[n]
	}
}

// OnMouseEvent: a click on a row ticks it.
func (e *ProfileEditor) OnMouseEvent(event mauview.MouseEvent) bool {
	if event.Buttons() == tcell.Button1 && !event.HasMotion() {
		_, y := event.Position()
		if row := e.rowAt(y); row >= 0 {
			e.cursor = row
			e.toggle(row)
		}
	}
	return true
}

// rowAt maps a screen row to an editor row (a network or muteRow), by where Draw put the panel; -1 if it isn't one.
func (e *ProfileEditor) rowAt(y int) int {
	row := y - e.top - 3 // the panel's title row, the name row, a gap
	switch {
	case row >= 0 && row < muteRow:
		return row
	case row == muteRow+1: // the blank row before it
		return muteRow
	}
	return -1
}

// chosenNetworks is the ticked networks, in the usual network order.
func (e *ProfileEditor) chosenNetworks() []string {
	return slices.DeleteFunc(slices.Clone(config.KnownNetworks), func(n string) bool { return !e.chosen[n] })
}

func (e *ProfileEditor) save() {
	e.err = ""
	name := string(e.name)
	if problem := profileNameProblem(e.view.config, name, e.old); problem != "" {
		e.err = problem
		return
	}
	networks := e.chosenNetworks()
	if len(networks) == 0 {
		e.err = "Tick at least one network (Space)"
		return
	}
	if err := e.view.saveProfile(e.old, config.Profile{Name: name, Networks: networks, MuteOthers: e.mute}); err != nil {
		e.err = "Couldn't save: " + err.Error()
		return
	}
	e.view.HideModal()
	if e.old == "" {
		e.view.switchProfile(name, name) // made to be used: switch to it right away
	} else {
		toasts.Show(toastSuccess, "Saved profile "+name)
	}
}

// profileEditorBody draws the editor's rows inside the panel.
type profileEditorBody struct{ e *ProfileEditor }

func (b *profileEditorBody) Draw(screen mauview.Screen) {
	e := b.e
	w, h := screen.Size()
	dim := tcell.StyleDefault.Foreground(ColorStatusText)
	widget.WriteLine(screen, mauview.AlignLeft, "Name", 1, 0, 5, dim)
	widget.WriteLine(screen, mauview.AlignLeft, fitNameLeft(string(e.name)+"▏", w-8), 7, 0, w-8, tcell.StyleDefault.Bold(true))
	for i, n := range config.KnownNetworks {
		y := 2 + i
		style := tcell.StyleDefault
		if networkLoggedOut(n) {
			style = dim
		}
		if i == e.cursor {
			style = style.Background(ColorBarBackground).Bold(true)
			widget.WriteLinePadded(screen, mauview.AlignLeft, "", 0, y, w, style)
			screen.SetContent(0, y, '▌', nil, tcell.StyleDefault.Foreground(ColorTitlePill).Background(ColorBarBackground))
		}
		box := "[ ]"
		if e.chosen[n] {
			box = "[x]"
		}
		icon, color := BridgeIconColor(n)
		widget.WriteLine(screen, mauview.AlignLeft, box, 2, y, 3, style)
		widget.WriteLine(screen, mauview.AlignLeft, icon, 6, y, 2, style.Foreground(color).Bold(false))
		widget.WriteLine(screen, mauview.AlignLeft, networkName(n), 9, y, w-10, style)
	}
	y := 3 + muteRow // a blank row after the networks
	style := tcell.StyleDefault
	if e.cursor == muteRow {
		style = style.Background(ColorBarBackground).Bold(true)
		widget.WriteLinePadded(screen, mauview.AlignLeft, "", 0, y, w, style)
		screen.SetContent(0, y, '▌', nil, tcell.StyleDefault.Foreground(ColorTitlePill).Background(ColorBarBackground))
	}
	box := "[ ]"
	if e.mute {
		box = "[x]"
	}
	widget.WriteLine(screen, mauview.AlignLeft, box, 2, y, 3, style)
	widget.WriteLine(screen, mauview.AlignLeft, "Mute others", 6, y, 12, style)
	widget.WriteLine(screen, mauview.AlignLeft, runewidth.Truncate("only these networks notify", max(w-20, 0), "…"), 19, y, max(w-20, 0), style.Foreground(ColorStatusText).Bold(false))

	footer, style := "type a name  space tick  ⏎ save  esc cancel", dim
	if e.err != "" {
		footer, style = e.err, tcell.StyleDefault.Foreground(tcell.ColorRed)
	}
	widget.WriteLine(screen, mauview.AlignLeft, runewidth.Truncate(footer, max(w-2, 0), "…"), 1, h-1, w-2, style)
}

func (b *profileEditorBody) OnKeyEvent(mauview.KeyEvent) bool     { return false }
func (b *profileEditorBody) OnPasteEvent(mauview.PasteEvent) bool { return false }
func (b *profileEditorBody) OnMouseEvent(mauview.MouseEvent) bool { return false }

// fitNameLeft keeps the end of a name being typed (where the cursor is) in width cells, with "…" only if the
// start had to go; runewidth.TruncateLeft adds its "…" even when nothing was cut.
func fitNameLeft(name string, width int) string {
	over := runewidth.StringWidth(name) - width
	if over <= 0 {
		return name
	}
	return runewidth.TruncateLeft(name, over+1, "…")
}
