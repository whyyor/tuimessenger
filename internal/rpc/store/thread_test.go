package store

import (
	"testing"

	"go.mau.fi/util/jsontime"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
)

func TestThreadEvents(t *testing.T) {
	room := NewRoomStore(&Store{}, &database.Room{ID: "!r:x"})
	evt := func(row int, evtID, root id.EventID, ts int64) *database.Event {
		e := &database.Event{RowID: database.EventRowID(row), ID: evtID, Timestamp: jsontime.UMInt(ts), RelatesTo: root}
		if root != "" {
			e.RelationType = event.RelThread
		}
		return e
	}
	before := room.TimelineCache.Current()
	// The first message's time can be off (a local clock); it's still first.
	room.ApplyThread([]*database.Event{evt(3, "$b", "$root", 30), evt(2, "$a", "$root", 20), evt(1, "$root", "", 25), evt(4, "$other", "$x", 5)})
	if room.TimelineCache.Current() == before {
		t.Error("the chat isn't told to draw again")
	}
	var got string
	for _, e := range room.ThreadEvents("$root") {
		got += string(e.ID)
	}
	if got != "$root$a$b" {
		t.Errorf("thread: %s", got)
	}
	// An event that's already here is kept: it may be newer than the fetched copy.
	kept := room.GetEventByID("$a")
	room.ApplyThread([]*database.Event{evt(2, "$a", "$root", 20)})
	if room.GetEventByID("$a") != kept {
		t.Error("replaced a loaded event")
	}
}
