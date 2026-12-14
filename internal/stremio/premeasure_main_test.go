package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlaybackKnownExpiresAndBeginRecoversMetadata(t *testing.T) {
	now := time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "Nickolai", Profile: "main"}
	key := "main|Nickolai|usenet/90180e8a-d578-4499-9b04-73000fd6078f"
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("User-Agent", "Android")
	req.RemoteAddr = "203.0.113.5:1234"

	initial := playbackInfo{
		Kind:      "series",
		Title:     "Tulsa King",
		Year:      2022,
		Season:    2,
		Episode:   9,
		IMDb:      "tt16358384",
		Poster:    "https://example.test/poster.jpg",
		Release:   "Tulsa.King.S02E09.1080p.WEB-DL",
		Source:    "Usenet",
		Quality:   "1080p",
		SizeBytes: 2_000_000_000,
	}
	report := tracker.begin(key, viewer, initial, req, 0)
	report(2<<20, true)

	if !tracker.known(key) {
		t.Fatal("expected active session to be known")
	}

	// Advance past idle timeout: known() must expire the session and report false
	// so callers re-describe playback instead of creating a blank session.
	now = now.Add(playbackEndAfter + time.Minute)
	if tracker.known(key) {
		t.Fatal("expected idle-expired session not to be known")
	}

	// Even if begin() is subsequently called with an empty playbackInfo (for
	// example after a restart whose choice record was pruned), it must recover
	// the title and source from playback history rather than recording blanks.
	resumed := tracker.begin(key, viewer, playbackInfo{}, req, 2<<20)
	resumed(3<<20, true)

	sess, ok := tracker.session(key)
	if !ok {
		t.Fatal("expected resumed live session")
	}
	if sess.Title != "Tulsa King" || sess.Source != "Usenet" || sess.Kind != "series" || sess.Episode != 9 {
		t.Fatalf("expected recovered metadata, got %+v", sess)
	}
}

func TestPlaybackBackfillsUntitledLiveSession(t *testing.T) {
	now := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "Mikkel", Profile: "main"}
	key := "main|Mikkel|usenet/ce665efe-d920-49d1-8485-32d05f21539a"
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("User-Agent", "mpv")
	req.RemoteAddr = "203.0.113.9:1234"

	first := tracker.begin(key, viewer, playbackInfo{Source: "Usenet"}, req, 0)
	first(2<<20, true)
	if tracker.known(key) {
		t.Fatal("expected untitled live session not to report known")
	}

	second := tracker.begin(key, viewer, playbackInfo{
		Kind:    "movie",
		Title:   "Druk",
		Year:    2020,
		IMDb:    "tt10288566",
		Source:  "Usenet",
		Quality: "1080p",
	}, req, 2<<20)
	second(2<<20, true)

	if !tracker.known(key) {
		t.Fatal("expected backfilled live session to report known")
	}
	sess, ok := tracker.session(key)
	if !ok || sess.Title != "Druk" || sess.Kind != "movie" || sess.IMDb != "tt10288566" || sess.Source != "Usenet" {
		t.Fatalf("expected backfilled live session, got ok=%v sess=%+v", ok, sess)
	}
}

func TestMainPremeasureSettingsIsolatedFromKids(t *testing.T) {
	t.Setenv("STREMIO_PREMEASURE_AT", "04:45")
	t.Setenv("STREMIO_PREMEASURE_DEPTH", "10")
	t.Setenv("STREMIO_PREMEASURE_ROWS", "danish-movies-nye-danske-film,english-movies-populre-film-lige-nu")
	t.Setenv("STREMIO_KIDS_PREMEASURE_AT", "05:30")
	t.Setenv("STREMIO_KIDS_PREMEASURE_DEPTH", "8")
	t.Setenv("STREMIO_KIDS_PREMEASURE_SCOPE", "catalog")

	var mainCfg config
	if err := loadPremeasureSettingsFor(&mainCfg, "PREMEASURE_"); err != nil {
		t.Fatalf("load main premeasure settings: %v", err)
	}
	if mainCfg.PremeasureAt != "04:45" || mainCfg.PremeasureDepth != 10 || mainCfg.PremeasureCatalog || len(mainCfg.PremeasureRows) != 2 {
		t.Fatalf("unexpected main config: %+v", mainCfg)
	}

	var kidsCfg config
	if err := loadPremeasureSettings(&kidsCfg); err != nil {
		t.Fatalf("load kids premeasure settings: %v", err)
	}
	if kidsCfg.PremeasureAt != "05:30" || kidsCfg.PremeasureDepth != 8 || !kidsCfg.PremeasureCatalog {
		t.Fatalf("unexpected kids config: %+v", kidsCfg)
	}
}

func TestMainPremeasureFilmsHomeScopeBoundedToFirstScreen(t *testing.T) {
	a := &addon{
		cfg: config{KidsMode: false, PremeasureDepth: 2, PremeasureCatalog: false},
		catalogs: &catalogSet{
			defs: []catalogDefinition{
				{ID: "home-row", Type: "movie", Home: true},
				{ID: "other-row", Type: "movie", Home: false},
			},
		},
	}
	a.snapshot.Store(&catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"home-row": {
				{ID: "tt0000001", Type: "movie", Name: "First"},
				{ID: "tt0000002", Type: "movie", Name: "Second"},
				{ID: "tt0000003", Type: "movie", Name: "Third"},
			},
			"other-row": {
				{ID: "tt0000004", Type: "movie", Name: "Fourth"},
			},
		},
	})
	films := a.premeasureFilms()
	if len(films) != 2 || films[0].ID != "tt0000001" || films[1].ID != "tt0000002" {
		t.Fatalf("expected only first screen (depth 2) on main home scope, got %+v", films)
	}
}

func TestPremeasureOneMainPreparesBestUniversalRelease(t *testing.T) {
	t.Cleanup(setPremeasureSearchGap(0))
	altmount := t.TempDir()
	stateDir := t.TempDir()
	preparedRel := "/movies/Good.Film.2025.2160p.WEB-DL.NORDiC/Good.Film.2025.mkv"
	fullPath := filepath.Join(altmount, filepath.FromSlash(strings.TrimPrefix(preparedRel, "/")))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}

	const (
		idCam = "11111111-1111-4111-8111-111111111111"
		idDV5 = "22222222-2222-4222-8222-222222222222"
		idOK  = "33333333-3333-4333-8333-333333333333"
	)
	var preparedIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/streaming/budgets":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"indexer": "NZBgeek", "enabled": true, "grabs": map[string]any{"limit": 1000, "used": 10, "remaining": 990}, "queries": map[string]any{"limit": 10000, "used": 100, "remaining": 9900}},
			}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/media"):
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"providers": []map[string]any{{"name": "NZBgeek", "state": "complete"}},
				"releases": []map[string]any{
					{"id": idCam, "title": "Good.Film.2025.HDCAM.1080p-BAD", "indexer": "NZBgeek", "facts": []map[string]any{{"name": "resolution", "values": []string{"1080p"}, "state": "inferred"}}},
					{"id": idDV5, "title": "Good.Film.2025.2160p.DV.WEB-DL-DV5", "indexer": "NZBgeek", "facts": []map[string]any{
						{"name": "media_measured", "values": []string{"true"}, "state": "observed"},
						{"name": "resolution", "values": []string{"2160p"}, "state": "observed"},
						{"name": "dv_profile", "values": []string{"5"}, "state": "observed"},
						{"name": "subtitle_languages", "values": []string{"da"}, "state": "observed"},
					}},
					{"id": idOK, "title": "Good.Film.2025.2160p.WEB-DL.NORDiC", "indexer": "NZBgeek", "facts": []map[string]any{
						{"name": "resolution", "values": []string{"2160p"}, "state": "observed"},
						{"name": "subtitle_languages", "values": []string{"da"}, "state": "observed"},
					}},
				},
			}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/streaming/releases/") && strings.HasSuffix(r.URL.Path, "/prepare"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/streaming/releases/"), "/prepare")
			preparedIDs = append(preparedIDs, id)
			if err := os.WriteFile(fullPath, []byte("video-data"), 0o644); err != nil {
				t.Fatal(err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"path": preparedRel}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := config{
		KidsMode:        false,
		UsenetEnabled:   true,
		UsenetStateDir:  stateDir,
		AltMountRoot:    altmount,
		MMBaseURL:       server.URL,
		MMOwnerToken:    "owner-token",
		PublicBaseURL:   "https://stremio.example.test",
		AddonToken:      strings.Repeat("a", 32),
		PremeasureDepth: 8,
	}
	a := newAddon(cfg, newMediaManager(server.URL, "owner-token", server.Client()), cinemeta{})
	a.snapshot.Store(&catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{"home": {{ID: "tt1234567", Type: "movie", Name: "Good Film", ReleaseInfo: "2025"}}},
		byID:     map[string]catalogSnapshotItem{"tt1234567": {ID: "tt1234567", Type: "movie", Name: "Good Film", ReleaseInfo: "2025"}},
	})

	res := a.premeasureOneMain(context.Background(), premeasureFilm{ID: "tt1234567", Kind: "movie", Name: "Good Film", Places: []string{"home #1"}, Phase: phaseFirstScreen})
	if res.Outcome != premeasureCovered {
		t.Fatalf("expected premeasureCovered, got %+v", res)
	}
	if len(preparedIDs) != 1 || preparedIDs[0] != idOK {
		t.Fatalf("expected only universal Danish release %s to be prepared, got %v", idOK, preparedIDs)
	}
	if res.Release != "Good.Film.2025.2160p.WEB-DL.NORDiC" {
		t.Fatalf("unexpected covered release: %+v", res)
	}
}
