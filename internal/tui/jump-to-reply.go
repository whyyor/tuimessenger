package tui

import (
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/tui/debug"
	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// JumpToReply selects the message the selected reply quotes, loading older history first when it isn't loaded.
func (view *RoomView) JumpToReply(selected *messages.UIMessage) {
	if selected == nil || selected.GetReplyTo() == "" {
		view.AddServiceMessage("That message isn't a reply")
		return
	}
	target := selected.GetReplyTo()
	if roomID := selected.GetReplyToRoom(); roomID != "" && roomID != view.Room.ID {
		view.AddServiceMessage("The original message is in another chat")
		return
	}
	msgView := view.MessageView()
	if view.selectInThread(view.Room.GetEventByID(target)) {
		return
	}
	if msgView.SelectEvent(target) {
		RequestRepaint()
		return
	}
	if view.thread != nil {
		view.AddServiceMessage("The original message isn't in this thread")
		return
	}
	go func() {
		defer debug.Recover()
		roomID := view.Room.ID
		loading := make(chan struct{})
		go view.parent.animateLoading(roomID, loading)
		view.parent.loadHistoryUntil(roomID, func(tl []*database.Event) bool { return timelineHas(tl, target) })
		close(loading)
		// The user may have left the chat or visual mode while older messages loaded.
		if view.parent.currentRoom != view || !view.selecting {
			return
		}
		if msgView.SelectEvent(target) {
			RequestRepaint()
			return
		}
		view.AddServiceMessage("The original message isn't loaded: it's older than this chat's history, or hidden")
	}()
}

// timelineHas reports whether the timeline holds the event, hidden or not.
func timelineHas(tl []*database.Event, evtID id.EventID) bool {
	for _, evt := range tl {
		if evt.ID == evtID {
			return true
		}
	}
	return false
}
