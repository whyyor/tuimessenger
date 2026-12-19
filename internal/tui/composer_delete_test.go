package tui

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
)

func composerKey(view *RoomView, key tcell.Key) (panicked any) {
	defer func() { panicked = recover() }()
	view.composerDeleteKey(tcell.NewEventKey(key, 0, tcell.ModNone))
	return nil
}

// Backspace removes whole emoji sequences and never panics; mauview alone split them, lost text before them, and
// panicked on 🙂‍↕️ (head shaking vertically).
func TestBackspaceRemovesWholeEmoji(t *testing.T) {
	old1, old2 := mauview.Backspace1RemovesWord, mauview.Backspace2RemovesWord
	mauview.Backspace1RemovesWord, mauview.Backspace2RemovesWord = false, false
	t.Cleanup(func() { mauview.Backspace1RemovesWord, mauview.Backspace2RemovesWord = old1, old2 })
	for _, tc := range []struct{ typed, after1, after2 string }{
		{"🙂‍↕️", "", ""},
		{"hi 🙂‍↕️", "hi ", "hi"},
		{"🙂‍↕️🙂‍↕️", "🙂‍↕️", ""},
		{"ok 👍🏽", "ok ", "ok"},
		{"🇮🇳!", "🇮🇳", ""},
		{"a👨‍👩‍👧b", "a👨‍👩‍👧", "a"},
		{"abc", "ab", "a"},
	} {
		for _, how := range []string{"typed", "picked"} {
			view := &RoomView{input: mauview.NewInputArea()}
			if how == "typed" {
				for _, r := range tc.typed {
					view.input.TypeRune(r)
				}
			} else {
				view.insertAtCursor(tc.typed) // the emoji picker's path
			}
			for i, want := range []string{tc.after1, tc.after2} {
				if p := composerKey(view, tcell.KeyBackspace2); p != nil {
					t.Fatalf("%s %q: panic %v", how, tc.typed, p)
				}
				if got := view.input.GetText(); got != want {
					t.Errorf("%s %q: after %d backspaces %q, want %q", how, tc.typed, i+1, got, want)
				}
			}
			// Typing after deleting lands at the end.
			view.input.TypeRune('x')
			if got := view.input.GetText(); got != tc.after2+"x" {
				t.Errorf("%s %q: then typed x: %q", how, tc.typed, got)
			}
		}
	}
}

func TestDeleteRemovesWholeEmojiAfterCursor(t *testing.T) {
	view := &RoomView{input: mauview.NewInputArea()}
	view.input.SetText("a🙂‍↕️b")
	view.input.SetCursorOffset(1) // after "a"
	if p := composerKey(view, tcell.KeyDelete); p != nil {
		t.Fatal(p)
	}
	if got := view.input.GetText(); got != "ab" {
		t.Errorf("Delete: %q, want %q", got, "ab")
	}
}

// Word deletion, selections and modified keys stay with mauview.
func TestComposerDeleteLeavesOtherKeysAlone(t *testing.T) {
	old := mauview.Backspace2RemovesWord
	mauview.Backspace2RemovesWord = true
	t.Cleanup(func() { mauview.Backspace2RemovesWord = old })
	view := &RoomView{input: mauview.NewInputArea()}
	view.input.SetTextAndMoveCursor("hello there")
	if view.composerDeleteKey(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone)) {
		t.Error("word-deleting Backspace should go to mauview")
	}
	if view.composerDeleteKey(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModAlt)) {
		t.Error("Alt+Backspace should go to mauview")
	}
	view.input.SetSelection(0, 5)
	if view.composerDeleteKey(tcell.NewEventKey(tcell.KeyDelete, 0, tcell.ModNone)) {
		t.Error("Delete with a selection should go to mauview")
	}
}

// Pasting text with emoji leaves the cursor right after it (mauview measured it in whole emoji, so it fell short).
func TestPasteLeavesCursorAfterEmoji(t *testing.T) {
	view := &RoomView{input: mauview.NewInputArea()}
	view.input.TypeRune('a')
	view.OnPasteEvent(customPaste("🙂‍↕️🇮🇳"))
	view.input.TypeRune('b')
	if got := view.input.GetText(); got != "a🙂‍↕️🇮🇳b" {
		t.Errorf("typed after the paste: %q", got)
	}
}

// Restoring a draft puts the cursor at its end, after any emoji.
func TestDraftCursorAfterEmoji(t *testing.T) {
	view := &RoomView{input: mauview.NewInputArea()}
	view.setComposer("see you 👨‍👩‍👧", len("see you 👨‍👩‍👧"))
	view.input.TypeRune('!')
	if got := view.input.GetText(); got != "see you 👨‍👩‍👧!" {
		t.Errorf("typed after the draft: %q", got)
	}
}

type customPaste string

func (p customPaste) Text() string  { return string(p) }
func (customPaste) When() time.Time { return time.Time{} }
