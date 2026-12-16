package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartPreparationWaitForRecordRemovalHonorsCanceledContext(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	u := &usenetService{
		a:              &addon{cfg: config{UsenetStateDir: t.TempDir()}},
		streams:        map[string]*preparedStream{},
		recordRemoving: map[string]chan struct{}{id: make(chan struct{})},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := u.startPreparation(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("startPreparation error = %v, want context.Canceled", err)
	}
}

func TestOpenPreparedWaitsForDelayedFUSEFile(t *testing.T) {
	mount := t.TempDir()
	a := &addon{cfg: config{AltMountRoot: mount}}
	rel := "/nuvio/Delayed.Movie.2025/movie.mkv"
	target := filepath.Join(mount, "nuvio", "Delayed.Movie.2025", "movie.mkv")

	oldWait := preparedVisibleWait
	preparedVisibleWait = 2 * time.Second
	t.Cleanup(func() { preparedVisibleWait = oldWait })

	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		_ = os.WriteFile(target, []byte("delayed-video-bytes"), 0o644)
	}()

	handle, info, _, ok := a.openPrepared(context.Background(), rel)
	if !ok {
		t.Fatal("openPrepared returned false for a file that appeared within preparedVisibleWait")
	}
	defer handle.Close()
	if info.Size() != int64(len("delayed-video-bytes")) {
		t.Fatalf("size = %d, want %d", info.Size(), len("delayed-video-bytes"))
	}
}

func TestSeasonPackNotIndexedInPreparedTitles(t *testing.T) {
	u := &usenetService{
		a:              &addon{cfg: config{AltMountRoot: t.TempDir(), UsenetStateDir: t.TempDir()}},
		preparedTitles: map[string]string{},
	}
	u.rememberPrepared("/nuvio/Show.S01.1080p.WEB-DL/S01E01.mkv", "Show.S01.1080p.WEB-DL")
	if _, ok := u.preparedFor("Show.S01.1080p.WEB-DL"); ok {
		t.Fatal("season pack title must not be stored in preparedTitles")
	}
	u.rememberPrepared("/nuvio/Movie.2025.1080p/movie.mkv", "Movie.2025.1080p")
	if _, ok := u.preparedFor("Movie.2025.1080p"); !ok {
		t.Fatal("non-pack release should be stored in preparedTitles")
	}
	u.evictPrepared("Movie.2025.1080p")
	if _, ok := u.preparedFor("Movie.2025.1080p"); ok {
		t.Fatal("evictPrepared did not remove stale entry")
	}
}

func TestTeenFilterPreservesTMDBIDs(t *testing.T) {
	f := &teenFilter{a: &addon{}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := f.titleID(req, "movie", "tmdb:12345"); got != "tmdb:12345" {
		t.Fatalf("titleID(tmdb:12345) = %q, want tmdb:12345", got)
	}
	if got := f.titleID(req, "series", "tmdb:12345:1:2"); got != "tmdb:12345" {
		t.Fatalf("titleID(tmdb:12345:1:2) = %q, want tmdb:12345", got)
	}
	if got := f.titleID(req, "series", "tt1234567:1:2"); got != "tt1234567" {
		t.Fatalf("titleID(tt1234567:1:2) = %q, want tt1234567", got)
	}
}

func TestViewerStoreRejectsPathNamesAndDoesNotMutateOnSaveError(t *testing.T) {
	dir := t.TempDir()
	// Make the parent path a regular file so MkdirAll/WriteFile fails.
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newViewerStore(filepath.Join(blocker, "viewers.json"))
	for _, bad := range []string{".", "..", "a/b", `a\b`} {
		if _, err := store.add(bad, "main", nil); err != ErrViewerInvalid {
			t.Fatalf("add(%q) err = %v, want ErrViewerInvalid", bad, err)
		}
	}
	if _, err := store.add("Alice", "main", nil); err == nil {
		t.Fatal("expected save error when parent path is a regular file")
	}
	if got := store.list(); len(got) != 0 {
		t.Fatalf("viewers mutated in memory despite failed save: %+v", got)
	}
}

func TestPlaybackIgnoresEOFProbeAndFailedStatusAndFlushes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	now := time.Date(2026, 12, 5, 2, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return now }

	req := httptest.NewRequest(http.MethodGet, "/play/usenet/abc", nil)
	info := playbackInfo{Kind: "movie", Title: "Test Film", SizeBytes: 100 << 20}

	// Failed HTTP 503 response must not report bytes or show as playing.
	rec := httptest.NewRecorder()
	reportFail := tracker.begin("fail-key", requestViewer{Profile: "main"}, info, req, 0)
	cwFail := &countingWriter{ResponseWriter: rec, report: reportFail}
	cwFail.WriteHeader(http.StatusServiceUnavailable)
	_, _ = cwFail.Write([]byte("unavailable"))
	reportFail(cwFail.sent, true)
	if live, _ := tracker.snapshot(); len(live) != 0 {
		t.Fatalf("failed 503 request showed in live sessions: %+v", live)
	}

	// Normal streaming of 2 MiB from byte 0, followed by a tiny EOF Cues probe.
	report1 := tracker.begin("ok-key", requestViewer{Name: "Viewer", Profile: "main"}, info, req, 0)
	report1(2<<20, true)
	reportEOF := tracker.begin("ok-key", requestViewer{Name: "Viewer", Profile: "main"}, info, req, (99 << 20))
	reportEOF(64<<10, true)

	live, _ := tracker.snapshot()
	if len(live) != 1 {
		t.Fatalf("live count = %d, want 1", len(live))
	}
	if live[0].PositionBytes != 2<<20 {
		t.Fatalf("PositionBytes = %d, want %d (EOF probe must not jump progress)", live[0].PositionBytes, 2<<20)
	}

	// Flush on shutdown persists the session into history.
	tracker.flush()
	reloaded := newPlaybackTracker(path)
	reloaded.now = func() time.Time { return now }
	_, history := reloaded.snapshot()
	if len(history) != 1 || history[0].Title != "Test Film" {
		t.Fatalf("flushed history = %+v, want 1 entry for Test Film", history)
	}
}

func TestDiscardCommittedPreparationIntentRemovesUnusedRecord(t *testing.T) {
	stateDir := t.TempDir()
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	p := &preparedStream{At: time.Now(), done: make(chan struct{})}
	if err := writeJSONState(u.recordPath(id), p, 0o600); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	u.streams[id] = p
	u.mu.Unlock()
	u.discardPreparationIntent(id, p, true)
	if !p.SkipBlock {
		t.Fatal("discarded preparation placeholder did not keep local failures unblocked")
	}
	select {
	case <-p.done:
	default:
		t.Fatal("discarded preparation placeholder was not completed")
	}
	u.mu.Lock()
	cached := u.streams[id]
	removing := u.recordRemoving[id]
	u.mu.Unlock()
	if cached != nil || removing != nil {
		t.Fatalf("state after discard = cached:%v removing:%v, want both cleared", cached, removing != nil)
	}
	if _, err := os.Stat(u.recordPath(id)); !os.IsNotExist(err) {
		t.Fatalf("committed intent record still exists: err=%v", err)
	}
}

func TestStartPreparationCapacityErrorDoesNotBlockRelease(t *testing.T) {
	stateDir := t.TempDir()
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111119"
	if err := writeJSONState(u.recordPath(id), &preparedStream{URL: "/nuvio/ready/movie.mkv", At: time.Now()}, 0o600); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	for i := 0; i < 1024; i++ {
		key := fmt.Sprintf("11111111-1111-4111-8111-%012d", i+1000)
		u.streams[key] = &preparedStream{URL: "/nuvio/running/movie.mkv", At: time.Now(), done: make(chan struct{})}
	}
	u.mu.Unlock()
	_, err := u.startPreparation(context.Background(), id)
	if err == nil || blockablePrepareError(err) {
		t.Fatalf("startPreparation capacity error = %v blockable=%v, want non-blocking local failure", err, blockablePrepareError(err))
	}
}
