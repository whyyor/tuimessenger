package tui

import (
	"fmt"
	"slices"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// threadLineFaces is how many people's initials a thread's line shows.
const threadLineFaces = 3

// threadLine is the one line under a message with replies: "SA AR 4 replies 2 new  last 12:40".
type threadLine struct {
	root   id.EventID
	count  int
	fresh  int
	last   time.Time
	newest id.EventID
	faces  []threadFace
	// inside is set when the line is under a reply instead: one also sent to the chat, or the newest one of a thread
	// whose first message isn't loaded (how many replies it has isn't known then).
	inside bool
}

type threadFace struct {
	sender id.UserID
	name   string
	color  tcell.Color
}

// foldThreads finds the threads in a timeline: the line to draw under each message, and the replies to leave out of
// the chat. show is the message as drawn, nil if it isn't shown at all.
func foldThreads(timeline []*database.Event, own id.UserID, show func(*database.Event) *messages.UIMessage) (lines map[id.EventID]*threadLine, folded map[id.EventID]bool) {
	if !slices.ContainsFunc(timeline, func(evt *database.Event) bool { return evt.ThreadRoot() != "" }) {
		return nil, nil
	}
	threads := map[id.EventID]*threadLine{}
	shown := map[id.EventID]bool{}
	alsoInChat := map[id.EventID]id.EventID{}
	folded = map[id.EventID]bool{}
	for _, evt := range timeline {
		msg := show(evt)
		if msg == nil {
			continue
		}
		root := evt.ThreadRoot()
		if root == "" {
			shown[evt.ID] = true
			continue
		}
		if evt.AlsoInChat() {
			alsoInChat[evt.ID] = root
		} else {
			folded[evt.ID] = true
		}
		t := threads[root]
		if t == nil {
			t = &threadLine{root: root}
			threads[root] = t
		}
		t.newest = evt.ID
		if evt.RedactedBy != "" {
			continue
		}
		t.count++
		t.last = evt.Timestamp.Time
		switch {
		case evt.Sender == own:
			t.fresh = 0 // you answered, so you've read what was before it
		case evt.Timestamp.After(threadSeen.at(root)):
			t.fresh++
		}
		if !slices.ContainsFunc(t.faces, func(f threadFace) bool { return f.sender == evt.Sender }) {
			name, color := flatName(msg)
			t.faces = append(t.faces, threadFace{evt.Sender, name, color})
		}
	}
	lines = map[id.EventID]*threadLine{}
	for root, t := range threads {
		if shown[root] {
			if t.count > 0 {
				lines[root] = t
			}
			continue
		}
		// The first message is older than what's loaded: the newest reply stands in for it, so nothing new is missed.
		inside := *t
		inside.inside = true
		lines[t.newest] = &inside
		delete(folded, t.newest)
	}
	for reply, root := range alsoInChat {
		if lines[reply] == nil {
			lines[reply] = &threadLine{root: root, inside: true}
		}
	}
	return lines, folded
}

type styledText struct {
	text  string
	style tcell.Style
}

// parts is the line's text; style is the timestamp preference.
func (t *threadLine) parts(style string, now time.Time) []styledText {
	base := tcell.StyleDefault
	link := base.Foreground(ColorComposerBar).Bold(true)
	var out []styledText
	add := func(gap, text string, st tcell.Style) {
		if len(out) > 0 {
			text = gap + text
		}
		out = append(out, styledText{text, st})
	}
	for _, face := range t.faces[:min(len(t.faces), threadLineFaces)] {
		add(" ", initials(face.name), base.Foreground(face.color).Bold(true))
	}
	switch {
	case t.inside:
		add(" ", "in a thread", link)
	case t.count == 1:
		add(" ", "1 reply", link)
	default:
		add(" ", fmt.Sprintf("%d replies", t.count), link)
	}
	if t.fresh > 0 {
		add(" ", fmt.Sprintf("%d new", t.fresh), base.Foreground(ColorPillPink).Bold(true))
	}
	if !t.last.IsZero() && style != "off" {
		add("  ", "last "+threadTime(t.last, style, now), base.Foreground(ColorStatusText))
	}
	return out
}

// threadTime is the last reply's time: 12:40 today, else its day; or 5m, 3h, 2d.
func threadTime(at time.Time, style string, now time.Time) string {
	if style != "absolute" {
		return formatRelative(at, now)
	}
	if y, m, d := at.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
		return at.Format("2 Jan")
	}
	return at.Format(messages.TimeFormat)
}

// draw writes the line at x, or ending at right for your own messages.
func (t *threadLine) draw(screen mauview.Screen, x, right, y int, own bool, style string, now time.Time) {
	parts := t.parts(style, now)
	if own {
		w := 0
		for _, p := range parts {
			w += runewidth.StringWidth(p.text)
		}
		x = max(right-w, 0)
	}
	screenWidth, _ := screen.Size()
	for _, p := range parts {
		w := min(runewidth.StringWidth(p.text), screenWidth-x)
		if w <= 0 {
			return
		}
		widget.WriteLine(screen, mauview.AlignLeft, p.text, x, y, w, p.style)
		x += w
	}
}
