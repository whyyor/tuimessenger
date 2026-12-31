package tui

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// Groups and channels are a flat list, like Slack: everyone on the left (you too), a photo or initials next to each
// person's messages, their name and the time above them. One-to-one chats keep bubbles.
const (
	flatTileX = 1
	flatTextX = flatTileX + avatarWidth + 1
)

// flatX is the first column of the text: beside the tiles, or in their place when avatars are off.
func (view *MessageView) flatX() int {
	if view.config.Preferences.Avatars == "off" {
		return flatTileX + 1
	}
	return flatTextX
}

// flatInner is the width of the text in a pane.
func (view *MessageView) flatInner(width int) int {
	return max(width-view.flatX()-1, 1)
}

// isFlat reports whether this chat is a group or channel, unless you chose bubbles for those. Bridges say what a chat is; until that has loaded, more
// than one other person makes it a group.
func (view *MessageView) isFlat() bool {
	if view.config.Preferences.GroupStyle == "bubbles" {
		return false
	}
	if kind, known := view.parent.Room.BridgeRoomType(); known {
		return kind != "dm"
	}
	meta := view.parent.Room.Meta.Current()
	return meta != nil && meta.LazyLoadSummary != nil && len(meta.LazyLoadSummary.Heroes) > 1
}

// innerMax is the width messages are wrapped at.
func (view *MessageView) innerMax(width int) int {
	if view.flat {
		return view.flatInner(width)
	}
	return bubbleInnerMax(width)
}

// flatName is the sender as shown in a group: your own messages are from "You".
func flatName(msg *messages.UIMessage) (string, tcell.Color) {
	if msg.Sender == msg.Room.OwnUserID() {
		return "You", ColorPillViolet
	}
	return msg.GetRawSenderName(), personColor(msg.Sender)
}

func (view *MessageView) layoutFlat(msg *messages.UIMessage, width int, prev *messages.UIMessage, afterService bool) *bubbleLayout {
	prefs := view.config.Preferences
	inner := view.flatInner(width)
	first := startsRun(msg, prev, afterService)
	lay := &bubbleLayout{flat: true, own: msg.Sender == view.parent.Room.OwnUserID(), name: first, gap: first && prev != nil && !afterService,
		x: view.flatX(), inner: inner}
	msg.CalculateBuffer(prefs, inner)
	msg.IsSelected = view.selected != 0 && msg.RowID == view.selected
	lay.time = formatBubbleTime(msg, prefs.TimestampStyle, time.Now())

	var parts []string
	switch {
	case msg.RedactedBy != "":
		parts = append(parts, "deleted")
	case msg.LastEditRef != nil:
		parts = append(parts, "edited")
	}
	if !first && msg.IsSelected {
		parts = append(parts, msg.FormatTime()) // the time above is the first message's
	}
	lay.meta = strings.Join(parts, " ")
	metaW := runewidth.StringWidth(lay.meta)
	if lay.own {
		metaW += tickWidth + boolInt(metaW > 0)
	}
	if lay.offer = view.offersReply(msg) && !first; lay.offer {
		metaW += runewidth.StringWidth(replyButton) + 2*boolInt(metaW > 0)
	}
	if metaW > 0 {
		_, last := msg.Measure(inner)
		lay.metaX = lay.x + last + 2
		if last+2+metaW > inner {
			lay.metaRow, lay.metaX = true, lay.x
		}
	}
	lay.rows = boolInt(lay.gap) + boolInt(lay.name) + msg.Height() + boolInt(lay.metaRow)
	return lay
}

// drawFlat draws msg's rows from top, and returns the first and last row of the message itself.
func (view *MessageView) drawFlat(screen mauview.Screen, msg *messages.UIMessage, lay *bubbleLayout, top, width int) (first, last int) {
	row := top + boolInt(lay.gap)
	dim := tcell.StyleDefault.Foreground(ColorStatusText)
	if msg.IsSelected {
		// The whole row, quietly, like the selected chat in the sidebar.
		rows := lay.rows - boolInt(lay.gap)
		paintBackground(screen, 0, row, width, rows, ColorBarBackground)
		for y := range rows {
			for x := range width {
				screen.SetContent(x, row+y, ' ', nil, tcell.StyleDefault.Background(ColorBarBackground))
			}
			screen.SetContent(0, row+y, '▌', nil, tcell.StyleDefault.Foreground(ColorSelectionBackground))
		}
	}
	if lay.name {
		name, color := flatName(msg)
		if view.config.Preferences.Avatars != "off" {
			drawTile(screen, view.matrix, &view.config.Preferences, flatTileX, row, view.senderPhoto(msg), name, color, tcell.ColorDefault, tcell.ColorDefault)
		}
		timeW := runewidth.StringWidth(lay.time)
		name = runewidth.Truncate(name, max(lay.inner-timeW-2, 1), "…")
		widget.WriteLine(screen, mauview.AlignLeft, name, lay.x, row, lay.inner, tcell.StyleDefault.Foreground(color).Bold(true))
		if timeW > 0 {
			widget.WriteLine(screen, mauview.AlignLeft, lay.time, lay.x+runewidth.StringWidth(name)+2, row, timeW, dim)
		}
		if x := lay.x + runewidth.StringWidth(name) + 2 + timeW + 2*boolInt(timeW > 0); view.offersReply(msg) && x+runewidth.StringWidth(replyButton) <= width {
			lay.drawReplyButton(screen, x, row, top, tcell.StyleDefault.Foreground(ColorComposerBar).Bold(true))
		}
		row++
	}
	h := msg.Height()
	msg.RowHighlight = true
	_, accent := flatName(msg)
	msg.SetAccent(accent)
	msg.Draw(mauview.NewProxyScreen(screen, lay.x, row, lay.inner, h))
	total := h + boolInt(lay.metaRow)
	metaX, metaY := lay.metaX, row+total-1
	if metaW := runewidth.StringWidth(lay.meta); metaW > 0 {
		widget.WriteLine(screen, mauview.AlignLeft, lay.meta, metaX, metaY, metaW, dim)
		metaX += metaW + 1
	}
	if lay.own {
		tick, color := view.tickFor(msg, lay)
		widget.WriteLine(screen, mauview.AlignLeft, tick, metaX, metaY, tickWidth, dim.Foreground(color))
		metaX += tickWidth + 1
	}
	if lay.offer {
		x := metaX
		if x > lay.metaX {
			x++
		}
		lay.drawReplyButton(screen, x, metaY, top, tcell.StyleDefault.Foreground(ColorComposerBar).Bold(true))
	}
	if lay.thread != nil {
		lay.thread.draw(screen, lay.x, lay.x+lay.inner, row+total, false, view.config.Preferences.TimestampStyle, time.Now())
	}
	return row, row + total - 1
}

// senderPhoto is the profile photo of a message's sender, if they have one.
func (view *MessageView) senderPhoto(msg *messages.UIMessage) id.ContentURI {
	if content, ok := msg.GetMautrixContent().Parsed.(*event.MessageEventContent); ok {
		if p := content.BeeperPerMessageProfile; p != nil && p.AvatarURL != nil {
			return p.AvatarURL.ParseOrIgnore()
		}
	}
	if member := view.parent.Room.GetMember(msg.Sender); member != nil {
		return member.AvatarURL.ParseOrIgnore()
	}
	return id.ContentURI{}
}
