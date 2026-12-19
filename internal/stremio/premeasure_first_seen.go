package stremio

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// firstListRecord is one kids movie list built for a viewer: whether it had
// at least one ready upload with measured Danish speech (or a library file
// with Danish speech) when it was shown.
type firstListRecord struct {
	At            time.Time `json:"at"`
	Viewer        string    `json:"viewer"`
	IMDb          string    `json:"imdb"`
	FirstToday    bool      `json:"first_today"`
	ReadyDanish   bool      `json:"ready_danish"`
	LibraryDanish bool      `json:"library_danish"`
	Premeasured   bool      `json:"premeasured"`
	MeasureSet    bool      `json:"measure_set"`
}

// firstListsSummary counts the first lists of the day (per viewer and film).
type firstListsSummary struct {
	Opened                 int `json:"opened"`
	WithReadyDanish        int `json:"with_ready_danish"`
	PremeasuredOpened      int `json:"premeasured_opened"`
	PremeasuredReadyDanish int `json:"premeasured_with_ready_danish"`
	MeasureSetOpened       int `json:"measure_set_opened"`
	MeasureSetReadyDanish  int `json:"measure_set_with_ready_danish"`
}

// noteList records a freshly built kids movie list (first-lists.jsonl).
//
// The time and the day's first-list mark are taken at once; reading the
// mount and writing the record are left to the returned function, which the
// stream answer does not wait for.
func (u *usenetService) noteList(ctx context.Context, t target, streams []map[string]any, libraryDanish bool) func() {
	viewer := viewerFrom(ctx).Name
	now := time.Now()
	day := now.In(copenhagen).Format("2006-01-02")
	u.loadFirstSeen(day)
	u.premeasured.mu.Lock()
	if len(u.premeasured.firstSeen) >= 4096 {
		u.premeasured.firstSeen = map[string]bool{}
	}
	seenKey := viewer + "|" + t.IMDb + "|" + day
	first := !u.premeasured.firstSeen[seenKey]
	u.premeasured.firstSeen[seenKey] = true
	_, premeasured := u.premeasured.films[t.IMDb]
	u.premeasured.mu.Unlock()
	record := firstListRecord{At: now.UTC(), Viewer: viewer, IMDb: t.IMDb, FirstToday: first, LibraryDanish: libraryDanish, Premeasured: premeasured, MeasureSet: u.inMeasureSet(t.IMDb)}
	return func() {
		record.ReadyDanish = libraryDanish || u.listHasReadyDanish(streams)
		if err := u.appendPremeasureLine("first-lists.jsonl", record, firstListsMaxBytes); err != nil {
			logf("premeasure: could not record a list: %v", err)
		}
	}
}

// listHasReadyDanish reports a card whose own measured file has Danish
// speech and is ready on the mount.
func (u *usenetService) listHasReadyDanish(streams []map[string]any) bool {
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) {
			continue
		}
		info := u.choice(id)
		if !info.measured || !info.danishAudio || info.unreadable || info.needsDolbyVision || u.isBlocked(info.healthKey) || releaseBannedFor(info.target, info.title) || releaseFailedFor(info.target, info.title) {
			continue
		}
		var raw string
		var ok bool
		if info.seasonPack {
			raw, ok = u.packedEpisode(info)
		} else {
			raw, ok = u.preparedFor(info.title)
		}
		if ok && (info.measuredPath == "" || measuredUpload(info.measuredPath, raw, info.seasonPack)) && u.validPrepared(raw) {
			return true
		}
	}
	return false
}

// loadFirstSeen fills, once per process, the first lists already recorded
// today, so a restart does not count them again.
func (u *usenetService) loadFirstSeen(day string) {
	u.premeasured.mu.Lock()
	loaded := u.premeasured.firstSeen != nil
	u.premeasured.mu.Unlock()
	if loaded {
		return
	}
	seen := map[string]bool{}
	if file, err := os.Open(u.premeasurePath("first-lists.jsonl")); err == nil {
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			var record firstListRecord
			if json.Unmarshal(scanner.Bytes(), &record) == nil && record.At.In(copenhagen).Format("2006-01-02") == day {
				seen[record.Viewer+"|"+record.IMDb+"|"+day] = true
			}
		}
		file.Close()
	}
	u.premeasured.mu.Lock()
	if u.premeasured.firstSeen == nil {
		u.premeasured.firstSeen = seen
	}
	u.premeasured.mu.Unlock()
}

// firstListsSince counts the day's first lists recorded since a moment.
func (u *usenetService) firstListsSince(since time.Time) firstListsSummary {
	var summary firstListsSummary
	file, err := os.Open(u.premeasurePath("first-lists.jsonl"))
	if err != nil {
		return summary
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var record firstListRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil || record.At.Before(since) || !record.FirstToday {
			continue
		}
		summary.Opened++
		if record.ReadyDanish {
			summary.WithReadyDanish++
		}
		if record.Premeasured {
			summary.PremeasuredOpened++
			if record.ReadyDanish {
				summary.PremeasuredReadyDanish++
			}
		}
		if record.MeasureSet {
			summary.MeasureSetOpened++
			if record.ReadyDanish {
				summary.MeasureSetReadyDanish++
			}
		}
	}
	return summary
}
