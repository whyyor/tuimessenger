package tui

import (
	"regexp"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
	"go.mau.fi/mauview"
)

// mauview's InputArea deletes one code point and keeps the cursor as a width it measures two ways, so emoji
// sequences (🙂‍↕️, 👍🏽, 🇮🇳) were split, text before them could vanish, and Backspace could panic.

// composerWidth measures like mauview turns the cursor offset into a text position (per rune; see textBeforeWidth).
// Its inserts measure whole emoji instead, so a cursor set by them can point inside the text.
func composerWidth(s string) (w int) {
	for _, ch := range s {
		if ch == '\n' {
			w++
		} else {
			w += runewidth.RuneWidth(ch)
		}
	}
	return w
}

// setComposer replaces the composer's text and puts the cursor at byte cursor, measured the way mauview reads it.
func (view *RoomView) setComposer(text string, cursor int) {
	// Cursor first: SetText saves an undo snapshot, which should hold the new cursor.
	view.input.SetCursorOffset(composerWidth(text[:cursor]))
	view.input.SetText(text)
}

// deleteGrapheme removes the whole character (grapheme cluster) before the cursor (back) or after it, and returns the
// new text and the cursor's byte; ok is false when there's nothing to delete.
func deleteGrapheme(text string, cursorW int, back bool) (newText string, newCursor int, ok bool) {
	pos := len(textBeforeWidth(text, max(cursorW, 0)))
	start, end := -1, -1
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		from, to := g.Positions()
		// A cursor inside a cluster (mauview can leave it there) counts as being at its end for Backspace, its start
		// for Delete.
		if back && from < pos && pos <= to || !back && from <= pos && pos < to {
			start, end = from, to
			break
		}
	}
	if start < 0 {
		return text, cursorW, false
	}
	return text[:start] + text[end:], start, true
}

// lastWord is what mauview's word deletion removes: a word and the spaces after it.
var lastWord = regexp.MustCompile(`\S+\s*$`)

// deleteWord removes the word before the cursor; a cursor inside an emoji counts as being after it.
func deleteWord(text string, cursorW int) (newText string, newCursor int, ok bool) {
	pos := len(textBeforeWidth(text, max(cursorW, 0)))
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		if from, to := g.Positions(); from < pos && pos < to {
			pos = to
			break
		}
	}
	word := lastWord.FindStringIndex(text[:pos])
	if word == nil {
		return text, cursorW, false
	}
	return text[:word[0]] + text[pos:], word[0], true
}

// composerDeleteKey handles Backspace and Delete, so whole emoji go at once and the cursor stays between them.
// Option (Alt) deletes a word, as on macOS. Selections stay with mauview.
func (view *RoomView) composerDeleteKey(event mauview.KeyEvent) bool {
	if _, end := view.input.GetSelection(); end > 0 {
		return false
	}
	word := event.Modifiers()&tcell.ModAlt != 0
	switch event.Key() {
	case tcell.KeyBackspace:
		word = word || mauview.Backspace1RemovesWord
	case tcell.KeyBackspace2:
		word = word || mauview.Backspace2RemovesWord
	case tcell.KeyDelete:
		word = false
	default:
		return false
	}
	var text string
	var cursor int
	var ok bool
	if word {
		text, cursor, ok = deleteWord(view.input.GetText(), view.input.GetCursorOffset())
	} else {
		text, cursor, ok = deleteGrapheme(view.input.GetText(), view.input.GetCursorOffset(), event.Key() != tcell.KeyDelete)
	}
	if ok {
		view.setComposer(text, cursor)
	}
	return true
}
