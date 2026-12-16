package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

func TestOrderedFileWriterConfirmedWriteRequiresDurableSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var writer orderedFileWriter
	if err := writer.write(2, func() error { return errors.New("disk full") }); err == nil {
		t.Fatal("failed newer snapshot reported success")
	}
	if err := writer.writeConfirmed(1, func() error {
		return writeJSONState(path, map[string]string{"value": "cleared"}, 0o600)
	}); err == nil {
		t.Fatal("confirmed write succeeded while a newer snapshot was still unwritten")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("suppressed confirmed write created a file: %v", err)
	}
	if err := writer.writeConfirmed(2, func() error {
		return writeJSONState(path, map[string]string{"value": "cleared"}, 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.writeConfirmed(1, func() error {
		return errors.New("stale write should be confirmed by the durable newer snapshot")
	}); err != nil {
		t.Fatal(err)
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

func TestLockRecordIdleWaitsForFallbackReservation(t *testing.T) {
	u := &usenetService{}
	id := "11111111-1111-4111-8111-111111111111"
	wait := make(chan struct{})
	u.mu.Lock()
	u.fallbackPending = map[string]chan struct{}{id: wait}
	u.mu.Unlock()
	acquired := make(chan struct{})
	go func() {
		u.lockRecordIdle(id)
		close(acquired)
	}()
	select {
	case <-acquired:
		t.Fatal("record replacement did not wait for pending fallback reservation")
	case <-time.After(50 * time.Millisecond):
	}
	u.mu.Lock()
	delete(u.fallbackPending, id)
	close(wait)
	u.mu.Unlock()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("record replacement stayed blocked after fallback reservation completed")
	}
}

func TestHistoryLoadFailureStillPrunesMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	if err := os.WriteFile(path, []byte(`{"sessions":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return now }
	tracker.mu.Lock()
	if err := tracker.loadLocked(); err == nil {
		t.Fatal("expected invalid snapshot to fail loading")
	}
	tracker.history = append(tracker.history, PlaybackSession{
		RecordID: "expired", StartedAt: now.Add(-playbackHistoryKeep - time.Hour),
	})
	for i := 0; i < playbackHistoryMax+1; i++ {
		tracker.history = append(tracker.history, PlaybackSession{
			RecordID: fmt.Sprintf("fresh-%d", i), StartedAt: now,
		})
	}
	tracker.dirty = true
	write := tracker.queueHistoryLocked(now)
	length := len(tracker.history)
	dirty := tracker.dirty
	tracker.mu.Unlock()
	if write.loadErr == nil || length != playbackHistoryMax || !dirty {
		t.Fatalf("failed-load snapshot = err:%v len:%d dirty:%v, want error, bounded history and dirty tracker", write.loadErr, length, dirty)
	}
	for _, session := range tracker.history {
		if session.RecordID == "expired" {
			t.Fatal("expired session remained during load failure")
		}
	}
}

func TestHistorySnapshotCapturesLoadFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	if err := os.WriteFile(path, []byte(`{"sessions":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.mu.Lock()
	if err := tracker.loadLocked(); err == nil {
		t.Fatal("expected invalid snapshot to fail loading")
	}
	tracker.dirty = true
	write := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()

	valid := []byte(`{"sessions":[{"record_id":"named","viewer":"Liv","started_at":"2026-12-15T19:00:00Z"}]}`)
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(playbackHistoryLoadRetry)
	tracker.mu.Lock()
	if err := tracker.loadLocked(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	tracker.mu.Unlock()
	if err := tracker.writeHistory(write); err == nil {
		t.Fatal("failed-load snapshot was written after the file recovered")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(valid) {
		t.Fatalf("recovered snapshot was overwritten with %q", raw)
	}
}

func TestHistoryLoadMergesSessionsFinishedDuringFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	if err := os.WriteFile(path, []byte(`{"sessions":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.mu.Lock()
	if err := tracker.loadLocked(); err == nil {
		t.Fatal("expected invalid snapshot to fail loading")
	}
	tracker.recordHistoryLocked(PlaybackSession{
		ID: "pending", RecordID: "pending", Viewer: "Liv", Title: "Pending",
		StartedAt: now.Add(-time.Hour), LastActivity: now.Add(-time.Hour), State: "stopped",
	})
	tracker.dirty = true
	tracker.mu.Unlock()

	valid := []byte(`{"sessions":[{"id":"disk","record_id":"disk","viewer":"Mads","title":"Disk","started_at":"2026-12-15T18:00:00Z","last_activity":"2026-12-15T18:30:00Z","state":"stopped"}]}`)
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(playbackHistoryLoadRetry)
	tracker.mu.Lock()
	if err := tracker.loadLocked(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	write := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()
	if err := tracker.writeHistory(write); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Sessions []PlaybackSession `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, session := range saved.Sessions {
		ids[session.RecordID] = true
	}
	if !ids["disk"] || !ids["pending"] || len(saved.Sessions) != 2 {
		t.Fatalf("recovered history = %+v, want disk and pending sessions", saved.Sessions)
	}
}

func TestFileBackedSharedHistoryClearRefusesUnreadableSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	broken := []byte(`{"sessions":[`)
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC) }
	if _, err := tracker.clearSharedHistory(context.Background()); err == nil {
		t.Fatal("clear overwrote a snapshot that could not be loaded")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(broken) {
		t.Fatalf("unreadable snapshot was replaced with %q", raw)
	}
}

func TestFileBackedSharedHistoryClearDoesNotConfirmFailedNewerSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.loaded = true
	tracker.history = []PlaybackSession{{ID: "shared", Viewer: "", StartedAt: now}}
	if err := tracker.historyWriter.write(2, func() error { return errors.New("disk full") }); err == nil {
		t.Fatal("failed newer snapshot reported success")
	}
	if _, err := tracker.clearSharedHistory(context.Background()); err == nil {
		t.Fatal("clear reported success while a newer snapshot was still unwritten")
	}
	if _, err := tracker.clearSharedHistory(context.Background()); err != nil {
		t.Fatalf("clear retry failed: %v", err)
	}
	reloaded := newPlaybackTracker(path)
	if _, history := reloaded.snapshot(); len(history) != 0 {
		t.Fatalf("saved history after clear = %+v, want empty", history)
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

func TestOrderedFileWriterRetriesFailedVersionAndRejectsOlderSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var writer orderedFileWriter
	saves := 0
	save := func(value string, fail bool) func() error {
		return func() error {
			saves++
			if fail {
				return fmt.Errorf("disk full")
			}
			return writeJSONState(path, map[string]string{"value": value}, 0o600)
		}
	}
	if err := writer.write(2, save("two", true)); err == nil {
		t.Fatal("failed save reported success")
	}
	if err := writer.write(1, save("one", false)); err != nil {
		t.Fatal(err)
	}
	if saves != 1 {
		t.Fatalf("older snapshot after a failed newer write was attempted (saves=%d)", saves)
	}
	if err := writer.write(2, save("two", false)); err != nil {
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
	if state["value"] != "two" {
		t.Fatalf("retried snapshot value = %q, want two", state["value"])
	}
	if err := writer.write(2, save("duplicate", false)); err != nil {
		t.Fatal(err)
	}
	if saves != 2 {
		t.Fatalf("already written version was saved again (saves=%d)", saves)
	}
}

func TestOrderedKeyedFileWriterRemoveBlocksStaleAndAllowsNewer(t *testing.T) {
	dir := t.TempDir()
	var writer orderedKeyedFileWriter
	write := func(version uint64, value string) error {
		return writer.write("record", version, func() error {
			return writeJSONState(filepath.Join(dir, "record.json"), map[string]string{"value": value}, 0o600)
		})
	}
	if err := write(5, "old"); err != nil {
		t.Fatal(err)
	}
	if err := writer.removeRecord("record", func() error { return os.Remove(filepath.Join(dir, "record.json")) }); err != nil {
		t.Fatal(err)
	}
	if err := write(4, "stale"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "record.json")); !os.IsNotExist(err) {
		t.Fatalf("stale snapshot recreated removed file: %v", err)
	}
	if err := write(6, "new"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "record.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]string
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state["value"] != "new" {
		t.Fatalf("recreated file value = %q, want new", state["value"])
	}
}

func TestOrderedKeyedFileWriterBoundsStateAndBlocksRemovedPendingWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "record.json")
	var writer orderedKeyedFileWriter
	writer.reserve("record", 5)
	if err := writer.removeRecord("record", func() error { return os.Remove(path) }); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	saved := false
	if err := writer.complete("record", 5, func() error {
		saved = true
		return os.WriteFile(path, []byte("stale"), 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	if saved {
		t.Fatal("removed pending snapshot was written")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("removed file exists: %v", err)
	}
	if len(writer.states) != 0 {
		t.Fatalf("ordering state kept after the last pending write: %v", writer.states)
	}

	writer.reserve("record", 6)
	writer.reserve("record", 7)
	if err := writer.complete("record", 6, func() error { return os.WriteFile(path, []byte("six"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	if err := writer.complete("record", 7, func() error { return os.WriteFile(path, []byte("seven"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	if len(writer.states) != 0 {
		t.Fatalf("ordering state kept after completed writes: %v", writer.states)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "seven" {
		t.Fatalf("record = %q, %v", raw, err)
	}
}

func TestOrderedKeyedFileWriterCommittedErrorAdvancesVersion(t *testing.T) {
	var writer orderedKeyedFileWriter
	writer.reserve("id", 1)
	writer.reserve("id", 2)
	if err := writer.complete("id", 2, func() error {
		return &committedWriteError{err: errors.New("directory sync failed")}
	}); err == nil || !replacementCommitted(err) {
		t.Fatalf("complete committed error = %v, want propagated committed replacement error", err)
	}
	called := false
	if err := writer.complete("id", 1, func() error {
		called = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("older snapshot overwrote a replacement that had already been committed")
	}
}

func TestOrderedKeyedFileWriterOlderReservationStillSavesWhenNewerFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record.json")
	var writer orderedKeyedFileWriter
	writer.reserve("record", 1)
	writer.reserve("record", 2)
	if err := writer.complete("record", 2, func() error { return errors.New("disk full") }); err == nil {
		t.Fatal("failed newer reservation reported success")
	}
	if err := writer.complete("record", 1, func() error {
		return os.WriteFile(path, []byte("fallback"), 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "fallback" {
		t.Fatalf("durable fallback reservation = %q, %v", raw, err)
	}
}

func TestOrderedKeyedFileWriterReserveDoesNotWaitForSlowSave(t *testing.T) {
	var writer orderedKeyedFileWriter
	writer.reserve("record", 1)
	started := make(chan struct{})
	release := make(chan struct{})
	saveDone := make(chan error, 1)
	go func() {
		saveDone <- writer.complete("record", 1, func() error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	reserved := make(chan struct{})
	go func() {
		writer.reserve("record", 2)
		close(reserved)
	}()
	select {
	case <-reserved:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("reserve waited for a slow record save")
	}
	close(release)
	if err := <-saveDone; err != nil {
		t.Fatal(err)
	}
	if err := writer.complete("record", 2, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	writer.mu.Lock()
	defer writer.mu.Unlock()
	if len(writer.states) != 0 {
		t.Fatalf("ordering state kept after completed writes: %v", writer.states)
	}
}

func TestTrimFinishedKeepsPendingFallbackReservation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	finished := make(chan struct{})
	close(finished)
	now := time.Now()
	u.mu.Lock()
	u.streams["reserved"] = &preparedStream{At: now.Add(-time.Hour), FallbackAttempt: "other", done: finished}
	u.streams["unconfirmed"] = &preparedStream{At: now.Add(-time.Hour), FallbackAttempt: "other", FallbackUnconfirmed: true, done: finished}
	u.fallbackPending = map[string]chan struct{}{"reserved": make(chan struct{})}
	for i := 0; i < 1024; i++ {
		u.streams[fmt.Sprintf("done-%d", i)] = &preparedStream{At: now.Add(time.Duration(i) * time.Second), done: finished}
	}
	u.trimFinishedLocked(1024)
	_, kept := u.streams["reserved"]
	_, unconfirmed := u.streams["unconfirmed"]
	size := len(u.streams)
	u.mu.Unlock()
	if !kept {
		t.Fatal("finished stream with a pending fallback reservation was evicted")
	}
	if !unconfirmed {
		t.Fatal("finished stream with an unconfirmed fallback reservation was evicted")
	}
	if size >= 1024 {
		t.Fatalf("finished cache was not trimmed: size=%d", size)
	}
}

func TestPersistReadyChoicePreservesFallbackReservation(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{
		UsenetEnabled:  true,
		UsenetStateDir: stateDir,
		AltMountRoot:   mountDir,
	}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	done := make(chan struct{})
	close(done)
	u.mu.Lock()
	u.streams[id] = &preparedStream{FallbackAttempt: "22222222-2222-4222-8222-222222222222", done: done}
	u.mu.Unlock()
	if err := u.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("saved fallback attempt = %q, want preserved reservation", saved.FallbackAttempt)
	}
}

func TestPersistReadyChoiceDoesNotCacheDiskOnlyRecord(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	if err := u.save(id, &preparedStream{FallbackAttempt: other, At: time.Now().Add(-2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := u.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"}); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	_, cached := u.streams[id]
	u.mu.Unlock()
	if cached {
		t.Fatal("disk-only ready choice was retained in the preparation cache")
	}
}

func TestPersistReadyChoiceRejectsUnreadableRecord(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.recordPath(id), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := u.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"}); err == nil {
		t.Fatal("unreadable choice record was overwritten")
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil || string(raw) != "{broken" {
		t.Fatalf("record after rejected replacement = %q, %v; want original bytes", raw, err)
	}
}

func TestPersistReadyChoiceRecoversDiskFallbackReservation(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	if err := u.save(id, &preparedStream{FallbackAttempt: other, FallbackConsumed: true, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := u.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != other || !saved.FallbackConsumed {
		t.Fatalf("saved fallback = (%q, %v), want disk-only reservation preserved", saved.FallbackAttempt, saved.FallbackConsumed)
	}
}

func TestSnapshotRetrierRetriesAndRunsLatestPending(t *testing.T) {
	var retrier snapshotRetrier
	retrier.delays = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	firstStarted := make(chan struct{})
	var once sync.Once
	var firstCalls atomic.Int32
	retrier.schedule(1, func() error {
		firstCalls.Add(1)
		once.Do(func() { close(firstStarted) })
		return errors.New("disk full")
	})
	<-firstStarted

	latestDone := make(chan struct{})
	retrier.schedule(2, func() error {
		close(latestDone)
		return nil
	})
	var staleRan atomic.Bool
	retrier.schedule(1, func() error {
		staleRan.Store(true)
		return nil
	})
	select {
	case <-latestDone:
	case <-time.After(time.Second):
		t.Fatal("latest pending snapshot was not written")
	}
	if firstCalls.Load() < 1 {
		t.Fatal("failed snapshot was not attempted")
	}
	if staleRan.Load() {
		t.Fatal("older snapshot replaced the newer pending retry")
	}
}

func TestPersistReadyChoiceWaitsForRecordRemoval(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{
		UsenetEnabled:  true,
		UsenetStateDir: stateDir,
		AltMountRoot:   mountDir,
	}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	u.mu.Lock()
	ch, ok := u.beginRecordRemovalLocked(id)
	u.mu.Unlock()
	if !ok {
		t.Fatal("could not begin record removal")
	}
	done := make(chan error, 1)
	go func() {
		done <- u.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"})
	}()
	select {
	case err := <-done:
		t.Fatalf("ready choice persisted during removal: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	u.finishRecordRemoval(id, ch)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("ready choice did not resume after record removal")
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.URL != readyPath {
		t.Fatalf("saved record URL = %q", saved.URL)
	}
}

func TestHistoryLoadFailureBacksOffOnPlaybackPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	if err := os.WriteFile(path, []byte(`{"sessions":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return now }
	tracker.mu.Lock()
	first := tracker.loadLocked()
	tracker.mu.Unlock()
	if first == nil {
		t.Fatal("expected invalid snapshot to fail loading")
	}
	if err := os.WriteFile(path, []byte(`{"sessions":[{"record_id":"recovered","viewer":"Liv","started_at":"2026-12-15T19:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tracker.mu.Lock()
	second := tracker.loadLocked()
	loadedBefore := tracker.loaded
	tracker.mu.Unlock()
	if second == nil || loadedBefore {
		t.Fatalf("load retried before backoff: err=%v loaded=%v", second, loadedBefore)
	}
	now = now.Add(playbackHistoryLoadRetry)
	tracker.mu.Lock()
	third := tracker.loadLocked()
	loaded := len(tracker.history)
	done := tracker.loaded
	tracker.mu.Unlock()
	if third != nil || !done || loaded != 1 {
		t.Fatalf("load after backoff = err:%v loaded:%v rows:%d", third, done, loaded)
	}
}

func TestHistoryWriteFailureReportsUnconfirmedClear(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(filepath.Join(blocker, "playback-history.json"))
	tracker.historyRetrier.delays = []time.Duration{time.Millisecond}
	tracker.loaded = true
	tracker.history = []PlaybackSession{{ID: "shared", Viewer: ""}}
	removed, err := tracker.clearSharedHistory(context.Background())
	if removed != 1 || !errors.Is(err, ErrPlaybackHistoryWriteUnconfirmed) {
		t.Fatalf("clear = removed:%d err:%v, want unconfirmed error", removed, err)
	}
	// Let the single bounded retry finish before TempDir cleanup.
	time.Sleep(10 * time.Millisecond)
}

func TestPreparationWriteFailureKeepsCommittedRecord(t *testing.T) {
	u := &usenetService{}
	p := &preparedStream{URL: "/media/movie.mkv"}
	u.applyPreparationWriteFailure(p, &committedWriteError{err: errors.New("dir sync")})
	if p.URL != "/media/movie.mkv" || p.Error != "" {
		t.Fatalf("committed replacement cleared memory: %+v", p)
	}
	u.applyPreparationWriteFailure(p, errors.New("disk full"))
	if p.URL != "" || p.Error == "" {
		t.Fatalf("plain failure did not clear prepared URL: %+v", p)
	}
}

func TestHistorySnapshotStartsBeforeCanceledConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	write := historyWrite{version: 1, history: []PlaybackSession{{ID: "kept", Viewer: "Liv"}}}
	if err := tracker.writeHistoryConfirmedContext(ctx, write); !errors.Is(err, context.Canceled) {
		t.Fatalf("confirmation error = %v, want context.Canceled", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), `"kept"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("snapshot was not registered independently of cancellation: err=%v raw=%q", err, raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRecordEpochIsTrackedPerChoiceAndBounded(t *testing.T) {
	u := &usenetService{}
	u.bumpRecordEpoch("unused")
	u.mu.Lock()
	empty := len(u.recordEpochs)
	u.mu.Unlock()
	if empty != 0 {
		t.Fatalf("unobserved record retained epoch state: %d", empty)
	}
	u.mu.Lock()
	read := u.beginRecordReadLocked("target")
	u.bumpRecordEpochLocked("other")
	currentAfterUnrelated := u.finishRecordReadLocked("target", read)
	u.mu.Unlock()
	if !currentAfterUnrelated {
		t.Fatal("unrelated write invalidated target read")
	}
	u.mu.Lock()
	read = u.beginRecordReadLocked("target")
	u.bumpRecordEpochLocked("target")
	currentAfterTarget := u.finishRecordReadLocked("target", read)
	remaining := len(u.recordEpochs)
	u.mu.Unlock()
	if currentAfterTarget {
		t.Fatal("target write did not invalidate read")
	}
	if remaining != 0 {
		t.Fatalf("completed reads retained epoch state: %d", remaining)
	}
}

func TestPersistReadyChoicePreservesUnconfirmedFallback(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	readyPath := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	done := make(chan struct{})
	close(done)
	tgt := target{Kind: "movie", IMDb: "tt0133093"}
	old := &preparedStream{URL: readyPath, At: time.Now(), Target: &tgt, FallbackAttempt: "22222222-2222-4222-8222-222222222222", FallbackUnconfirmed: true, done: done}
	u.mu.Lock()
	u.streams[id] = old
	u.mu.Unlock()
	if err := u.persistReadyChoice(id, readyPath, tgt); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || current.FallbackAttempt != old.FallbackAttempt || current.FallbackUnconfirmed {
		t.Fatalf("successful refresh did not confirm fallback reservation: %+v", current)
	}
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	failing := newAddon(config{UsenetEnabled: true, UsenetStateDir: blocker, AltMountRoot: mountDir}, nil, cinemeta{})
	fu := failing.usenet
	fu.mu.Lock()
	fu.streams[id] = old
	fu.mu.Unlock()
	if err := fu.persistReadyChoice(id, readyPath, target{Kind: "movie", IMDb: "tt0133093"}); err == nil {
		t.Fatal("blocked ready write unexpectedly succeeded")
	}
	fu.mu.Lock()
	rolledBack := fu.streams[id]
	fu.mu.Unlock()
	if rolledBack != old || !rolledBack.FallbackUnconfirmed {
		t.Fatalf("failed refresh lost unconfirmed reservation: %+v", rolledBack)
	}
}
