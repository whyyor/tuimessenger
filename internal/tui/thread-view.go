package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"go.mau.fi/util/ptr"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/hicli/jsoncmd"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

// threadHeaderHeight is the title row and the blank row under it.
const threadHeaderHeight = 2

// openThread is a thread shown beside the chat, or in its place in a narrow window.
type openThread struct {
	root    id.EventID
	content *MessageView
	opened  time.Time
	// alsoSend sends the next reply to the chat too (Ctrl+o).
	alsoSend bool
}

// threadsOnly reports whether replying always means a thread here: Slack has no quotes.
func (view *RoomView) threadsOnly() bool {
	return view.Room != nil && view.Room.BridgeID() == "slack"
}

// threadOf is the thread a message starts or is in; "" if none.
func (view *RoomView) threadOf(msg *messages.UIMessage) id.EventID {
	if msg == nil || msg.Event == nil {
		return ""
	}
	if root := msg.ThreadRoot(); root != "" {
		return root
	}
	if line := view.content.threads[msg.ID]; line != nil {
		return line.root
	}
	return ""
}

// OpenThread shows a thread beside the chat (in its place in a narrow window), and moves to its message box.
func (view *RoomView) OpenThread(root id.EventID) {
	if root == "" || strings.HasPrefix(string(root), "~") || view.thread != nil && view.thread.root == root {
		return // "~": still being sent, so there's nothing to reply to yet
	}
	if view.side != nil && view.side.root == root {
		view.focusThread()
		return
	}
	content := NewMessageView(view)
	content.thread = root
	content.newSince = threadSeen.at(root)
	view.side = &openThread{root: root, content: content, opened: time.Now()}
	view.swapComposer(view.side)
	go view.loadThread(root)
	view.parent.MarkRead(view)
}

// CloseThread goes back to the chat, where you left it.
func (view *RoomView) CloseThread() {
	view.side, view.split = nil, false // the next redraw is too late: marking read looks at both
	if view.thread != nil {
		view.swapComposer(nil)
	}
	RequestRepaint()
	view.parent.MarkRead(view)
}

// swapComposer switches between the chat (nil) and a thread; each keeps what you were typing in it.
func (view *RoomView) swapComposer(to *openThread) {
	view.StopSelecting()
	if view.editing != nil {
		view.SetEditing(nil)
	}
	view.keepDraft()
	view.thread = to
	view.replying, view.replyingName = nil, ""
	view.restoring = true
	view.setComposer("", 0)
	view.restoring = false
	view.restoreDraft()
	view.syncPlaceholder()
	view.input.Focus()
	RequestRepaint()
}

const threadPlaceholder = "Reply in thread…"

func (view *RoomView) syncPlaceholder() {
	text := view.placeholder
	if view.thread != nil {
		text = threadPlaceholder
	}
	view.input.SetPlaceholder(text)
}

// draftKey is where this message box's draft is kept: the chat's, or the open thread's own.
func (view *RoomView) draftKey() id.RoomID {
	if view.thread != nil {
		return view.threadDraftKey(view.thread)
	}
	return view.Room.ID
}

func (view *RoomView) threadDraftKey(t *openThread) id.RoomID {
	return view.Room.ID + "/" + id.RoomID(t.root)
}

const threadLoadTimeout = 30 * time.Second

// loadThread gets the part of a thread that's older than the loaded timeline from the backend.
func (view *RoomView) loadThread(root id.EventID) {
	defer debug.Recover()
	api := view.parent.matrix
	if api == nil || api.API == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), threadLoadTimeout)
	defer cancel()
	related := func(evtID id.EventID, rel event.RelationType) []*database.Event {
		evts, err := api.GetRelatedEvents(ctx, &jsoncmd.GetRelatedEventsParams{RoomID: view.Room.ID, EventID: evtID, RelationType: rel})
		if err != nil {
			debug.Print("Failed to load thread", root, err)
		}
		return evts
	}
	evts := related(root, event.RelThread)
	if view.Room.GetEventByID(root) == nil {
		if evt, err := api.GetEvent(ctx, &jsoncmd.GetEventParams{RoomID: view.Room.ID, EventID: root}); err != nil {
			debug.Print("Failed to load the first message of thread", root, err)
		} else if evt != nil {
			evts = append(evts, evt)
		}
	}
	var edits []*database.Event
	for _, evt := range evts {
		if evt.LastEditRowID != 0 && view.Room.GetEventByRowID(evt.LastEditRowID) == nil {
			edits = append(edits, related(evt.ID, event.RelReplace)...)
		}
	}
	view.Room.ApplyThread(append(edits, evts...))
	view.requestRender()
}

// selectInThread opens the thread a message is folded into and selects it there; false if it isn't in one.
func (view *RoomView) selectInThread(evt *database.Event) bool {
	if evt == nil || evt.ThreadRoot() == "" || evt.AlsoInChat() || view.thread != nil {
		return false
	}
	view.OpenThread(evt.ThreadRoot())
	view.selecting = true
	view.selectReason = SelectReply
	view.selectContent = ""
	view.input.Blur()
	view.MessageView().FocusRow(evt.RowID)
	return true
}

// loadOlder loads older messages of the chat; a thread is loaded whole when it's opened.
func (view *RoomView) loadOlder(content *MessageView) {
	if content.thread == "" {
		go view.parent.LoadHistory(view.Room.ID)
	}
}

// markThreadRead records the open thread as read, and tells the network if mode allows it.
func (view *RoomView) markThreadRead(mode readMode) {
	side := view.side
	if side == nil {
		return
	}
	root := side.root
	evts := view.Room.ThreadEvents(root)
	var last *database.Event
	for _, evt := range slices.Backward(evts) {
		if evt.ID != root && evt.Sender != view.Room.OwnUserID() && strings.HasPrefix(string(evt.ID), "$") {
			last = evt
			break
		}
	}
	if last == nil || !threadSeen.mark(root, last.Timestamp.Time) {
		return
	}
	go threadSeen.save()
	if mode != readPublic {
		return
	}
	req := &jsoncmd.MarkReadParams{RoomID: view.Room.ID, EventID: last.ID, ReceiptType: event.ReceiptTypeRead, ThreadID: root}
	go func() {
		defer debug.Recover()
		if err := view.parent.matrix.MarkRead(context.TODO(), req); err != nil {
			debug.Print("Failed to mark thread read:", err)
		}
	}()
}

// chatUnseen reports whether something came in outside the open thread since you opened it while the chat isn't on
// screen, so it must stay unread.
func (view *RoomView) chatUnseen() bool {
	timeline := view.Room.TimelineCache.Current()
	if view.thread == nil || view.split || timeline == nil {
		return false
	}
	for _, evt := range slices.Backward(*timeline) {
		if !evt.Timestamp.After(view.thread.opened) {
			return false
		}
		switch evt.GetType() {
		case event.EventMessage, event.EventSticker, event.EventEncrypted:
			if evt.ThreadRoot() != view.thread.root && evt.Sender != view.Room.OwnUserID() && evt.RelationType != event.RelReplace {
				return true
			}
		}
	}
	return false
}

// broadcastKey is how bridges are told to send a thread reply to the chat as well.
const broadcastKey = "com.beeper.broadcast_outside_thread"

// sendTo is what a new message answers.
type sendTo struct {
	relatesTo *event.RelatesTo
	extra     map[string]any
}

// threadRelation is what makes a message a reply in the open thread (nil in the chat).
func (view *RoomView) threadRelation() (to sendTo) {
	t := view.thread
	if t == nil {
		return
	}
	last := t.root
	for _, evt := range slices.Backward(view.Room.ThreadEvents(t.root)) {
		if strings.HasPrefix(string(evt.ID), "$") {
			last = evt.ID
			break
		}
	}
	to.relatesTo = (&event.RelatesTo{}).SetThread(t.root, last)
	if t.alsoSend {
		to.extra = map[string]any{broadcastKey: true}
	}
	return
}

// takeReply is what the next message answers: the open thread, the message being replied to, or nothing. It's used up.
func (view *RoomView) takeReply() sendTo {
	to := view.threadRelation()
	if view.thread != nil {
		view.thread.alsoSend = false
	}
	if evt := view.replying; evt != nil {
		view.replying = nil
		if to.relatesTo == nil {
			to.relatesTo = &event.RelatesTo{}
			if view.threadsOnly() {
				root := evt.ThreadRoot()
				if root == "" {
					root = evt.ID
				}
				to.relatesTo.SetThread(root, evt.ID)
				return to
			}
		}
		to.relatesTo.SetReplyTo(evt.ID)
	}
	return to
}

// onThreadKey handles the open thread's own keys, before the ones that work everywhere.
func (view *RoomView) onThreadKey(event mauview.KeyEvent) bool {
	if view == nil || view.thread == nil || view.selecting || view.picker != nil || view.search != nil || view.info != nil {
		return false
	}
	if view.config.Keybindings.Room[keyOf(event)] != "also_send" {
		return false
	}
	view.thread.alsoSend = !view.thread.alsoSend
	return true
}

func (view *RoomView) chatName() string {
	if meta := view.Room.Meta.Current(); meta != nil {
		return ptr.Val(meta.Name)
	}
	return ""
}

// drawThreadHeader draws "Thread #channel" with how to leave on the right.
func (view *RoomView) drawThreadHeader(screen mauview.Screen, width int) {
	dim := tcell.StyleDefault.Foreground(ColorStatusText)
	widget.WriteLine(screen, mauview.AlignLeft, "Thread", 2, 0, max(width-2, 0), tcell.StyleDefault.Bold(true))
	const leave = "esc ✕"
	x := width - 1 - runewidth.StringWidth(leave)
	widget.WriteLine(screen, mauview.AlignLeft, runewidth.Truncate(view.chatName(), max(x-11, 0), "…"), 9, 0, max(x-10, 0), dim)
	if x > 9 {
		widget.WriteLine(screen, mauview.AlignLeft, leave, x, 0, width-x, dim)
	}
}

// drawAlsoSend draws "○ also send to #channel  ctrl+o" under the message box.
func (view *RoomView) drawAlsoSend(screen mauview.Screen, t *openThread, x, y, width int) {
	style, mark := tcell.StyleDefault.Foreground(ColorStatusText), "○"
	if t.alsoSend {
		style, mark = tcell.StyleDefault.Foreground(ColorComposerBar), "●"
	}
	name := view.chatName()
	if name == "" || view.content.isDM() {
		name = "the chat"
	}
	text := fmt.Sprintf("%s also send to %s", mark, name)
	if key := keyHint(view.config.Keybindings.Room, "also_send"); key != "" {
		text += "  " + strings.ToLower(key)
	}
	widget.WriteLine(screen, mauview.AlignLeft, runewidth.Truncate(text, max(width, 0), "…"), x, y, max(width, 0), style)
}
