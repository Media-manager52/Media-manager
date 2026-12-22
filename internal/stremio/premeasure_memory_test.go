package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestARestartKeepsWhatIsLeftOfTodaysExploring(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	a.clock = newFakePremeasureClock(time.Date(2026, 12, 19, 5, 30, 0, 0, copenhagen))
	a.usenet.restoreExploreBudget()
	if left := a.usenet.exploreLeft.Load(); left != premeasureExplorePerRun {
		t.Fatalf("a new day starts with %d, want %d", left, premeasureExplorePerRun)
	}
	settle, refused := a.usenet.reserveNight(a.premeasureFilms()[0].target(), false, true)
	if refused != "" {
		t.Fatal(refused)
	}
	settle(premeasureAttempt{Grab: true})
	// The scheduler restores it at start, before the owner can try a title.
	restarted := newAddon(a.cfg, a.mm, cinemeta{})
	clk := newFakePremeasureClock(a.scheduleNow())
	restarted.clock = clk
	startNightScheduler(t, restarted)
	clk.waitTimers(t, 1)
	if left := restarted.usenet.exploreLeft.Load(); left != premeasureExplorePerRun-1 {
		t.Fatalf("after a restart %d are left, want %d", left, premeasureExplorePerRun-1)
	}
	restarted.clock = newFakePremeasureClock(a.scheduleNow().AddDate(0, 0, 1))
	restarted.usenet.restoreExploreBudget()
	if left := restarted.usenet.exploreLeft.Load(); left != premeasureExplorePerRun {
		t.Fatalf("yesterday's use counts today: %d", left)
	}
}

func TestADeclinedPreparationGivesTheExploringBack(t *testing.T) {
	m := &premeasureMM{releases: []usenetRelease{{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One", Cached: true}}}
	a := newPremeasureAddon(t, m, "en")
	media := m.handler(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/prepare") {
			media.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-MM-Grab", "false")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"streaming_background_deferred"}}`))
	}))
	t.Cleanup(server.Close)
	a.cfg.MMBaseURL = server.URL
	work, _ := meteredPreparation(t.Context(), true)
	if _, err := a.usenet.prepare(work, idDanish); !errors.Is(err, errBackgroundDeferred) || errors.Is(err, errDeadRelease) {
		t.Fatalf("a declined preparation is not recognised: %v", err)
	}
	// So the night job counts it as not started: the title may explore again.
	a.usenet.exploreLeft.Store(1)
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if len(result.Attempts) != 1 || !result.Attempts[0].Explored || !result.Attempts[0].aborted || !result.Limited {
		t.Fatalf("result = %+v", result)
	}
	if left := a.usenet.exploreLeft.Load(); left != 1 {
		t.Fatalf("a preparation that never started used the day's exploring: %d left", left)
	}
}

func TestAForgottenFailureDoesNotSkipAnUploadForAWeek(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	movie := target{Kind: "movie", IMDb: "tt0000001"}
	info := choiceInfo{target: movie, title: "Film.2019.NORDiC.1080p-B", healthKey: "key"}
	failed := &prepareFailure{safe: true, countable: true} // skipped after two nights
	setNight(a, 0)
	a.usenet.noteNightError(movie, info, "x", failed)
	setNight(a, 16)
	a.usenet.noteNightError(movie, info, "x", failed)
	if a.usenet.nightSkips(movie)[info.healthKey] {
		t.Fatal("a failure from over two weeks ago still counted")
	}
	setNight(a, 17)
	a.usenet.noteNightError(movie, info, "x", failed)
	if !a.usenet.nightSkips(movie)[info.healthKey] {
		t.Fatal("two nights in a row were not enough")
	}
}

func TestOldCheckedOutcomesAreForgottenButNotTheMeasureSets(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	u := a.usenet
	old := premeasureCheck{At: time.Now().Add(-premeasureRecheck - time.Hour), Outcome: premeasureLibrary}
	recent := premeasureCheck{At: time.Now().Add(-premeasureRecheck + time.Hour), Outcome: premeasureMissing}
	u.premeasured.mu.Lock()
	u.premeasured.measure = &premeasureMeasureSet{Films: []string{"tt0000005"}}
	u.premeasured.checked = map[string]premeasureCheck{"tt0000005": old, "tt0000006": recent}
	for episode := range 50 {
		u.premeasured.checked[fmt.Sprintf("tt0000007:1:%d", episode+2)] = old
	}
	u.premeasured.mu.Unlock()
	u.rememberChecked(premeasureResult{IMDb: "tt0000001", Outcome: premeasureMissing})
	raw, err := os.ReadFile(u.premeasurePath("checked.json"))
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]premeasureCheck
	if err := json.Unmarshal(raw, &kept); err != nil || len(kept) != 3 {
		t.Fatalf("kept %d outcomes, want 3: %s", len(kept), raw)
	}
	for _, key := range []string{"tt0000001", "tt0000005", "tt0000006"} {
		if _, ok := kept[key]; !ok {
			t.Errorf("%s was forgotten", key)
		}
	}
}
