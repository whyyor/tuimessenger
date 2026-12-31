package tui

import (
	"time"

	"github.com/whyyor/tuimessenger/internal/tui/messages"
)

// The chat is laid out again on every redraw (keys, typing, receipts…), which made long chats slow: every message
// was measured again each time. A message's layout only depends on the inputs in layoutKey, so it's reused while
// they're unchanged, and only new or changed messages are laid out.

// layoutKey is everything layoutBubble's result depends on.
type layoutKey struct {
	width        int
	gen          int // the message's wrap generation: changes when its text or image is wrapped again
	isDM         bool
	flat         bool
	afterService bool
	panels       bool
	selected     bool
	offer        bool
	prev         *messages.UIMessage
	meta         string
	reactions    string
	thread       *threadLine
}

// cachedLayout is one message's cache entry: its small print, and its layout with what it was made from.
type cachedLayout struct {
	meta cachedMeta
	key  layoutKey
	lay  *bubbleLayout
}

// cachedMeta is a message's small print and how long it stays true ("5m" until the next minute).
type cachedMeta struct {
	text     string
	until    time.Time
	style    string
	selected bool
	edited   bool
	deleted  bool
}

// layoutBubbleCached is layoutBubble, reusing the last layout of msg when nothing it depends on changed.
func (view *MessageView) layoutBubbleCached(msg *messages.UIMessage, width int, isDM bool, prev *messages.UIMessage, afterService bool, now time.Time) *bubbleLayout {
	if msg.IsService {
		return view.layoutBubble(msg, width, isDM, prev, afterService)
	}
	msg.IsSelected = view.selected != 0 && msg.RowID == view.selected
	msg.CalculateBuffer(view.config.Preferences, view.innerMax(width)) // cheap when the width is unchanged
	c := view.layoutCache[msg]
	if c == nil {
		if view.layoutCache == nil {
			view.layoutCache = make(map[*messages.UIMessage]*cachedLayout)
		}
		c = &cachedLayout{}
		view.layoutCache[msg] = c
	}
	key := layoutKey{
		width: width, gen: msg.BufferGen(), isDM: isDM, flat: view.flat, afterService: afterService, panels: view.panels(),
		selected: msg.IsSelected, offer: view.offersReply(msg), prev: prev, meta: view.metaCached(&c.meta, msg, now),
		reactions: messages.FormatReactions(msg.Event.Reactions), thread: view.threads[msg.ID],
	}
	if c.lay == nil || c.key != key {
		c.key, c.lay = key, view.layoutBubbleMeta(msg, width, isDM, prev, afterService, &key.meta)
	}
	return c.lay
}

// metaCached is bubbleMeta without formatting the time again while the text can't have changed.
func (view *MessageView) metaCached(c *cachedMeta, msg *messages.UIMessage, now time.Time) string {
	style := view.config.Preferences.TimestampStyle
	edited, deleted := msg.LastEditRef != nil, msg.RedactedBy != ""
	if !(now.Before(c.until) && c.style == style && c.selected == msg.IsSelected && c.edited == edited && c.deleted == deleted) {
		*c = cachedMeta{text: view.bubbleMetaAt(msg, now), until: metaValidUntil(msg.Time(), style, now),
			style: style, selected: msg.IsSelected, edited: edited, deleted: deleted}
	}
	return c.text
}

// metaValidUntil is when formatBubbleTime's text for a message sent at sent next changes.
func metaValidUntil(sent time.Time, style string, now time.Time) time.Time {
	if style == "absolute" || style == "off" {
		return now.Add(24 * time.Hour) // doesn't change with time; still refreshed now and then
	}
	diff := now.Sub(sent)
	step := 24 * time.Hour
	switch {
	case diff < time.Hour:
		step = time.Minute
	case diff < 24*time.Hour:
		step = time.Hour
	}
	// The next multiple of step after diff, as formatRelative rounds down.
	return sent.Add((diff/step + 1) * step)
}

// pruneLayoutCaches drops entries of messages no longer shown (re-parsed or gone), once there are many of them.
func (view *MessageView) pruneLayoutCaches(shown map[*messages.UIMessage]*bubbleLayout) {
	if len(view.layoutCache) > 2*len(shown)+64 {
		for msg := range view.layoutCache {
			if _, ok := shown[msg]; !ok {
				delete(view.layoutCache, msg)
			}
		}
	}
}
