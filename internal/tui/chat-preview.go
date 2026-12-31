package tui

import (
	"strings"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
)

// maxPreviewBytes is how much of a message the one-line preview looks at; messages can be 60 KB long.
const maxPreviewBytes = 400

// chatPreview is the chat list's one-line form of a chat's last message: "You: see you", "Arjun: Photo" in a group.
func (list *RoomList) chatPreview(entry *store.RoomListEntry) string {
	if entry.PreviewEvent == nil || list.parent.matrix == nil {
		return ""
	}
	room := list.parent.matrix.GetRoom(entry.RoomID)
	if room == nil {
		return ""
	}
	// Looked up again: the entry keeps the event as it was when the list last changed, before an edit or deletion.
	evt := room.GetEventByRowID(entry.PreviewEvent.RowID)
	if evt == nil {
		evt = entry.PreviewEvent
	}
	cleared := room.ClearState()
	if hiddenByClear(evt, cleared.At()) || cleared.IsHidden(evt.ID) {
		return ""
	}
	text := previewText(evt)
	if text == "" {
		return ""
	}
	return previewSender(evt, entry.PreviewSender, room.OwnUserID(), isGroup(room)) + text
}

// isGroup says whether a chat has more than one other person in it.
func isGroup(room *store.RoomStore) bool {
	meta := room.Meta.Current()
	return meta != nil && meta.LazyLoadSummary != nil && len(meta.LazyLoadSummary.Heroes) > 1
}

// previewSender is "You: " for your messages, the first name in groups, and nothing in a chat with one person.
func previewSender(evt, member *database.Event, own id.UserID, group bool) string {
	if evt.Sender == own {
		return "You: "
	} else if !group || member == nil {
		return ""
	}
	content, ok := member.GetMautrixContent().Parsed.(*event.MemberEventContent)
	if !ok {
		return ""
	}
	name := strings.Fields(content.Displayname)
	if len(name) == 0 {
		return ""
	}
	return name[0] + ": "
}

// previewText describes a message in one line, without its sender.
func previewText(evt *database.Event) string {
	if evt.RedactedBy != "" {
		return "Message deleted"
	}
	switch evt.GetType() {
	case event.EventSticker:
		return "Sticker"
	case event.EventUnstablePollStart:
		return "Poll"
	}
	// AsMessage never returns nil: anything else is an empty message.
	content := evt.GetMautrixContent().AsMessage()
	switch content.MsgType {
	case event.MsgImage:
		if content.Info != nil && content.Info.MimeType == "image/gif" {
			return withCaption("GIF", content)
		}
		return withCaption("Photo", content)
	case event.MsgVideo:
		if content.Info != nil && content.Info.MauGIF {
			return withCaption("GIF", content)
		}
		return withCaption("Video", content)
	case event.MsgAudio:
		if content.MSC3245Voice != nil {
			return "Voice message"
		}
		return withCaption("Audio", content)
	case event.MsgFile:
		if name := oneLine(content.GetFileName()); name != "" {
			return name
		}
		return "File"
	case event.MsgLocation:
		return "Location"
	}
	return oneLine(content.Body)
}

func withCaption(kind string, content *event.MessageEventContent) string {
	if caption := oneLine(content.GetCaption()); caption != "" {
		return kind + " · " + caption
	}
	return kind
}

// oneLine puts text on one line, cut to what a preview can need.
func oneLine(text string) string {
	if len(text) > maxPreviewBytes {
		text = strings.ToValidUTF8(text[:maxPreviewBytes], "")
	}
	return strings.Join(strings.Fields(text), " ")
}
