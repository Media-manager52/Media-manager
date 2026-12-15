package stremio

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestOrderedFileWriterNeverLetsOlderSnapshotWin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var writer orderedFileWriter
	write := func(version uint64, value string) error {
		return writer.write(version, func() error {
			return writeJSONState(path, map[string]string{"value": value}, 0o600)
		})
	}
	if err := write(2, "newer"); err != nil {
		t.Fatal(err)
	}
	if err := write(1, "older"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]string
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state["value"] != "newer" {
		t.Fatalf("stale snapshot overwrote newer state: %v", state)
	}
}

func TestOrderedFileWriterConcurrentWritesKeepNewestVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var writer orderedFileWriter
	var wg sync.WaitGroup
	for version := uint64(1); version <= 40; version++ {
		wg.Add(1)
		go func(version uint64) {
			defer wg.Done()
			_ = writer.write(version, func() error {
				return writeJSONState(path, map[string]uint64{"version": version}, 0o600)
			})
		}(version)
	}
	wg.Wait()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]uint64
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state["version"] != 40 {
		t.Fatalf("version = %d, want 40", state["version"])
	}
}

func TestOrderedKeyedFileWriterOrdersEachFileSeparately(t *testing.T) {
	dir := t.TempDir()
	var writer orderedKeyedFileWriter
	write := func(key string, version uint64, value string) error {
		return writer.write(key, version, func() error {
			return writeJSONState(filepath.Join(dir, key+".json"), map[string]string{"value": value}, 0o600)
		})
	}
	read := func(key string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, key+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var state map[string]string
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatal(err)
		}
		return state["value"]
	}
	// A newer write of a different file must not suppress a's snapshot.
	if err := write("b", 6, "b6"); err != nil {
		t.Fatal(err)
	}
	if err := write("c", 9, "c9"); err != nil {
		t.Fatal(err)
	}
	if err := write("a", 5, "a5"); err != nil {
		t.Fatal(err)
	}
	if got := read("a"); got != "a5" {
		t.Fatalf("a = %q, want a5", got)
	}
	// An older snapshot of the same file is skipped, a newer one replaces it.
	if err := write("a", 4, "a4"); err != nil {
		t.Fatal(err)
	}
	if got := read("a"); got != "a5" {
		t.Fatalf("a after stale write = %q, want a5", got)
	}
	if err := write("a", 7, "a7"); err != nil {
		t.Fatal(err)
	}
	if got := read("a"); got != "a7" {
		t.Fatalf("a after newer write = %q, want a7", got)
	}
}

func TestPlaybackHistorySnapshotsStayOrdered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.loaded = true

	tracker.mu.Lock()
	tracker.history = append(tracker.history, PlaybackSession{ID: "a", Viewer: "Liv", StartedAt: now})
	tracker.dirty = true
	first := tracker.queueHistoryLocked(now)
	tracker.history = append([]PlaybackSession{{ID: "b", Viewer: "Far", StartedAt: now}}, tracker.history...)
	tracker.dirty = true
	second := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()

	// The newer snapshot is written first; the delayed older write must not
	// replace it.
	tracker.writeHistory(second)
	tracker.writeHistory(first)

	reloaded := newPlaybackTracker(path)
	_, history := reloaded.snapshot()
	if len(history) != 2 {
		t.Fatalf("saved history = %+v, want 2 rows", history)
	}
}

func TestPlaybackHistoryConcurrentSnapshotsKeepEveryRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.loaded = true
	const writers = 30
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tracker.mu.Lock()
			tracker.history = append(tracker.history, PlaybackSession{ID: fmt.Sprintf("row-%02d", i), Viewer: "Liv", StartedAt: now})
			tracker.dirty = true
			write := tracker.queueHistoryLocked(now)
			tracker.mu.Unlock()
			tracker.writeHistory(write)
		}(i)
	}
	wg.Wait()
	// A final snapshot expresses the complete in-memory state.
	tracker.mu.Lock()
	tracker.dirty = true
	final := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()
	tracker.writeHistory(final)
	reloaded := newPlaybackTracker(path)
	_, history := reloaded.snapshot()
	if len(history) != writers {
		t.Fatalf("saved history has %d rows, want %d", len(history), writers)
	}
}

func TestUsenetHealthSnapshotsStayOrdered(t *testing.T) {
	dir := t.TempDir()
	u := &usenetService{
		a:          &addon{cfg: config{UsenetStateDir: dir}},
		healthPath: filepath.Join(dir, "release-health.json"),
		blocked:    map[string]time.Time{},
		dead:       map[string]time.Time{},
		probed:     map[string]time.Time{},
	}
	now := time.Now()
	u.mu.Lock()
	u.blocked["one"] = now
	firstVersion, first := u.queueHealthLocked()
	u.blocked["two"] = now
	secondVersion, second := u.queueHealthLocked()
	u.mu.Unlock()
	u.writeHealth(secondVersion, second)
	u.writeHealth(firstVersion, first)

	raw, err := os.ReadFile(u.healthPath)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Blocked map[string]time.Time `json:"blocked"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Blocked) != 2 || state.Blocked["one"].IsZero() || state.Blocked["two"].IsZero() {
		t.Fatalf("saved health = %+v", state.Blocked)
	}
}

func TestUsenetHealthConcurrentWritesKeepEveryBlock(t *testing.T) {
	dir := t.TempDir()
	u := &usenetService{
		a:          &addon{cfg: config{UsenetStateDir: dir}},
		healthPath: filepath.Join(dir, "release-health.json"),
		blocked:    map[string]time.Time{},
		dead:       map[string]time.Time{},
		probed:     map[string]time.Time{},
	}
	const writers = 25
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			u.mu.Lock()
			u.blocked[fmt.Sprintf("release-%02d", i)] = time.Now()
			version, snapshot := u.queueHealthLocked()
			u.mu.Unlock()
			u.writeHealth(version, snapshot)
		}(i)
	}
	wg.Wait()
	u.mu.Lock()
	version, snapshot := u.queueHealthLocked()
	u.mu.Unlock()
	u.writeHealth(version, snapshot)

	raw, err := os.ReadFile(u.healthPath)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Blocked map[string]time.Time `json:"blocked"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Blocked) != writers {
		t.Fatalf("saved health has %d blocks, want %d", len(state.Blocked), writers)
	}
}

func TestUFCCacheConcurrentStorePersistsAllArtwork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ufc-artwork.json")
	cache := &ufcCache{path: path}
	const events = 20
	var wg sync.WaitGroup
	for i := 0; i < events; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cache.store(fmt.Sprintf("2026-12-%02d", i+1), ufcArtwork{Poster: fmt.Sprintf("https://img/%d.jpg", i)})
		}(i)
	}
	wg.Wait()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]ufcArtwork
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != events {
		t.Fatalf("saved artwork has %d events, want %d", len(saved), events)
	}
}

func TestUsenetWatchHistorySnapshotsStayOrdered(t *testing.T) {
	dir := t.TempDir()
	u := &usenetService{a: &addon{cfg: config{UsenetStateDir: dir}}}
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	u.mu.Lock()
	u.history.Entries = append(u.history.Entries, watchEntry{Kind: "movie", IMDb: "tt0000001", Title: "One", PlayedAt: now})
	firstVersion, first := u.queueWatchHistoryLocked()
	u.history.Entries = append([]watchEntry{{Kind: "movie", IMDb: "tt0000002", Title: "Two", PlayedAt: now}}, u.history.Entries...)
	secondVersion, second := u.queueWatchHistoryLocked()
	u.mu.Unlock()
	u.writeWatchHistory(secondVersion, second)
	u.writeWatchHistory(firstVersion, first)

	raw, err := os.ReadFile(u.historyPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved watchHistory
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Entries) != 2 || saved.Entries[0].Title != "Two" {
		t.Fatalf("saved watch history = %+v", saved.Entries)
	}
}

func TestChoiceRecordSnapshotsStayOrdered(t *testing.T) {
	dir := t.TempDir()
	u := &usenetService{a: &addon{cfg: config{UsenetStateDir: dir}}, streams: map[string]*preparedStream{}}
	id := "11111111-1111-4111-8111-111111111111"
	record := &preparedStream{URL: "/nuvio/first/movie.mkv", At: time.Now()}
	u.mu.Lock()
	u.streams[id] = record
	first := u.queueRecordLocked(id, record)
	record.URL = "/nuvio/second/movie.mkv"
	second := u.queueRecordLocked(id, record)
	u.mu.Unlock()
	u.writeRecord(second)
	u.writeRecord(first)

	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.URL != "/nuvio/second/movie.mkv" {
		t.Fatalf("saved record URL = %q", saved.URL)
	}
}

func TestBoxingSnapshotIsolation(t *testing.T) {
	now := time.Now()
	cache := &boxingCache{days: map[string]boxingDay{
		"2026-12-15": {Fetched: now, Fights: []boxingFight{{ID: "1", Name: "A vs. B"}}},
	}}
	version, snapshot := cache.queueSnapshotLocked()
	cache.days["2026-12-15"].Fights[0].Streams = 3
	if got := snapshot["2026-12-15"].Fights[0].Streams; got != 0 {
		t.Fatalf("snapshot shares the mutable fight slice: streams = %d", got)
	}
	path := filepath.Join(t.TempDir(), "boxing-days.json")
	cache.path = path
	cache.writeDays(version, snapshot)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]boxingDay
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved["2026-12-15"].Fights) != 1 || saved["2026-12-15"].Fights[0].Name != "A vs. B" {
		t.Fatalf("saved fights = %+v", saved)
	}
}
