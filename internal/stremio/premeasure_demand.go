package stremio

import (
	"encoding/json"
	"sort"
	"time"
)

// Rank within a phase. A reload loop counts once per viewer and day.
// No viewer identity is copied to the model or the owner's decision log.
func (u *usenetService) prioritizeDemand(films []premeasureFilm, indexes []int, now time.Time) {
	if len(indexes) < 2 {
		return
	}
	demand := map[string]int{}
	since := now.Add(-14 * 24 * time.Hour)
	scanSelectionLines(u.premeasurePath("first-lists.jsonl"), func(line []byte) {
		var record firstListRecord
		if json.Unmarshal(line, &record) == nil && record.FirstToday && record.At.After(since) && !record.At.After(now) {
			demand[record.IMDb]++
		}
	})
	u.mu.Lock()
	for _, entry := range u.history.Entries {
		if entry.PlayedAt.After(since) && !entry.PlayedAt.After(now) {
			demand[entry.IMDb]++
		}
	}
	u.mu.Unlock()
	sort.SliceStable(indexes, func(i, j int) bool {
		a, b := films[indexes[i]], films[indexes[j]]
		if a.Phase != b.Phase {
			return a.Phase < b.Phase
		}
		return demand[a.ID] > demand[b.ID]
	})
}

// A title may already be in the nightly queue when a list opens. Keep just
// one speculative owner per profile and episode. An explicit play never waits.
func (m *measureState) start(t target) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy == nil {
		m.busy = map[target]bool{}
	}
	if m.busy[t] {
		return false
	}
	m.busy[t] = true
	return true
}

func (m *measureState) finish(t target) {
	m.mu.Lock()
	delete(m.busy, t)
	m.mu.Unlock()
}
