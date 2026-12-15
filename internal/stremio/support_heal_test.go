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

const supportPreparedRel = "/movies/Frost.2013.ENGLISH.1080p/Frost.2013.mkv"

type memoryFailures struct {
	mu       sync.Mutex
	failures []ReleaseFailure
}

func (m *memoryFailures) List(context.Context, time.Time) ([]ReleaseFailure, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ReleaseFailure(nil), m.failures...), nil
}

func (m *memoryFailures) Add(_ context.Context, failure ReleaseFailure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures = append(m.failures, failure)
	return nil
}

func (m *memoryFailures) Remove(_ context.Context, scopeKey, releaseKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.failures[:0]
	for _, failure := range m.failures {
		if failure.ScopeKey != scopeKey || failure.ReleaseKey != releaseKey {
			kept = append(kept, failure)
		}
	}
	m.failures = kept
	return nil
}

func (m *memoryFailures) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.failures)
}

func supportHealTestAddon(t *testing.T, search func(measured bool) []map[string]any, measuredAfterPrepare bool) (*addon, *Server, *fakeSupport, *memoryBans, *memoryFailures) {
	t.Helper()
	t.Cleanup(func() {
		setReleaseBans(nil)
		setReleaseFailures(nil, time.Now())
	})
	setReleaseBans(nil)
	setReleaseFailures(nil, time.Now())

	var mu sync.Mutex
	measured := false
	preparedRel := supportPreparedRel
	altmount := t.TempDir()
	fullPath := filepath.Join(altmount, filepath.FromSlash(strings.TrimPrefix(preparedRel, "/")))
	mockMM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		current := measured
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"releases": search(current)}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/streaming/releases/") && strings.HasSuffix(r.URL.Path, "/prepare"):
			if !measuredAfterPrepare {
				http.Error(w, `{"error":{"code":"streaming_preparation_failed"}}`, http.StatusBadGateway)
				return
			}
			if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if err := os.WriteFile(fullPath, []byte("video"), 0o644); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			mu.Lock()
			measured = true
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"path": preparedRel}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/streaming/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"status": "healthy"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mockMM.Close)

	cfg := config{
		UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: altmount, MMBaseURL: mockMM.URL, MMOwnerToken: "owner-token",
		PublicBaseURL: "https://stremio.example.test", AddonToken: strings.Repeat("a", 32),
	}
	a := newAddon(cfg, newMediaManager(mockMM.URL, "owner-token", mockMM.Client()), cinemeta{})
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{
		"tt2294629": {ID: "tt2294629", Type: "movie", Name: "Frost", ReleaseInfo: "2013"},
		"tt9999999": {ID: "tt9999999", Type: "movie", Name: "Other", ReleaseInfo: "2013"},
	}})
	support := &fakeSupport{}
	bans := &memoryBans{}
	failures := &memoryFailures{}
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{{
		RecordID: "rec-liv", ViewerID: "liv", Viewer: "Liv", Profile: "main", Kind: "movie", Title: "Frost", IMDb: "tt2294629",
		Release: "Frost.2013.ENGLISH.1080p", Indexer: "NZBgeek", LastActivity: time.Now().UTC(),
	}}
	server := &Server{bans: bans, failures: failures, support: support, profiles: []*addon{a}, tracker: tracker}
	return a, server, support, bans, failures
}

func supportRelease(id, title string, measured, danishAudio bool) map[string]any {
	release := map[string]any{"id": id, "title": title, "indexer": "NZBgeek"}
	if measured {
		lang := "en"
		if danishAudio {
			lang = "da"
		}
		release["facts"] = []map[string]any{
			{"name": "media_measured", "values": []string{"true"}, "state": "observed"},
			{"name": "measured_path", "values": []string{supportPreparedRel}, "state": "observed"},
			{"name": "audio_languages", "values": []string{lang}, "state": "observed"},
		}
	}
	return release
}

func supportReport(category, release string) SupportReport {
	return SupportReport{
		ViewerID: "liv", Viewer: "Liv", SessionID: "rec-liv", Title: "Frost", IMDb: "tt2294629", Kind: "movie", Category: category,
		Telemetry: map[string]any{"release": release, "indexer": "NZBgeek"},
	}
}

func TestLanguageReportMeasuresAndBansReleaseForOnlyThatTitle(t *testing.T) {
	oldPoll, oldWait := supportHealPoll, supportHealWait
	supportHealPoll, supportHealWait = 5*time.Millisecond, time.Second
	t.Cleanup(func() { supportHealPoll, supportHealWait = oldPoll, oldWait })

	const id, release = "11111111-1111-4111-8111-111111111111", "Frost.2013.ENGLISH.1080p"
	a, server, support, _, _ := supportHealTestAddon(t, func(measured bool) []map[string]any {
		return []map[string]any{supportRelease(id, release, measured, false)}
	}, true)

	server.healSupportReport(context.Background(), supportReport("danish_audio", release), "ticket-1", a)
	if len(support.actions) != 1 || len(support.replies) != 1 {
		t.Fatalf("actions=%+v replies=%+v", support.actions, support.replies)
	}
	action := support.actions[0]
	if action.Kind != supportActionBan || action.Status != supportActionApply || action.UndoKey == "" || action.Release != release {
		t.Fatalf("action = %+v", action)
	}
	if !strings.Contains(support.replies[0], "en anden udgave") {
		t.Fatalf("viewer reply = %q", support.replies[0])
	}
	movie := target{Kind: "movie", IMDb: "tt2294629"}
	other := target{Kind: "movie", IMDb: "tt9999999"}
	if !releaseBannedFor(movie, release) || releaseBannedFor(other, release) || releaseBanned(release) {
		t.Fatalf("ban is not scoped to the reported title: movie=%v other=%v global=%v", releaseBannedFor(movie, release), releaseBannedFor(other, release), releaseBanned(release))
	}
	entries, err := a.usenet.searchEntries(context.Background(), movie)
	if err != nil || len(entries) != 0 {
		t.Fatalf("banned release still in the reported title's list: %+v %v", entries, err)
	}
	entries, err = a.usenet.searchEntries(context.Background(), other)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ban leaked to another title: %+v %v", entries, err)
	}
	if err := server.UnbanRelease(context.Background(), action.UndoKey); err != nil {
		t.Fatal(err)
	}
	if releaseBannedFor(movie, release) {
		t.Fatal("undo did not lift the scoped ban")
	}
}

func TestWontStartReportSkipsReleaseForOnlyThatTitleUntilUndone(t *testing.T) {
	const id, release = "22222222-2222-4222-8222-222222222222", "Frost.2013.ENGLISH.1080p"
	a, server, support, _, failures := supportHealTestAddon(t, func(bool) []map[string]any {
		return []map[string]any{supportRelease(id, release, true, true)}
	}, false)

	server.healSupportReport(context.Background(), supportReport("wont_start", release), "ticket-2", a)
	if len(support.actions) != 1 || len(support.replies) != 1 {
		t.Fatalf("actions=%+v replies=%+v", support.actions, support.replies)
	}
	action := support.actions[0]
	if action.Kind != supportActionFail || action.Status != supportActionApply || action.ScopeKey == "" || action.ReleaseKey == "" {
		t.Fatalf("action = %+v", action)
	}
	if !strings.Contains(support.replies[0], "en anden udgave") {
		t.Fatalf("viewer reply = %q", support.replies[0])
	}
	movie := target{Kind: "movie", IMDb: "tt2294629"}
	other := target{Kind: "movie", IMDb: "tt9999999"}
	if !releaseFailedFor(movie, release) || releaseFailedFor(other, release) || failures.count() != 1 {
		t.Fatalf("failed scope movie=%v other=%v stored=%d", releaseFailedFor(movie, release), releaseFailedFor(other, release), failures.count())
	}
	entries, err := a.usenet.searchEntries(context.Background(), movie)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed release still listed for that title: %+v %v", entries, err)
	}
	entries, err = a.usenet.searchEntries(context.Background(), other)
	if err != nil || len(entries) != 1 {
		t.Fatalf("failure leaked to another title: %+v %v", entries, err)
	}
	if err := server.ClearReleaseFailure(context.Background(), action.ScopeKey, action.ReleaseKey); err != nil {
		t.Fatal(err)
	}
	if releaseFailedFor(movie, release) {
		t.Fatal("undo did not clear the title-scoped failure")
	}
	entries, err = a.usenet.searchEntries(context.Background(), movie)
	if err != nil || len(entries) != 1 {
		t.Fatalf("release did not return after undo: %+v %v", entries, err)
	}
}

func TestLanguageReportDoesNotBanMeasuredDanishOrUnmeasuredRelease(t *testing.T) {
	oldPoll, oldWait := supportHealPoll, supportHealWait
	supportHealPoll, supportHealWait = 5*time.Millisecond, 40*time.Millisecond
	t.Cleanup(func() { supportHealPoll, supportHealWait = oldPoll, oldWait })

	const id, release = "33333333-3333-4333-8333-333333333333", "Frost.2013.ENGLISH.1080p"
	t.Run("measured Danish audio is left alone", func(t *testing.T) {
		a, server, support, bans, _ := supportHealTestAddon(t, func(bool) []map[string]any {
			return []map[string]any{supportRelease(id, release, true, true)}
		}, false)
		server.healSupportReport(context.Background(), supportReport("wrong_language", release), "ticket-3", a)
		if len(support.actions) != 1 || support.actions[0].Status != supportActionNoChange || len(bans.bans) != 0 {
			t.Fatalf("action=%+v bans=%+v", support.actions, bans.bans)
		}
		if !strings.Contains(support.actions[0].Detail, "dansk tale") {
			t.Fatalf("detail = %q", support.actions[0].Detail)
		}
	})
	t.Run("failed measurement never bans", func(t *testing.T) {
		a, server, support, bans, _ := supportHealTestAddon(t, func(bool) []map[string]any {
			return []map[string]any{supportRelease(id, release, false, false)}
		}, false)
		server.healSupportReport(context.Background(), supportReport("danish_audio", release), "ticket-4", a)
		if len(support.actions) != 1 || support.actions[0].Status != supportActionFailed || len(bans.bans) != 0 {
			t.Fatalf("action=%+v bans=%+v", support.actions, bans.bans)
		}
	})
}

func TestNewSupportCategoriesAreSelectableAndSafe(t *testing.T) {
	for _, code := range []string{"wrong_language", "wont_start"} {
		if supportCategoryLabel(code) == "" {
			t.Fatalf("category %q has no label", code)
		}
		found := false
		for _, category := range supportCategories {
			if category.Code == code {
				found = true
			}
		}
		if !found {
			t.Fatalf("category %q is not offered on Min side", code)
		}
	}
	if !supportLanguageCategory("danish_audio") || !supportLanguageCategory("wrong_language") || supportLanguageCategory("wont_start") {
		t.Fatal("language report classification is wrong")
	}
}

type replyViewerSupport struct{ *fakeSupport }

func (r replyViewerSupport) ForViewer(ctx context.Context, viewerID, viewer, profile string) ([]SupportStatus, error) {
	statuses, err := r.fakeSupport.ForViewer(ctx, viewerID, viewer, profile)
	if err != nil || len(statuses) == 0 || len(r.replies) == 0 {
		return statuses, err
	}
	statuses[0].Reply = r.replies[len(r.replies)-1]
	return statuses, nil
}

func TestDanishAudioReportHidesReleaseShowsPlainMessageAndUndoRestores(t *testing.T) {
	const id, release = "44444444-4444-4444-8444-444444444444", "Frost.2013.ENGLISH.1080p"
	const wantReply = "Den udgave, du så, har ikke dansk tale. Næste gang du åbner titlen, viser vi en anden udgave."
	a, server, support, bans, failures := supportHealTestAddon(t, func(bool) []map[string]any {
		return []map[string]any{supportRelease(id, release, true, false)}
	}, false)
	report := supportReport("danish_audio", release)
	ticketID, err := support.Report(context.Background(), report)
	if err != nil {
		t.Fatal(err)
	}
	server.healSupportReport(context.Background(), report, ticketID, a)
	if len(support.actions) != 1 || len(support.replies) != 1 {
		t.Fatalf("actions=%+v replies=%+v", support.actions, support.replies)
	}
	action := support.actions[0]
	if action.Kind != supportActionBan || action.Status != supportActionApply || action.UndoKey == "" || action.Release != release {
		t.Fatalf("action = %+v", action)
	}
	if support.replies[0] != wantReply {
		t.Fatalf("viewer reply = %q, want %q", support.replies[0], wantReply)
	}
	cases := portalCases(context.Background(), replyViewerSupport{support}, Viewer{ID: "liv", Name: "Liv", Profile: "main"})
	if len(cases) != 1 || cases[0].Category != "Mangler dansk tale" || cases[0].Reply != wantReply {
		t.Fatalf("Min side cases = %+v", cases)
	}
	movie := target{Kind: "movie", IMDb: "tt2294629"}
	other := target{Kind: "movie", IMDb: "tt9999999"}
	if !releaseBannedFor(movie, release) || releaseBannedFor(other, release) || len(bans.bans) != 1 || failures.count() != 0 {
		t.Fatalf("ban movie=%v other=%v bans=%+v failures=%d", releaseBannedFor(movie, release), releaseBannedFor(other, release), bans.bans, failures.count())
	}
	if entries, err := a.usenet.searchEntries(context.Background(), movie); err != nil || len(entries) != 0 {
		t.Fatalf("banned release still listed for the reported title: %+v %v", entries, err)
	}
	if err := server.UnbanRelease(context.Background(), action.UndoKey); err != nil {
		t.Fatal(err)
	}
	if releaseBannedFor(movie, release) || len(bans.bans) != 0 {
		t.Fatal("owner undo did not lift the title-scoped ban")
	}
	if entries, err := a.usenet.searchEntries(context.Background(), movie); err != nil || len(entries) != 1 {
		t.Fatalf("undone release not restored for the reported title: %+v %v", entries, err)
	}
}

func TestRepeatedDanishAudioReportsDoNotCreateDuplicateBanActions(t *testing.T) {
	const id, release = "55555555-5555-4555-8555-555555555555", "Frost.2013.ENGLISH.1080p"
	a, server, support, bans, _ := supportHealTestAddon(t, func(bool) []map[string]any {
		return []map[string]any{supportRelease(id, release, true, false)}
	}, false)
	report := supportReport("danish_audio", release)
	server.healSupportReport(context.Background(), report, "ticket-a", a)
	server.healSupportReport(context.Background(), report, "ticket-b", a)
	if len(bans.bans) != 1 {
		t.Fatalf("repeated reports stored %d bans: %+v", len(bans.bans), bans.bans)
	}
	applied := 0
	for _, action := range support.actions {
		if action.Kind == supportActionBan && action.Status == supportActionApply {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("repeated reports applied %d ban actions: %+v", applied, support.actions)
	}
	if len(support.actions) != 2 || support.actions[1].Status != supportActionNoChange || !strings.Contains(support.actions[1].Detail, "allerede skjult") {
		t.Fatalf("second report was not a no-change check: %+v", support.actions)
	}
}

func TestDanishAudioReportOnMeasuredDanishReleaseChangesNothing(t *testing.T) {
	const id, release = "66666666-6666-4666-8666-666666666666", "Frost.2013.ENGLISH.1080p"
	a, server, support, bans, failures := supportHealTestAddon(t, func(bool) []map[string]any {
		return []map[string]any{supportRelease(id, release, true, true)}
	}, false)
	server.healSupportReport(context.Background(), supportReport("danish_audio", release), "ticket-danish", a)
	if len(support.actions) != 1 || support.actions[0].Status != supportActionNoChange {
		t.Fatalf("actions=%+v", support.actions)
	}
	for _, reply := range support.replies {
		if reply != "" {
			t.Fatalf("Danish audio release got a viewer reply %q", reply)
		}
	}
	if !strings.Contains(support.actions[0].Detail, "dansk tale") {
		t.Fatalf("detail = %q", support.actions[0].Detail)
	}
	if len(bans.bans) != 0 || failures.count() != 0 {
		t.Fatalf("Danish audio release changed: bans=%+v failures=%d", bans.bans, failures.count())
	}
	entries, err := a.usenet.searchEntries(context.Background(), target{Kind: "movie", IMDb: "tt2294629"})
	if err != nil || len(entries) != 1 {
		t.Fatalf("Danish audio release was removed from the list: %+v %v", entries, err)
	}
}
