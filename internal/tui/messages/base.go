// gomuks - A terminal Matrix client written in Go.
// Copyright (C) 2025 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package messages

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

type MessageRenderer interface {
	Draw(screen mauview.Screen, msg *UIMessage)
	NotificationContent() string
	PlainText() string
	CalculateBuffer(prefs config.UserPreferences, width int, msg *UIMessage)
	Height() int
	Clone() MessageRenderer
	String() string
}

type ReactionItem struct {
	Key   string
	Count int
}

func (ri ReactionItem) String() string {
	return fmt.Sprintf("%d×%s", ri.Count, ri.Key)
}

type ReactionSlice []ReactionItem

func (rs ReactionSlice) Len() int {
	return len(rs)
}

func (rs ReactionSlice) Less(i, j int) bool {
	return rs[i].Key < rs[j].Key
}

func (rs ReactionSlice) Swap(i, j int) {
	rs[i], rs[j] = rs[j], rs[i]
}

type UIMessage struct {
	*database.Event
	Room               *store.RoomStore
	MsgType            event.MessageType
	OverrideSenderName string
	DefaultSenderColor tcell.Color
	IsService          bool
	IsSelected         bool
	RowHighlight       bool // whoever draws it highlights the whole row when it's selected
	ReplyTo            *UIMessage
	IsReplyBubble      bool
	// ReplyRoomName names the chat a quoted message is from when it isn't this one.
	ReplyRoomName string
	// missingReply is the quoted event while a placeholder stands in for it; replyRoom is where it lives.
	missingReply  id.EventID
	replyRoom     *store.RoomStore
	Renderer      MessageRenderer
	bufferedWidth int
	// IsDateChange marks the day separator, drawn as a centred rule.
	IsDateChange bool
	measured     measured
	bufferGen    int
}

func (msg *UIMessage) GetEvent() *database.Event {
	if msg == nil {
		return nil
	}
	return msg.Event
}

const DateFormat = "January _2, 2006"
const TimeFormat = "15:04"

// RequestRender is injected by the UI layer so asynchronous work (image
// downloads) can trigger a repaint when it finishes. Defaults to a no-op.
var RequestRender = func() {}

// MissingTool is told when an optional program media needs (ffmpeg) isn't installed; the UI layer injects a hint.
var MissingTool = func(tool string) {}

func newUIMessage(
	room *store.RoomStore,
	evt *database.Event,
	msgContent *event.MessageEventContent,
	displayname string,
	renderer MessageRenderer,
) *UIMessage {
	msgtype := msgContent.MsgType
	if len(msgtype) == 0 {
		msgtype = event.MessageType(evt.Type)
	}

	// Own messages keep a white name; hash colors are for telling others apart.
	senderColor := widget.GetHashColor(evt.Sender)
	if evt.Sender == room.OwnUserID() {
		senderColor = tcell.ColorWhite
	}

	return &UIMessage{
		Room:               room,
		OverrideSenderName: displayname,
		DefaultSenderColor: senderColor,
		MsgType:            msgtype,
		IsService:          false,
		Event:              evt,
		Renderer:           renderer,
	}
}

// GetSenderName gets the string that should be displayed as the sender of this message.
//
// If the message is being sent, the sender is "Sending...".
// If sending has failed, the sender is "Error".
// If the message is an emote, the sender is blank.
// In any other case, the sender is the display name of the user who sent the message.
func (msg *UIMessage) GetSenderName() string {
	if SendFailed(msg.Event) {
		return "Error"
	} else if msg.Event.Pending {
		return "Sending..."
	}
	switch msg.MsgType {
	case "m.emote":
		// Emotes don't show a separate sender, it's included in the buffer.
		return ""
	default:
		return msg.GetRawSenderName()
	}
}

func (msg *UIMessage) GetRawSenderName() string {
	if msg.OverrideSenderName != "" {
		return msg.OverrideSenderName
	} else if msgContent, ok := msg.GetMautrixContent().Parsed.(*event.MessageEventContent); ok && msgContent.BeeperPerMessageProfile != nil && msgContent.BeeperPerMessageProfile.Displayname != "" {
		return msgContent.BeeperPerMessageProfile.Displayname
	}
	return msg.Room.GetDisplayname(msg.Sender)
}

func (msg *UIMessage) NotificationContent() string {
	return msg.Renderer.NotificationContent()
}

func (msg *UIMessage) getStateSpecificColor() tcell.Color {
	if SendFailed(msg.Event) {
		return tcell.ColorRed
	} else if msg.Event.Pending {
		return tcell.ColorGray
	}
	return tcell.ColorDefault
}

// SenderColor returns the color the name of the sender should be shown in.
//
// If the message is being sent, the color is gray.
// If sending has failed, the color is red.
//
// In any other case, the color is whatever is specified in the Message struct.
// Usually that means it is the hash-based color of the sender (see ui/widget/color.go)
func (msg *UIMessage) SenderColor() tcell.Color {
	stateColor := msg.getStateSpecificColor()
	switch {
	case stateColor != tcell.ColorDefault:
		return stateColor
	//case msg.Type == event.StateMember.Type:
	//	return widget.GetHashColor(msg.SenderName)
	case msg.IsService:
		return tcell.ColorGray
	default:
		return msg.DefaultSenderColor
	}
}

// TextColor returns the color the actual content of the message should be shown in.
func (msg *UIMessage) TextColor() tcell.Color {
	stateColor := msg.getStateSpecificColor()
	switch {
	case stateColor != tcell.ColorDefault:
		return stateColor
	case msg.IsService, msg.MsgType == event.MsgNotice:
		return tcell.ColorGray
	case msg.Type == event.StateMember.Type:
		return tcell.ColorGreen
	default:
		return tcell.ColorDefault
	}
}

// TimestampColor returns the color the timestamp should be shown in.
//
// As with SenderColor(), messages being sent and messages that failed to be sent are
// gray and red respectively.
//
// However, other messages are the default color instead of a color stored in the struct.
func (msg *UIMessage) TimestampColor() tcell.Color {
	if msg.IsService {
		return tcell.ColorGray
	}
	if stateColor := msg.getStateSpecificColor(); stateColor != tcell.ColorDefault {
		return stateColor
	}
	// Dimmed so message content is the only bright text on the line.
	return tcell.ColorGray
}

func (msg *UIMessage) ReplyHeight() int {
	if msg.ReplyTo != nil {
		return 1 + msg.ReplyTo.Height()
	}
	return 0
}

func (msg *UIMessage) ReactionHeight() int {
	if len(msg.Event.Reactions) > 0 && !msg.IsReplyBubble {
		return 1
	}
	return 0
}

// Height returns the number of rows in the computed buffer (see Buffer()).
func (msg *UIMessage) Height() int {
	return msg.ReplyHeight() + msg.Renderer.Height() + msg.ReactionHeight()
}

func (msg *UIMessage) Time() time.Time {
	return msg.Timestamp.Time
}

// FormatTime returns the formatted time when the message was sent.
func (msg *UIMessage) FormatTime() string {
	return msg.Timestamp.Format(TimeFormat)
}

// FormatDate returns the formatted date when the message was sent.
func (msg *UIMessage) FormatDate() string {
	return msg.Timestamp.Format(DateFormat)
}

func (msg *UIMessage) SameDate(message *UIMessage) bool {
	if message == nil {
		return false
	}
	year1, month1, day1 := msg.Timestamp.Date()
	year2, month2, day2 := message.Timestamp.Date()
	return day1 == day2 && month1 == month2 && year1 == year2
}

func (msg *UIMessage) DrawReactions(screen mauview.Screen) {
	if len(msg.Event.Reactions) == 0 || msg.IsReplyBubble {
		return
	}
	width, height := screen.Size()
	screen = mauview.NewProxyScreen(screen, 0, height-1, width, 1)

	text := FormatReactions(msg.Event.Reactions)
	widget.WriteEmojiLine(screen, text, 0, 0, width, tcell.StyleDefault.Foreground(tcell.ColorGray))
}

// FormatReactions renders "👍 2  ❤️": most-used first, counts only above one.
func FormatReactions(reactions map[string]int) string {
	if len(reactions) == 0 {
		return "" // most messages: called for each on every redraw, so don't allocate
	}
	keys := slices.Sorted(maps.Keys(reactions))
	slices.SortStableFunc(keys, func(a, b string) int { return reactions[b] - reactions[a] })
	var parts []string
	for _, key := range keys {
		switch count := reactions[key]; {
		case count > 1:
			parts = append(parts, fmt.Sprintf("%s %d", key, count))
		case count == 1:
			parts = append(parts, key)
		}
	}
	return strings.Join(parts, "  ")
}

func (msg *UIMessage) Draw(screen mauview.Screen) {
	proxyScreen := msg.DrawReply(screen)
	msg.Renderer.Draw(proxyScreen, msg)
	msg.DrawReactions(proxyScreen)
	if msg.IsSelected && !msg.RowHighlight {
		w, h := screen.Size()
		for x := 0; x < w; x++ {
			for y := 0; y < h; y++ {
				mainc, combc, style, _ := screen.GetContent(x, y)
				_, bg, _ := style.Decompose()
				if bg != tcell.ColorDefault {
					continue
				}
				style = style.Background(SelectionBackground)
				// Kitty image cells carry the image ID in their colour.
				if mainc != kittyPlaceholder {
					style = style.Foreground(SelectionForeground)
				}
				screen.SetContent(x, y, mainc, combc, style)
			}
		}
	}
}

// Selection colours: a warm highlight with dark text (set by the UI theme).
var (
	// A deeper pastel purple (#9d7cd8 darkened ~10%) with white text, solid
	// like tabiew's. Deeper pink #ca5681 is the other favourite.
	SelectionBackground = tcell.NewHexColor(0x8d70c2)
	SelectionForeground = tcell.ColorWhite
)

func (msg *UIMessage) Clone() *UIMessage {
	clone := *msg
	clone.ReplyTo = nil
	clone.Renderer = clone.Renderer.Clone()
	return &clone
}

func (msg *UIMessage) calculateReplyBuffer(preferences config.UserPreferences, width int) {
	if msg.ReplyTo == nil {
		return
	}
	msg.ReplyTo.CalculateBuffer(preferences, width-1)
}

// BufferGen changes whenever the message is wrapped again, so a layout made from it is out of date.
func (msg *UIMessage) BufferGen() int {
	return msg.bufferGen
}

func (msg *UIMessage) CalculateBuffer(preferences config.UserPreferences, width int) {
	// TODO check preferences (at least disable images and bare message view)
	if msg.bufferedWidth == width {
		return
	}
	msg.Renderer.CalculateBuffer(preferences, width, msg)
	msg.calculateReplyBuffer(preferences, width)
	msg.bufferedWidth = width
	msg.bufferGen++
}

func (msg *UIMessage) DrawReply(screen mauview.Screen) mauview.Screen {
	if msg.ReplyTo == nil {
		return screen
	}
	width, height := screen.Size()
	replyHeight := msg.ReplyTo.Height()
	widget.WriteLineSimpleColor(screen, "In reply to", 1, 0, tcell.ColorGreen)
	name := msg.ReplyTo.GetRawSenderName()
	widget.WriteLineSimpleColor(screen, name, 13, 0, msg.ReplyTo.SenderColor())
	if msg.ReplyRoomName != "" {
		widget.WriteLineSimpleColor(screen, "· in "+msg.ReplyRoomName, 14+runewidth.StringWidth(name), 0, tcell.ColorGray)
	}
	for y := 0; y < 1+replyHeight; y++ {
		screen.SetCell(0, y, tcell.StyleDefault, '▊')
	}
	replyScreen := mauview.NewProxyScreen(screen, 1, 1, width-1, replyHeight)
	msg.ReplyTo.Draw(replyScreen)
	return mauview.NewProxyScreen(screen, 0, replyHeight+1, width, height-replyHeight-1)
}

func (msg *UIMessage) String() string {
	return fmt.Sprintf(`&messages.UIMessage{
    ID="%s", TxnID="%s",
    MsgType="%s", Timestamp=%s,
    Sender={ID="%s", OverrideName="%s", Color=#%X},
    IsService=%t,
    Renderer=%s,
}`,
		msg.ID, msg.TransactionID,
		msg.MsgType, msg.Timestamp.String(),
		msg.Sender, msg.OverrideSenderName, msg.DefaultSenderColor.Hex(),
		msg.IsService, msg.Renderer.String())
}

func (msg *UIMessage) PlainText() string {
	return msg.Renderer.PlainText()
}

// SendFailed: hicli marks our events "not sent" until the server's copy comes back down sync (also after a
// successful synchronous send), so only another SendError text is a failure.
func SendFailed(evt *database.Event) bool {
	return evt != nil && evt.SendError != "" && evt.SendError != "not sent"
}
