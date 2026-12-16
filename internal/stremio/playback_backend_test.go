package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

type memoryPlaybackBackend struct {
	mu         sync.Mutex
	rows       map[string]PlaybackSession
	imported   bool
	clearErr   error
	clearCalls int
	pruneCalls int
}

func newMemoryPlaybackBackend() *memoryPlaybackBackend {
	return &memoryPlaybackBackend{rows: map[string]PlaybackSession{}}
}

func (m *memoryPlaybackBackend) LoadHistory(_ context.Context, since time.Time, _ int) ([]PlaybackSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PlaybackSession, 0, len(m.rows))
	for _, s := range m.rows {
		if !s.StartedAt.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memoryPlaybackBackend) ImportLegacyHistory(_ context.Context, sessions []PlaybackSession) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.imported || len(m.rows) > 0 {
		return 0, false, nil
	}
	m.imported = true
	for _, s := range sessions {
		if s.RecordID == "" {
			s.RecordID = newRecordID()
		}
		m.rows[s.RecordID] = s
	}
	return len(sessions), true, nil
}

func (m *memoryPlaybackBackend) UpsertHistory(_ context.Context, session PlaybackSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[session.RecordID] = session
	return nil
}

func (m *memoryPlaybackBackend) RenameViewer(_ context.Context, viewerID, oldName, newName string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := 0
	for id, s := range m.rows {
		if s.belongsTo(viewerID, oldName) && s.Viewer != newName {
			s.Viewer = newName
			m.rows[id] = s
			changed++
		}
	}
	return changed, nil
}

func (m *memoryPlaybackBackend) ClearSharedHistory(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clearCalls++
	if m.clearErr != nil {
		return 0, m.clearErr
	}
	removed := 0
	for id, s := range m.rows {
		if s.Viewer == "" {
			delete(m.rows, id)
			removed++
		}
	}
	return removed, nil
}

func (m *memoryPlaybackBackend) PruneHistory(_ context.Context, keepAfter time.Time, _ int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneCalls++
	for id, s := range m.rows {
		if s.StartedAt.Before(keepAfter) {
			delete(m.rows, id)
		}
	}
	return nil
}

type memoryReleaseHealthBackend struct {
	mu       sync.Mutex
	entries  map[string]ReleaseHealthEntry
	imported map[string]bool
}

func newMemoryReleaseHealthBackend() *memoryReleaseHealthBackend {
	return &memoryReleaseHealthBackend{entries: map[string]ReleaseHealthEntry{}, imported: map[string]bool{}}
}

func (m *memoryReleaseHealthBackend) Load(_ context.Context, profile string, now time.Time) ([]ReleaseHealthEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ReleaseHealthEntry
	for k, e := range m.entries {
		if e.Profile != profile {
			continue
		}
		if !e.ExpiresAt.After(now) {
			delete(m.entries, k)
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (m *memoryReleaseHealthBackend) ImportLegacy(_ context.Context, profile string, entries []ReleaseHealthEntry) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.imported[profile] {
		return 0, false, nil
	}
	m.imported[profile] = true
	for _, e := range entries {
		m.entries[profile+"|"+e.HealthKey] = e
	}
	return len(entries), true, nil
}

func (m *memoryReleaseHealthBackend) Upsert(_ context.Context, entry ReleaseHealthEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[entry.Profile+"|"+entry.HealthKey] = entry
	return nil
}

func (m *memoryReleaseHealthBackend) Delete(_ context.Context, profile, healthKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, profile+"|"+healthKey)
	return nil
}

// TestPlaybackTrackerBackendImportsLegacyAndPersistsAsync proves legacy
// playback-history.json imports once (renamed to *.migrated.bak), active
// sessions capture TTFB and indexer telemetry, merges update the same durable
// row without holding tracker.mu during I/O, and flush() drains synchronously.
func TestPlaybackTrackerBackendImportsLegacyAndPersistsAsync(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "playback-history.json")
	now := time.Now().UTC().Truncate(time.Second)
	ended := now.Add(-24 * time.Hour)
	raw, err := json.Marshal(struct {
		Sessions []PlaybackSession `json:"sessions"`
	}{
		Sessions: []PlaybackSession{
			{ID: "main|Mor|play/old", Viewer: "Mor", Profile: "main", Kind: "movie", Title: "Legacy Film", Source: "Bibliotek", BytesSent: 5 << 20, StartedAt: ended.Add(-time.Hour), LastActivity: ended, EndedAt: &ended, State: "stopped"},
			{ID: "main||play/shared", Viewer: "", Profile: "main", Kind: "movie", Title: "Shared Film", Source: "Bibliotek", BytesSent: 5 << 20, StartedAt: ended.Add(-time.Hour), LastActivity: ended, EndedAt: &ended, State: "stopped"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	backend := newMemoryPlaybackBackend()
	tracker, err := newPlaybackTrackerWithBackend(context.Background(), legacyPath, backend)
	if err != nil {
		t.Fatal(err)
	}
	clock := now
	tracker.now = func() time.Time { return clock }

	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy playback-history.json should be renamed after import, err=%v", err)
	}
	if _, err := os.Stat(legacyPath + ".migrated.bak"); err != nil {
		t.Fatalf("migrated backup missing: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/usenet/abc", nil)
	req.RemoteAddr = "198.51.100.20:12345"
	req.Header.Set("User-Agent", "Nuvio/2.0")
	info := playbackInfo{Kind: "movie", Title: "Druk", IMDb: "tt10288566", Source: "Usenet", Indexer: "OldBoys", Quality: "4K", SizeBytes: 8 << 30}
	report := tracker.begin("main|Mor|usenet/abc", requestViewer{Name: "Mor", Profile: "main"}, info, req, 0)

	// Measure TTFB via countingWriter.
	rec := httptest.NewRecorder()
	cw := &countingWriter{
		ResponseWriter: rec,
		startedAt:      time.Now().Add(-45 * time.Millisecond),
		onFirstByte:    func(ms int64) { tracker.noteTTFB("main|Mor|usenet/abc", ms) },
		report:         report,
	}
	_, _ = cw.Write([]byte("video-bytes"))
	clock = clock.Add(2 * time.Second)
	report(4<<20, true)

	// Expire the session and wait for async persistence to finish.
	clock = clock.Add(playbackEndAfter + time.Minute)
	_, history := tracker.snapshot()
	if len(history) != 3 {
		t.Fatalf("history len = %d, want 3", len(history))
	}
	tracker.renameViewer("", "Mor", "Mamma")
	if _, err := tracker.clearSharedHistory(context.Background()); err != nil {
		t.Fatal(err)
	}
	tracker.flush()

	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.rows) != 2 {
		t.Fatalf("persisted rows = %d, want 2 (1 legacy + 1 new, shared cleared)", len(backend.rows))
	}
	foundDruk := false
	for _, s := range backend.rows {
		if s.Viewer != "Mamma" {
			t.Fatalf("expected renamed viewer Mamma, got %q", s.Viewer)
		}
		if s.Title == "Druk" {
			foundDruk = true
			if s.Indexer != "OldBoys" || s.TTFBMs < 1 || s.PeakBitsPerSecond <= 0 {
				t.Fatalf("missing Stream Doctor telemetry: %+v", s)
			}
		}
	}
	if !foundDruk {
		t.Fatal("new session Druk was not persisted to backend")
	}
}

// TestReleaseHealthBackendImportsLegacyAndPersistsAsync proves release-health.json
// imports once into ReleaseHealthBackend (renamed to *.migrated.bak) and
// markReleaseDead/clearDead/blockRelease/markReleaseHealthy persist outside u.mu.
func TestReleaseHealthBackendImportsLegacyAndPersistsAsync(t *testing.T) {
	dir := t.TempDir()
	healthPath := filepath.Join(dir, "release-health.json")
	now := time.Now().UTC()
	legacyKey := "oldboys|deadmovie|1000|grp"
	raw, err := json.Marshal(map[string]any{
		"version": healthVersion,
		"dead":    map[string]time.Time{legacyKey: now.Add(-time.Hour)},
		"blocked": map[string]time.Time{},
		"probed":  map[string]time.Time{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(healthPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	backend := newMemoryReleaseHealthBackend()
	a := newAddon(config{
		AddonToken:     testToken,
		PublicBaseURL:  "https://owner.example.test",
		UsenetEnabled:  true,
		UsenetStateDir: dir,
		AltMountRoot:   dir,
		ReleaseHealth:  backend,
	}, newMediaManager("http://mm.invalid", "tok", http.DefaultClient), cinemeta{})
	u := a.usenet
	if !u.isBlocked(legacyKey) {
		t.Fatal("legacy dead release must stay blocked after PostgreSQL import")
	}
	if _, err := os.Stat(healthPath); !os.IsNotExist(err) {
		t.Fatalf("legacy release-health.json should be renamed after import, err=%v", err)
	}
	if _, err := os.Stat(healthPath + ".migrated.bak"); err != nil {
		t.Fatalf("migrated backup missing: %v", err)
	}

	newKey := "nzbgeek|badrelease|2000|grp"
	u.blockRelease(newKey, "NZBgeek", "Bad.Release")
	u.clearDead(legacyKey)
	u.flushHealth()

	backend.mu.Lock()
	defer backend.mu.Unlock()
	if _, exists := backend.entries["main|"+legacyKey]; exists {
		t.Fatal("cleared dead key still present in backend")
	}
	got, exists := backend.entries["main|"+newKey]
	if !exists || got.Status != "blocked" || got.Indexer != "NZBgeek" || got.ReleaseTitle != "Bad.Release" {
		t.Fatalf("blocked entry in backend = %+v, exists=%v", got, exists)
	}
}

func TestClearSharedHistoryFileDeadlineReturns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	tracker.loaded = true
	tracker.history = []PlaybackSession{{
		RecordID: "shared", Profile: "main", Title: "Shared Film",
		StartedAt: time.Now().Add(-time.Hour), LastActivity: time.Now(), State: "stopped",
	}}
	tracker.dirty = true
	tracker.historyWriter.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := tracker.clearSharedHistory(ctx)
	tracker.historyWriter.mu.Unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("file-backed clear error = %v, want context deadline exceeded", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		tracker.historyWriter.mu.Lock()
		written := tracker.historyWriter.written
		tracker.historyWriter.mu.Unlock()
		if written > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("file-backed clear did not finish after the writer lock was released")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRestoreSharedHistoryKeepsNewerSession(t *testing.T) {
	tracker := newPlaybackTracker("")
	now := time.Now().UTC()
	newer := PlaybackSession{
		RecordID: "shared", Viewer: "", Title: "Newer", StartedAt: now, EndedAt: &now, LastActivity: now, State: "stopped",
	}
	oldSame := newer
	oldSame.Title = "Older"
	oldOther := PlaybackSession{
		RecordID: "other", Viewer: "", Title: "Other", StartedAt: now.Add(-time.Hour), EndedAt: &now, LastActivity: now, State: "stopped",
	}
	tracker.history = []PlaybackSession{newer}
	tracker.restoreSharedHistory([]PlaybackSession{oldSame, oldOther})
	if len(tracker.history) != 2 {
		t.Fatalf("restored history = %+v, want newer + other", tracker.history)
	}
	for _, session := range tracker.history {
		if session.RecordID == "shared" && session.Title != "Newer" {
			t.Fatalf("newer shared session was overwritten: %+v", session)
		}
	}
}

func TestRestoreSharedHistoryReappliesRetentionAndQueuesPrune(t *testing.T) {
	ctx := context.Background()
	backend := newMemoryPlaybackBackend()
	tracker, err := newPlaybackTrackerWithBackend(ctx, "", backend)
	if err != nil {
		t.Fatal(err)
	}
	defer tracker.writer.close()
	now := time.Now().UTC()
	tracker.now = func() time.Time { return now }
	tracker.mu.Lock()
	for i := 0; i < playbackHistoryMax; i++ {
		end := now.Add(-time.Duration(i) * time.Second)
		tracker.history = append(tracker.history, PlaybackSession{
			RecordID: fmt.Sprintf("fresh-%d", i), Viewer: "Liv", Profile: "main",
			Title: "Fresh", StartedAt: end.Add(-time.Hour), EndedAt: &end, LastActivity: end, State: "stopped",
		})
	}
	tracker.mu.Unlock()
	restoredEnd := now
	cleared := []PlaybackSession{{
		RecordID: "restored-shared", Viewer: "", Profile: "main", Title: "Restored",
		StartedAt: now.Add(-time.Hour), EndedAt: &restoredEnd, LastActivity: now, State: "stopped",
	}}
	tracker.restoreSharedHistory(cleared)
	tracker.mu.Lock()
	length := len(tracker.history)
	dirty := tracker.dirty
	tracker.mu.Unlock()
	if length != playbackHistoryMax || dirty {
		t.Fatalf("restored history = len:%d dirty:%v, want retained max and cleared dirty after backend prune", length, dirty)
	}
	deadline := time.Now().Add(time.Second)
	for {
		backend.mu.Lock()
		calls := backend.pruneCalls
		backend.mu.Unlock()
		if calls > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("restored history did not queue backend retention prune")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type delayedRecoveryPlaybackBackend struct {
	*memoryPlaybackBackend
	mu      sync.Mutex
	calls   int
	started chan struct{}
	once    sync.Once
}

func (b *delayedRecoveryPlaybackBackend) ClearSharedHistory(ctx context.Context) (int, error) {
	b.mu.Lock()
	b.calls++
	call := b.calls
	b.mu.Unlock()
	if call == 1 {
		b.once.Do(func() { close(b.started) })
	}
	if call <= 10 {
		return 0, errors.New("database unavailable")
	}
	return b.memoryPlaybackBackend.ClearSharedHistory(ctx)
}

func TestOverlappingSharedHistoryClearDoesNotUndoLaterSuccess(t *testing.T) {
	base := newMemoryPlaybackBackend()
	now := time.Now().UTC()
	base.rows["shared"] = PlaybackSession{
		RecordID: "shared", Viewer: "", Profile: "main", Title: "Shared Film",
		StartedAt: now.Add(-time.Hour), EndedAt: &now, LastActivity: now, State: "stopped",
	}
	backend := &delayedRecoveryPlaybackBackend{memoryPlaybackBackend: base, started: make(chan struct{})}
	tracker, err := newPlaybackTrackerWithBackend(context.Background(), filepath.Join(t.TempDir(), "playback-history.json"), backend)
	if err != nil {
		t.Fatal(err)
	}
	tracker.writer.close()
	options := defaultPersistQueueOptions()
	options.attemptTimeout = time.Second
	options.retryBase = 2 * time.Millisecond
	options.retryMax = 4 * time.Millisecond
	options.drainTimeout = 100 * time.Millisecond
	options.cancelWait = 100 * time.Millisecond
	tracker.writer = newPlaybackPersistQueueWithOptions(backend, options)
	defer tracker.writer.close()

	first := make(chan error, 1)
	go func() {
		_, err := tracker.clearSharedHistory(context.Background())
		first <- err
	}()
	<-backend.started
	secondRemoved := make(chan int, 1)
	second := make(chan error, 1)
	go func() {
		removed, err := tracker.clearSharedHistory(context.Background())
		secondRemoved <- removed
		second <- err
	}()
	if err := <-first; err == nil {
		t.Fatal("first clear succeeded despite backend failures")
	}
	if err := <-second; err != nil {
		t.Fatalf("second clear failed after backend recovered: %v", err)
	}
	if removed := <-secondRemoved; removed != 1 {
		t.Fatalf("second clear removed = %d, want restored shared row", removed)
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	for _, session := range tracker.history {
		if session.RecordID == "shared" {
			t.Fatalf("successful second clear left restored row in memory: %+v", session)
		}
	}
}

func TestSharedHistoryClearDeadlineWhileHistoryLoadHoldsLock(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "history.pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(fifo)
	holderStarted := make(chan struct{})
	holderDone := make(chan struct{})
	go func() {
		defer close(holderDone)
		tracker.mu.Lock()
		defer tracker.mu.Unlock()
		close(holderStarted)
		_ = tracker.loadLocked()
	}()
	<-holderStarted
	time.Sleep(20 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := tracker.clearSharedHistory(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("clear error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clear blocked on tracker mutex held by stalled history load")
	}
	go func() {
		if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
	}()
	select {
	case <-holderDone:
	case <-time.After(2 * time.Second):
		t.Fatal("history loader did not finish after FIFO was released")
	}
}

func TestSharedHistoryClearBoundsInitialFileLoad(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "history.pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(fifo)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := tracker.clearSharedHistory(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("clear error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clear waited for unbounded state-file read")
	}
	// Unblock the abandoned FIFO reader so the test leaves no open read behind.
	go func() {
		if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
	}()
}

func TestSharedHistoryClearRetainsSnapshotWhileWritePending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Now().UTC()
	tracker.loaded = true
	tracker.history = []PlaybackSession{{
		RecordID: "shared", Profile: "main", Title: "Shared Film",
		StartedAt: now.Add(-time.Hour), LastActivity: now, State: "stopped",
	}}
	tracker.dirty = true
	tracker.historyWriter.mu.Lock()
	ctx1, cancel1 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel1()
	if _, err := tracker.clearSharedHistory(ctx1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first clear error = %v, want context deadline exceeded", err)
	}
	tracker.mu.Lock()
	tracker.history = append(tracker.history, PlaybackSession{
		RecordID: "new-named", Viewer: "Liv", Profile: "main", Title: "New Named",
		StartedAt: now, LastActivity: now, State: "stopped",
	})
	tracker.mu.Unlock()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	if _, err := tracker.clearSharedHistory(ctx2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second clear error = %v, want context deadline exceeded", err)
	}
	tracker.historyWriteMu.Lock()
	pending := tracker.historyWritePending
	tracker.historyWriteMu.Unlock()
	if pending == nil || pending.version < 2 {
		t.Fatalf("pending snapshot = %+v, want second clear snapshot retained", pending)
	}
	tracker.historyWriter.mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for {
		tracker.historyWriteMu.Lock()
		done := tracker.historyWriteResultVersion >= pending.version && !tracker.historyWriteActive
		tracker.historyWriteMu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pending history snapshot was not written")
		}
		time.Sleep(5 * time.Millisecond)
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
	foundNamed, foundShared := false, false
	for _, session := range saved.Sessions {
		if session.RecordID == "new-named" {
			foundNamed = true
		}
		if session.RecordID == "shared" {
			foundShared = true
		}
	}
	if !foundNamed || foundShared {
		t.Fatalf("durable snapshot = %+v, want new named row and no cleared shared row", saved.Sessions)
	}
}

func TestSharedHistoryClearReusesInFlightInitialLoad(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "history.pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker(fifo)
	ctx1, cancel1 := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel1()
	if _, err := tracker.clearSharedHistory(ctx1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first clear error = %v, want context deadline exceeded", err)
	}
	tracker.historyLoadMu.Lock()
	flight := tracker.historyLoad
	tracker.historyLoadMu.Unlock()
	if flight == nil {
		t.Fatal("first clear did not leave an in-flight history load")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel2()
	if _, err := tracker.clearSharedHistory(ctx2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second clear error = %v, want context deadline exceeded", err)
	}
	tracker.historyLoadMu.Lock()
	sameFlight := tracker.historyLoad == flight
	tracker.historyLoadMu.Unlock()
	if !sameFlight {
		t.Fatal("second clear started another blocked history reader")
	}
	go func() {
		if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
	}()
	select {
	case <-flight.done:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight history reader did not finish")
	}
}

func TestClearSharedHistoryQueueRejectionKeepsMemory(t *testing.T) {
	backend := newMemoryPlaybackBackend()
	now := time.Now().UTC()
	backend.rows["shared"] = PlaybackSession{
		RecordID: "shared", Profile: "main", Title: "Shared Film",
		StartedAt: now.Add(-time.Hour), EndedAt: &now, LastActivity: now, State: "stopped",
	}
	tracker, err := newPlaybackTrackerWithBackend(context.Background(), filepath.Join(t.TempDir(), "playback-history.json"), backend)
	if err != nil {
		t.Fatal(err)
	}
	tracker.writer.close()

	removed, err := tracker.clearSharedHistory(context.Background())
	if err == nil || removed != 0 {
		t.Fatalf("rejected clear = (%d, %v), want (0, non-nil error)", removed, err)
	}
	tracker.mu.Lock()
	stillInMemory := false
	for _, session := range tracker.history {
		if session.RecordID == "shared" {
			stillInMemory = true
		}
	}
	tracker.mu.Unlock()
	backend.mu.Lock()
	_, stillStored := backend.rows["shared"]
	backend.mu.Unlock()
	if !stillInMemory || !stillStored {
		t.Fatalf("rejected clear hid history: memory=%v backend=%v", stillInMemory, stillStored)
	}
}

func TestClearSharedHistoryReportsDurableFailureAndRetries(t *testing.T) {
	backend := newMemoryPlaybackBackend()
	now := time.Now().UTC()
	backend.rows["shared"] = PlaybackSession{
		RecordID:     "shared",
		Viewer:       "",
		Profile:      "main",
		Title:        "Shared Film",
		StartedAt:    now.Add(-time.Hour),
		EndedAt:      &now,
		LastActivity: now,
		State:        "stopped",
	}
	ctx := context.Background()
	tracker, err := newPlaybackTrackerWithBackend(ctx, filepath.Join(t.TempDir(), "playback-history.json"), backend)
	if err != nil {
		t.Fatal(err)
	}
	tracker.writer.close()
	options := defaultPersistQueueOptions()
	options.attemptTimeout = time.Second
	options.retryBase = time.Millisecond
	options.retryMax = 2 * time.Millisecond
	options.drainTimeout = 100 * time.Millisecond
	options.cancelWait = 100 * time.Millisecond
	tracker.writer = newPlaybackPersistQueueWithOptions(backend, options)
	defer tracker.writer.close()

	backend.mu.Lock()
	backend.clearErr = errors.New("database unavailable")
	backend.mu.Unlock()
	removed, err := tracker.clearSharedHistory(ctx)
	if err == nil || removed != 1 {
		t.Fatalf("first clear = (%d, %v), want (1, non-nil error)", removed, err)
	}
	backend.mu.Lock()
	_, stillStored := backend.rows["shared"]
	calls := backend.clearCalls
	backend.clearErr = nil
	backend.mu.Unlock()
	if !stillStored || calls != 10 {
		t.Fatalf("failed clear: stillStored=%v calls=%d, want stored after 10 attempts", stillStored, calls)
	}
	tracker.mu.Lock()
	restored := false
	for _, session := range tracker.history {
		if session.RecordID == "shared" {
			restored = true
		}
	}
	tracker.mu.Unlock()
	if !restored {
		t.Fatal("failed clear hid shared history from memory and left no retry action")
	}

	removed, err = tracker.clearSharedHistory(ctx)
	if err != nil || removed != 1 {
		t.Fatalf("retry clear = (%d, %v), want (1, nil) from durable deletion", removed, err)
	}
	backend.mu.Lock()
	_, stillStored = backend.rows["shared"]
	if stillStored {
		t.Fatal("shared history row remained in the backend after a successful retry")
	}
	backend.mu.Unlock()
}

type orderedClearPlaybackBackend struct {
	*memoryPlaybackBackend
	clearStarted chan struct{}
	releaseClear chan struct{}
	events       chan string
	once         sync.Once
}

func (b *orderedClearPlaybackBackend) ClearSharedHistory(ctx context.Context) (int, error) {
	b.once.Do(func() { close(b.clearStarted) })
	b.events <- "clear-start"
	<-b.releaseClear
	removed, err := b.memoryPlaybackBackend.ClearSharedHistory(ctx)
	b.events <- "clear-end"
	return removed, err
}

func (b *orderedClearPlaybackBackend) UpsertHistory(ctx context.Context, session PlaybackSession) error {
	err := b.memoryPlaybackBackend.UpsertHistory(ctx, session)
	b.events <- "upsert"
	return err
}

func TestSharedHistoryClearQueuesBeforeLaterFinishedSession(t *testing.T) {
	base := newMemoryPlaybackBackend()
	backend := &orderedClearPlaybackBackend{
		memoryPlaybackBackend: base,
		clearStarted:          make(chan struct{}),
		releaseClear:          make(chan struct{}),
		events:                make(chan string, 4),
	}
	ctx := context.Background()
	tracker, err := newPlaybackTrackerWithBackend(ctx, filepath.Join(t.TempDir(), "playback-history.json"), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer tracker.writer.close()

	clearDone := make(chan error, 1)
	go func() {
		_, err := tracker.clearSharedHistory(ctx)
		clearDone <- err
	}()
	<-backend.clearStarted
	if event := <-backend.events; event != "clear-start" {
		t.Fatalf("first backend event = %q, want clear-start", event)
	}

	now := time.Now().UTC()
	tracker.mu.Lock()
	tracker.recordHistoryLocked(PlaybackSession{
		RecordID:     "finished-after-clear",
		Viewer:       "",
		Profile:      "main",
		Title:        "Finished Later",
		StartedAt:    now,
		EndedAt:      &now,
		LastActivity: now,
		State:        "stopped",
	})
	tracker.mu.Unlock()
	close(backend.releaseClear)
	if err := <-clearDone; err != nil {
		t.Fatal(err)
	}
	if event := <-backend.events; event != "clear-end" {
		t.Fatalf("second backend event = %q, want clear-end", event)
	}
	select {
	case event := <-backend.events:
		if event != "upsert" {
			t.Fatalf("third backend event = %q, want upsert", event)
		}
	case <-time.After(time.Second):
		t.Fatal("later finished session was not persisted")
	}
	base.mu.Lock()
	defer base.mu.Unlock()
	if _, ok := base.rows["finished-after-clear"]; !ok {
		t.Fatal("session finished after clear was lost")
	}
}

func TestFileBackedSharedHistoryClearReportsFailureAndRetries(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocked, "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Now().UTC()
	tracker.mu.Lock()
	tracker.loaded = true
	tracker.history = []PlaybackSession{
		{RecordID: "shared", Viewer: "", StartedAt: now, LastActivity: now, State: "stopped"},
		{RecordID: "named", Viewer: "Liv", StartedAt: now, LastActivity: now, State: "stopped"},
	}
	tracker.mu.Unlock()

	removed, err := tracker.clearSharedHistory(context.Background())
	if err == nil || removed != 1 {
		t.Fatalf("failed clear = (%d, %v), want (1, non-nil error)", removed, err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	removed, err = tracker.clearSharedHistory(context.Background())
	if err != nil || removed != 0 {
		t.Fatalf("retry clear = (%d, %v), want (0, nil)", removed, err)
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
	if len(saved.Sessions) != 1 || saved.Sessions[0].RecordID != "named" {
		t.Fatalf("retried snapshot = %+v, want only the named history row", saved.Sessions)
	}
}
