package tui

import (
	"testing"
	"time"

	"maunium.net/go/mautrix/id"
)

func TestSelectEventSelectsLoadedMessage(t *testing.T) {
	view, room := bubbleView(t)
	now := time.Now()
	liveSync(room, burstEvt(room, 1, burstSender, now, "a"), burstEvt(room, 2, burstSender, now, "b"),
		burstEvt(room, 3, burstSender, now, "c"))

	if !view.SelectEvent("$e2:x") {
		t.Fatal("a loaded message wasn't found")
	}
	if view.selected != 2 || !view.followSelection {
		t.Errorf("selected row %d, follow %v; want row 2 and a scroll on the next draw", view.selected, view.followSelection)
	}
	view.followSelection = false
	if view.SelectEvent("$older:x") {
		t.Error("a message that isn't loaded was found")
	}
	if view.selected != 2 || view.followSelection {
		t.Error("a miss changed the selection")
	}
}

func TestTimelineHas(t *testing.T) {
	_, room := bubbleView(t)
	liveSync(room, burstEvt(room, 1, burstSender, time.Now(), "a"))
	tl := *room.TimelineCache.Current()
	if !timelineHas(tl, "$e1:x") || timelineHas(tl, id.EventID("$e2:x")) {
		t.Error("timelineHas got the loaded event wrong")
	}
}
