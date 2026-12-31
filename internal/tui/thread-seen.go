package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/tui/debug"
)

// threadSeenStore remembers how far you've read each thread, in threads.json next to terminal.yaml, for "2 new".
type threadSeenStore struct {
	mu     sync.Mutex
	saveMu sync.Mutex
	path   string
	data   threadSeenData
}

type threadSeenData struct {
	// Since is when tuimessenger first kept track: replies before it aren't new.
	Since int64                `json:"since"`
	Seen  map[id.EventID]int64 `json:"seen"`
}

var threadSeen = &threadSeenStore{}

// use loads the save file; an empty dir keeps it in memory only.
func (s *threadSeenStore) use(dir string) {
	s.mu.Lock()
	if s.path != "" || dir == "" {
		s.mu.Unlock()
		return
	}
	s.path = filepath.Join(dir, "threads.json")
	if data, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(data, &s.data)
	}
	first := s.data.Since == 0
	if first {
		s.data.Since = time.Now().UnixMilli()
	}
	s.mu.Unlock()
	if first {
		s.save()
	}
}

// at is the time of the newest reply you've seen in a thread.
func (s *threadSeenStore) at(root id.EventID) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.UnixMilli(max(s.data.Since, s.data.Seen[root]))
}

// mark records a thread as read up to ts; false if it already was.
func (s *threadSeenStore) mark(root id.EventID, ts time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ts.UnixMilli() <= max(s.data.Since, s.data.Seen[root]) {
		return false
	}
	if s.data.Seen == nil {
		s.data.Seen = map[id.EventID]int64{}
	}
	s.data.Seen[root] = ts.UnixMilli()
	return true
}

func (s *threadSeenStore) save() {
	defer debug.Recover()
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	path := s.path
	raw, _ := json.Marshal(&s.data)
	s.mu.Unlock()
	if path == "" {
		return
	}
	tmp := path + ".tmp"
	err := os.WriteFile(tmp, raw, 0o600)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		debug.Print("Failed to save read threads:", err)
	}
}
