package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStreamLimitRangeAndGuestPassDefault(t *testing.T) {
	for limit, want := range map[int]bool{-1: false, 0: true, 1: true, 5: true, 6: false} {
		if got := ValidMaxConcurrentStreams(limit); got != want {
			t.Fatalf("ValidMaxConcurrentStreams(%d) = %v, want %v", limit, got, want)
		}
	}
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	soon := time.Now().Add(time.Hour)
	guest, err := store.add("Gæst", "main", &soon)
	if err != nil || guest.MaxConcurrentStreams != 1 {
		t.Fatalf("guest default limit = %+v, %v", guest, err)
	}
	regular, err := store.add("Fast", "main", nil)
	if err != nil || regular.MaxConcurrentStreams != 0 {
		t.Fatalf("regular default limit = %+v, %v", regular, err)
	}
	six := 6
	if _, err := store.update("Fast", nil, nil, nil, &six, nil, nil); err != ErrViewerInvalid {
		t.Fatalf("limit 6 accepted: %v", err)
	}
	five := 5
	if updated, err := store.update("Fast", nil, nil, nil, &five, nil, nil); err != nil || updated.MaxConcurrentStreams != 5 {
		t.Fatalf("limit 5 rejected: %+v, %v", updated, err)
	}

	backend := &memoryViewerBackend{}
	backed, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "legacy.json"), backend)
	if err != nil {
		t.Fatal(err)
	}
	guest, err = backed.add("Gæst 2", "kids", &soon)
	if err != nil || guest.MaxConcurrentStreams != 1 {
		t.Fatalf("backend guest default limit = %+v, %v", guest, err)
	}
	backend.mu.Lock()
	saved := append([]Viewer(nil), backend.viewers...)
	backend.mu.Unlock()
	if len(saved) != 1 || saved[0].MaxConcurrentStreams != 1 {
		t.Fatalf("persisted guest = %+v", saved)
	}
}

func TestOverLimitServesMessageVideoAndOwnerSeesIt(t *testing.T) {
	mm, root := fixture(t)
	_, addon := newTestAddon(t, mm, root)
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := store.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	var generated []string
	tracker.messageVideoFn = func(_ context.Context, message string) ([]byte, error) {
		generated = append(generated, message)
		return []byte("FAKE-MESSAGE-VIDEO"), nil
	}
	handler, err := newProfileHandler(store, tracker, addon)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	viewer := requestViewer{Name: "Liv", Profile: "main"}
	start := func(name, imdb string) func(int64, bool) {
		slug := strings.ReplaceAll(name, " ", "")
		r := httptest.NewRequest(http.MethodGet, "/play/"+slug+"/x.mkv", nil)
		r.RemoteAddr = "198.51.100.10:1234"
		key := playbackRequestKey(viewer, "play/"+slug, r)
		report, status := tracker.admit(key, viewer, playbackInfo{Kind: "movie", Title: name, IMDb: imdb}, r, 0, nil)
		if status != 0 {
			t.Fatalf("first stream %s refused: %d", name, status)
		}
		report(5<<20, false)
		return report
	}
	reportA := start("Film A", "tt1111111")
	reportB := start("Film B", "tt2222222")
	defer func() { reportA(5<<20, true); reportB(5<<20, true) }()

	// The owner changes the limit live to 2 while both streams are active.
	two := 2
	if _, err := store.update("Liv", nil, nil, nil, &two, nil, nil); err != nil {
		t.Fatal(err)
	}

	// A third title gets the short Danish message video instead of the film.
	response, body := get(t, server.URL+"/"+liv.Token+"/play/file-matrix/The.Matrix.1999.mkv")
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "video/mp4" || body != "FAKE-MESSAGE-VIDEO" {
		t.Fatalf("over-limit play: %d %q %s", response.StatusCode, body, response.Header.Get("Content-Type"))
	}
	if len(generated) != 1 || generated[0] != "Der ses allerede på 2 skærme" {
		t.Fatalf("generated messages = %v", generated)
	}
	live, _ := tracker.snapshot()
	var messageSession *PlaybackSession
	for i := range live {
		if live[i].Kind == playbackKindMessage {
			messageSession = &live[i]
		}
	}
	if messageSession == nil || messageSession.Title != "Der ses allerede på 2 skærme" || messageSession.Viewer != "Liv" || messageSession.FailureCode != concurrentLimitFailure {
		t.Fatalf("message session not visible on Afspilning: %+v", live)
	}
	if tracker.liveCount() != 2 {
		t.Fatalf("message video counted as an active stream: %d", tracker.liveCount())
	}

	// The owner can end the message entry with the same terminate action.
	if found, _ := tracker.terminate(messageSession.ID); !found {
		t.Fatal("terminate message session not found")
	}

	// Opening a stream list over the limit returns one message stream entry.
	response, body = get(t, server.URL+"/"+liv.Token+"/stream/movie/tt0133093.json")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream list status %d", response.StatusCode)
	}
	var list struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Streams) != 1 || list.Streams[0]["title"] != "Der ses allerede på 2 skærme" || !strings.Contains(list.Streams[0]["url"].(string), liv.Token+"/besked") {
		t.Fatalf("stream list = %s", body)
	}

	// Playing that entry serves the message video and records it on Afspilning.
	response, body = get(t, server.URL+"/"+liv.Token+"/besked")
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "video/mp4" || body != "FAKE-MESSAGE-VIDEO" {
		t.Fatalf("message endpoint: %d %q", response.StatusCode, body)
	}
	live, _ = tracker.snapshot()
	found := false
	for _, session := range live {
		if session.Kind == playbackKindMessage && session.Title == "Der ses allerede på 2 skærme" {
			found = true
		}
	}
	if !found {
		t.Fatalf("message endpoint not shown on Afspilning: %+v", live)
	}
}

func TestOverLimitAtOneStreamUsesSingularMessage(t *testing.T) {
	tracker := newPlaybackTracker("")
	viewer := requestViewer{Name: "Liv", Profile: "main", MaxConcurrentStreams: 1}
	r := httptest.NewRequest(http.MethodGet, "/play/a/a.mkv", nil)
	r.RemoteAddr = "198.51.100.20:4321"
	key := playbackRequestKey(viewer, "play/a", r)
	report, status := tracker.admit(key, viewer, playbackInfo{Kind: "movie", Title: "A", IMDb: "tt1"}, r, 0, nil)
	if status != 0 {
		t.Fatal(status)
	}
	report(5<<20, true)
	message, blocked := tracker.limitMessageFor(viewer, playbackInfo{Kind: "movie", Title: "B", IMDb: "tt2"}, clientAddress(r))
	if !blocked || message != "Der ses allerede på 1 skærm" {
		t.Fatalf("limit message = %q, %v", message, blocked)
	}
}

func TestGenerateMessageVideoIsAnMP4(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	raw, err := generateMessageVideo(context.Background(), "Der ses allerede på 2 skærme")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 100 || len(raw) > messageVideoMaxBytes || string(raw[4:8]) != "ftyp" {
		t.Fatalf("generated video has %d bytes and is not an MP4", len(raw))
	}
}

type recordingLimitRefusals struct {
	mu      sync.Mutex
	viewers []string
	at      []time.Time
}

func (r *recordingLimitRefusals) RecordStreamLimitRefusal(_ context.Context, viewer string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.viewers = append(r.viewers, viewer)
	r.at = append(r.at, at)
	return nil
}

func (r *recordingLimitRefusals) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.viewers)
}

func TestStreamLimitRefusalIncrementsAggregateAndNormalPlaybackDoesNot(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	recorder := &recordingLimitRefusals{}
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	tracker.refusals = recorder
	viewer := requestViewer{Name: "Liv", Profile: "main", MaxConcurrentStreams: 1}
	first := httptest.NewRequest(http.MethodGet, "/play/a/a.mkv", nil)
	first.RemoteAddr = "198.51.100.30:1000"
	keyA := playbackRequestKey(viewer, "play/a", first)
	report, status := tracker.admit(keyA, viewer, playbackInfo{Kind: "movie", Title: "A", IMDb: "tt1"}, first, 0, nil)
	if status != 0 {
		t.Fatalf("normal playback refused: %d", status)
	}
	if recorder.count() != 0 {
		t.Fatalf("normal playback recorded a refusal: %d", recorder.count())
	}
	report(5<<20, true)
	// Range reads of the same stream stay allowed and are not refusals.
	if _, status := tracker.admit(keyA, viewer, playbackInfo{Kind: "movie", Title: "A", IMDb: "tt1"}, first, 1024, nil); status != 0 || recorder.count() != 0 {
		t.Fatalf("range request status=%d refusals=%d", status, recorder.count())
	}

	second := httptest.NewRequest(http.MethodGet, "/play/b/b.mkv", nil)
	second.RemoteAddr = "198.51.100.31:2000"
	keyB := playbackRequestKey(viewer, "play/b", second)
	for i := 1; i <= 2; i++ {
		_, status := tracker.admit(keyB, viewer, playbackInfo{Kind: "movie", Title: "B", IMDb: "tt2"}, second, 0, nil)
		if status != http.StatusTooManyRequests {
			t.Fatalf("refusal %d status = %d, want 429", i, status)
		}
		if recorder.count() != i {
			t.Fatalf("refusals after %d refused request(s) = %d", i, recorder.count())
		}
	}
	recorder.mu.Lock()
	firstViewer, firstAt := recorder.viewers[0], recorder.at[0]
	recorder.mu.Unlock()
	if firstViewer != "Liv" || !firstAt.Equal(now) {
		t.Fatalf("recorded = %q at %v, want Liv at %v", firstViewer, firstAt, now)
	}
	message, blocked := tracker.limitMessageFor(viewer, playbackInfo{Kind: "movie", Title: "C", IMDb: "tt3"}, clientAddress(second))
	if !blocked || message != "Der ses allerede på 1 skærm" {
		t.Fatalf("limit message = %q, %v", message, blocked)
	}
	if recorder.count() != 2 {
		t.Fatalf("message lookup should not add a refusal: %d", recorder.count())
	}
}
