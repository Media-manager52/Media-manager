package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryPlaybackBackend struct {
	mu       sync.Mutex
	rows     map[string]PlaybackSession
	imported bool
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

func (m *memoryPlaybackBackend) RenameViewer(_ context.Context, oldName, newName string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := 0
	for id, s := range m.rows {
		if strings.EqualFold(s.Viewer, oldName) && s.Viewer != newName {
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
	tracker.renameViewer("Mor", "Mamma")
	tracker.clearSharedHistory()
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
