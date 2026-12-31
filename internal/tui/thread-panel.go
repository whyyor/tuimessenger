package tui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// The thread panel takes two fifths of the window, within these; when that leaves too little for the chat, the
// thread takes the chat's place instead.
const (
	minPanelWidth = 44
	maxPanelWidth = 80
	minChatWidth  = 50
)

// panelWidth is the thread panel's width in a window, or 0 when it doesn't fit beside the chat.
func panelWidth(width int) int {
	panel := min(max(width*2/5, minPanelWidth), maxPanelWidth)
	if width-1-panel < minChatWidth {
		return 0
	}
	return panel
}

func (view *RoomView) layoutPanes(screen mauview.Screen, width, height int) {
	panel := 0
	if view.side != nil {
		panel = panelWidth(width)
	}
	view.split = panel > 0
	if view.split {
		view.chatPane = &mauview.ProxyScreen{Parent: screen, Width: width - 1 - panel, Height: height}
		view.sidePane = &mauview.ProxyScreen{Parent: screen, OffsetX: width - panel, Width: panel, Height: height}
	}
}

// paneX is the first column of the pane you're typing in.
func (view *RoomView) paneX() int {
	if view.split && view.thread != nil {
		return view.sidePane.OffsetX
	}
	return 0
}

func drawPaneDivider(screen mauview.Screen, x, height int) {
	for y := range height {
		screen.SetContent(x, y, '│', nil, tcell.StyleDefault.Foreground(ColorBorder))
	}
}

// drawIdlePane draws the side you aren't typing in: its messages, and what you left in its message box.
func (view *RoomView) drawIdlePane(screen mauview.Screen) {
	width, height := screen.Size()
	content, key, placeholder, top := view.content, view.Room.ID, view.placeholder, 0
	if view.thread == nil {
		content, key, placeholder, top = view.side.content, view.threadDraftKey(view.side), threadPlaceholder, threadHeaderHeight
		view.drawThreadHeader(screen, width)
	} else {
		view.syncTopic()
		if view.hasTopic {
			top = TopicBarHeight
			view.topic.Draw(&mauview.ProxyScreen{Parent: screen, Width: width, Height: top})
		}
	}
	const composerHeight = 3
	panelGap := boolInt(view.panels())
	composerTop := height - composerHeight
	contentHeight := composerTop - panelGap - StatusBarHeight - top
	if contentHeight <= 0 {
		return
	}
	content.Draw(idleScreen(screen, top, width, contentHeight))
	if view.panels() {
		paintBackground(screen, 0, composerTop, width, composerHeight, ColorPane)
	}
	dim := tcell.StyleDefault.Foreground(ColorStatusText)
	for y := composerTop; y < height; y++ {
		screen.SetContent(1, y, '│', nil, dim)
	}
	text := placeholder
	if d, _ := drafts.get(key); d.Text != "" {
		text, _, _ = strings.Cut(d.Text, "\n")
		if text != d.Text {
			text += "…"
		}
	}
	w := max(width-inputOffsetX-1, 0)
	widget.WriteLine(screen, mauview.AlignLeft, runewidth.Truncate(text, w, "…"), inputOffsetX, composerTop+1, w, dim)
	if view.thread == nil {
		view.drawAlsoSend(screen, view.side, inputOffsetX, height-1, w)
	}
}

// idleScreen is where the messages of the side you aren't typing in are drawn.
func idleScreen(parent mauview.Screen, top, width, height int) *mauview.ProxyScreen {
	return &mauview.ProxyScreen{Parent: parent, OffsetX: 1, OffsetY: top, Width: width - 1, Height: height}
}

func (view *RoomView) panels() bool { return view.config.Preferences.EnablePanels }

// focusThread and focusChat move the keyboard to one side, leaving the other open.
func (view *RoomView) focusThread() {
	if view.side != nil && view.thread != view.side {
		view.swapComposer(view.side)
	}
}

func (view *RoomView) focusChat() {
	if view.thread != nil {
		view.swapComposer(nil)
	}
}

func (view *RoomView) switchPane() {
	if view.thread != nil {
		view.focusChat()
	} else {
		view.focusThread()
	}
}

// paneMouse makes a mouse event relative to the pane it's in, moving there on a click; done says that was all.
func (view *RoomView) paneMouse(ev mauview.MouseEvent) (_ mauview.MouseEvent, done bool) {
	x, y := ev.Position()
	inSide := x >= view.sidePane.OffsetX
	pane := view.chatPane
	if inSide {
		pane = view.sidePane
	} else if x >= pane.Width {
		return ev, true // the line between them
	}
	ev = pane.OffsetMouseEvent(ev)
	if inSide == (view.thread != nil) {
		return ev, false
	}
	content, top := view.content, boolInt(view.hasTopic)*TopicBarHeight
	if inSide {
		content, top = view.side.content, threadHeaderHeight
	}
	_, height := pane.Size()
	area := idleScreen(pane, top, pane.Width, content.Height())
	inside := insideScreen(area, x-pane.OffsetX, y) && y < height
	if ev.Buttons() != tcell.Button1 || ev.HasMotion() || view.search != nil {
		if inside {
			content.OnMouseEvent(area.OffsetMouseEvent(ev)) // the wheel scrolls what it's over
		}
		return ev, true
	}
	if inSide && y < threadHeaderHeight {
		view.CloseThread()
		return ev, true
	}
	if inSide {
		view.focusThread()
	} else {
		view.focusChat()
	}
	if inside {
		content.focusing = true // a link or a thread's line acts at once; a message isn't selected
		content.OnMouseEvent(area.OffsetMouseEvent(ev))
		content.focusing = false
	}
	return ev, true
}

// ReplyTo starts a reply to a message: in its thread where that's how it's done, else quoting it.
func (view *RoomView) ReplyTo(msg *messages.UIMessage) {
	view.selecting = true
	view.selectReason, view.selectContent = SelectReply, ""
	view.OnSelect(msg)
	view.input.Focus()
}

// cellSpan is a clickable part of a message: columns of one of its rows.
type cellSpan struct{ x, row, width int }

func (s cellSpan) has(x, row int) bool {
	return s.width > 0 && row == s.row && x >= s.x && x < s.x+s.width
}

const replyButton = "↩ reply"

// offersReply reports whether the selected message shows a reply button: not in a thread, where typing is replying.
func (view *MessageView) offersReply(msg *messages.UIMessage) bool {
	return msg.IsSelected && view.thread == "" && view.anchor == 0 && msg.RedactedBy == "" &&
		view.parent.selecting && view.parent.selectReason == SelectReply && strings.HasPrefix(string(msg.ID), "$")
}

// drawReplyButton draws it at x of a row, and notes where for clicks; top is the message's first row.
func (lay *bubbleLayout) drawReplyButton(screen mauview.Screen, x, y, top int, style tcell.Style) {
	w := runewidth.StringWidth(replyButton)
	widget.WriteLine(screen, mauview.AlignLeft, replyButton, x, y, w, style)
	lay.reply = cellSpan{x: x, row: y - top, width: w}
}
