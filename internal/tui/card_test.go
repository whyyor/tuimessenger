package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/util/jsontime"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

const githubBot = id.UserID("@slack_t1-ub0t:x")

const issueCard = `<p>Issue created by <a href="https://github.com/ana">ana</a></p><blockquote><b><a href="https://github.com/acme/web/issues/7?a=1&amp;amp;b=2">#7 Plan for January</a></b><br>` +
	`<p>Plan for <strong>Sun 3 Jan</strong>, with the UI first and everything else after it, see <a href="https://github.com/acme/web/issues/6">#6</a> for the rest of it.</p>
<p>• First thing<br>
• Second thing</p><table><tr><td><strong>Assignees</strong><br><a href="https://github.com/ana">@ana</a></td><td><strong>Labels</strong><br>Frontend, planning</td></tr><tr><td><strong>Comments</strong><br>3</td></tr></table>` +
	`<sup><a href="https://github.com/acme/web">acme/web</a> | Dec 18, 2026 20:28:11 IST</sup></blockquote>`

func htmlMsg(t *testing.T, view *RoomView, sender id.UserID, html string) *messages.UIMessage {
	t.Helper()
	content, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": "x", "format": "org.matrix.custom.html", "formatted_body": html})
	evt := &database.Event{RowID: 50, ID: "$html", Sender: sender, Type: "m.room.message", Timestamp: jsontime.UM(time.Now()), Content: content}
	msg := messages.ParseEvent(nil, &view.config.Preferences, view.Room, evt)
	if msg == nil {
		t.Fatal("not parsed")
	}
	return msg
}

func drawMsg(view *RoomView, msg *messages.UIMessage, width int) string {
	msg.CalculateBuffer(view.config.Preferences, width)
	sim := tcell.NewSimulationScreen("")
	_ = sim.Init()
	sim.SetSize(width, msg.Height())
	msg.Draw(sim)
	return strings.Join(screenText(sim, width, msg.Height()), "\n")
}

func TestAppCard(t *testing.T) {
	view, _ := groupRoom(t)
	msg := htmlMsg(t, view, githubBot, issueCard)
	short := strings.Join([]string{
		"Issue created by ana",
		"▎ #7 Plan for January",
		"▎ Plan for Sun 3 Jan, with the UI first and everything else",
		"▎ after it, see #6 for the rest of it. • First thing • Second…",
		"▎ show more  @ana · Frontend, planning · Comments 3 · acme/web",
	}, "\n")
	if got := drawMsg(view, msg, 64); got != short {
		t.Errorf("short card:\n%s\nwant:\n%s", got, short)
	}
	if !msg.ToggleCard() {
		t.Fatal("can't be opened")
	}
	full := strings.Join([]string{
		"Issue created by ana",
		"▎ #7 Plan for January",
		"▎ Plan for Sun 3 Jan, with the UI first and everything else",
		"▎ after it, see #6 for the rest of it.",
		"▎ • First thing",
		"▎ • Second thing",
		"▎ Assignees  @ana",
		"▎ Labels  Frontend, planning",
		"▎ Comments  3",
		"▎ acme/web | Dec 18, 2026 20:28:11 IST",
		"▎ show less",
	}, "\n")
	if got := drawMsg(view, msg, 64); got != full {
		t.Errorf("whole card:\n%s\nwant:\n%s", got, full)
	}
	msg.ToggleCard()
	if got := drawMsg(view, msg, 64); got != short {
		t.Errorf("closed again:\n%s", got)
	}
	if got, want := msg.MainURL(), "https://github.com/acme/web/issues/7?a=1&b=2"; got != want {
		t.Errorf("opens %q, want %q", got, want)
	}
	if plain := msg.PlainText(); !strings.Contains(plain, "(https://github.com/acme/web/issues/6)") || !strings.Contains(plain, "Second thing") {
		t.Errorf("a copy of a short card must have all of it:\n%s", plain)
	}
}

func TestQuotesAndCards(t *testing.T) {
	view, _ := groupRoom(t)
	long := strings.Repeat("word ", 60)
	for _, c := range []struct {
		name   string
		sender id.UserID
		html   string
		want   string // "" = must be shown whole
	}{
		{"a person's quote", githubBot, "<blockquote>" + long + "</blockquote>", ""},
		{"a shared message", githubBot, `<blockquote><b><a href="https://matrix.to/#/@slack_a:x">Ana</a></b><br>` + long + "</blockquote>", ""},
		{"the same card elsewhere", "@telegram_1:x", `<blockquote><b><a href="https://a.b/c">T</a></b><br>` + long + "</blockquote>", ""},
		{"nothing hidden, nothing to show", githubBot, `<blockquote><b><a href="https://a.b/c">clip.mp4</a></b><br>Video in OneDrive<br></blockquote>`,
			"▎ clip.mp4\n▎ Video in OneDrive"},
		{"one card from many blocks", githubBot, `<blockquote><strong><a href="https://a.b/WEB-3">WEB-3 Bugs</a></strong></blockquote>` +
			`<blockquote><i>Slack message contains unsupported elements.</i></blockquote><blockquote><sup>Status: <strong>In Review</strong></sup>` +
			`<i>Slack message contains unsupported elements.</i><sup>Type: <strong>Story</strong></sup></blockquote>`,
			"▎ WEB-3 Bugs\n▎ Status: In Review · Type: Story"},
		{"two cards", githubBot, `<blockquote><b><a href="https://a.b/1">One</a></b><br>a</blockquote><blockquote><b><a href="https://a.b/2">Two</a></b><br>b</blockquote>`,
			"▎ One\n▎ a\n▎ Two\n▎ b"},
		{"an author above the title", githubBot, `<blockquote><b>Sentry</b><br><b><a href="https://a.b/1">Crash</a></b><br>boom</blockquote>`,
			"▎ Crash\n▎ boom\n▎ Sentry"},
		{"links Slack's way", githubBot, `<blockquote><b>&lt;https://a.b/pull/73|#73 Major PR | Cut &gt;</b><br>fixes</blockquote>`,
			"▎ #73 Major PR | Cut\n▎ fixes"},
	} {
		msg := htmlMsg(t, view, c.sender, c.html)
		got := drawMsg(view, msg, 60)
		if c.want == "" {
			if strings.Contains(got, "show more") || strings.Count(got, "word") != 60 || !strings.HasPrefix(got, "▎ ") {
				t.Errorf("%s: cut short:\n%s", c.name, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, got, c.want)
		}
		if msg.ToggleCard() {
			t.Errorf("%s: opens, with nothing more to show", c.name)
		}
	}
}

func TestLinkAddresses(t *testing.T) {
	view, _ := groupRoom(t)
	const html = `see <a href="https://a.b/c">the docs</a> and <a href="https://a.b/d">https://a.b/d</a>`
	msg := htmlMsg(t, view, sam, html)
	if got, want := drawMsg(view, msg, 70), "see the docs and https://a.b/d"; got != want {
		t.Errorf("drawn %q, want %q", got, want)
	}
	if got, want := msg.PlainText(), "see the docs (https://a.b/c) and https://a.b/d"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	for x, want := range map[int]string{0: "", 4: "https://a.b/c", 11: "https://a.b/c", 12: "", 17: "https://a.b/d"} {
		if got := msg.LinkAt(x, 0, 70); got != want {
			t.Errorf("link at %d = %q, want %q", x, got, want)
		}
	}
	view.config.Preferences.ShowLinkAddresses = true
	if got, want := drawMsg(view, htmlMsg(t, view, sam, html), 70), "see the docs (https://a.b/c) and https://a.b/d"; got != want {
		t.Errorf("with show_link_addresses: drawn %q, want %q", got, want)
	}
}

// Clicks on a drawn chat: "show more" opens the card with its top staying put, and a link opens.
func TestClickCard(t *testing.T) {
	view, _ := groupRoom(t, chatEvt{n: 1, from: priya, text: "a"}, chatEvt{n: 2, from: priya, text: "b"}, chatEvt{n: 3, from: priya, text: "c"},
		chatEvt{n: 4, from: priya, text: "d"}, chatEvt{n: 5, from: priya, text: "e"}, chatEvt{n: 6, from: githubBot, text: "card"},
		chatEvt{n: 7, from: priya, text: "after"})
	for _, evt := range *view.Room.TimelineCache.Current() {
		if evt.ID == evtID(6) {
			evt.Content, _ = json.Marshal(map[string]string{"msgtype": "m.text", "body": "x", "format": "org.matrix.custom.html", "formatted_body": issueCard})
		}
	}
	var opened []string
	old := openLink
	openLink = func(url string) { opened = append(opened, url) }
	t.Cleanup(func() { openLink = old })

	const w, h = 72, 14
	find := func(lines []string, text string) (x, y int) {
		t.Helper()
		for y, line := range lines {
			if i := strings.Index(line, text); i != -1 {
				return len([]rune(line[:i])), y
			}
		}
		t.Fatalf("%q isn't on screen:\n%s", text, strings.Join(lines, "\n"))
		return 0, 0
	}
	clickAt := func(x, y int) {
		view.MessageView().OnMouseEvent(click{tcell.NewEventMouse(x, y, tcell.Button1, 0)})
	}
	_, lines := drawChat(t, view, w, h)
	_, top := find(lines, "#7 Plan")
	x, y := find(lines, "show more")
	clickAt(x, y)
	_, lines = drawChat(t, view, w, h)
	if _, now := find(lines, "#7 Plan"); now != top {
		t.Errorf("opening moved the card from row %d to %d:\n%s", top, now, strings.Join(lines, "\n"))
	}
	find(lines, "Second thing")
	x, y = find(lines, "#6")
	clickAt(x, y)
	if len(opened) != 1 || opened[0] != "https://github.com/acme/web/issues/6" {
		t.Errorf("opened %v", opened)
	}
	if view.selecting {
		t.Error("clicking a link also selected the message")
	}
}

// Lists in lists leave no room for text in a very narrow chat; wrapping it went on forever.
func TestNarrowNestedList(t *testing.T) {
	view, _ := groupRoom(t)
	html := strings.Repeat("<ul><li>", 5) + "नमस्ते 世界 hello" + strings.Repeat("</li></ul>", 5)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for width := 2; width < 20; width++ {
			drawMsg(view, htmlMsg(t, view, sam, html), width)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still wrapping")
	}
}
