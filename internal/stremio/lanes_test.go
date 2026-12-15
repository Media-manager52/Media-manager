package stremio

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeLanePauses struct {
	mu     sync.Mutex
	paused map[string]bool
}

func (f *fakeLanePauses) LanePaused(_ context.Context, lane string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.paused[lane], nil
}

func (f *fakeLanePauses) set(lane string, paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.paused == nil {
		f.paused = map[string]bool{}
	}
	f.paused[lane] = paused
}

// TestPausedPremeasureLaneSkipsItsRunAndResumeWaitsForTheSchedule proves a
// paused night premeasure lane skips the due run, and resuming the lane does
// not start an immediate extra run; the next scheduled time still runs.
func TestPausedPremeasureLaneSkipsItsRunAndResumeWaitsForTheSchedule(t *testing.T) {
	start := time.Date(2026, 12, 15, 3, 44, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	a := newSchedulerTestAddon(t, clk, "03:45", true)
	lanes := &fakeLanePauses{paused: map[string]bool{LanePremeasure: true}}
	a.lanes = lanes
	startNightScheduler(t, a)

	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	scheduled := time.Date(2026, 12, 15, 3, 45, 0, 0, copenhagen)
	clk.waitTimerAt(t, scheduled)
	clk.Advance(scheduled.Sub(clk.Now()))
	next := clk.waitTimerAt(t, nextPremeasure(scheduled, "03:45"))
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("runs while paused = %d, want 0", got)
	}

	lanes.set(LanePremeasure, false)
	clk.Advance(time.Minute)
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("resuming started an immediate run: history=%d", got)
	}
	if active := clk.active(); len(active) != 1 || active[0] != next {
		t.Fatalf("resuming moved the schedule: active=%v", timerTimes(active))
	}
	clk.Advance(next.at.Sub(clk.Now()))
	waitPremeasureHistory(t, a, 1)
}

// TestPausingPremeasureMidRunFinishesCurrentFilmAndSkipsTheRest proves a
// running lane finishes the film it is on, then stops before taking the next
// and records a Danish pause reason.
func TestPausingPremeasureMidRunFinishesCurrentFilmAndSkipsTheRest(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	lanes := &fakeLanePauses{paused: map[string]bool{}}
	m.onPrepare = func(string) { lanes.set(LanePremeasure, true) }
	a := newPremeasureAddon(t, m, "en")
	a.cfg.PremeasureDepth = 1
	a.lanes = lanes
	snapshot, err := parseCatalogSnapshot([]byte(`{"catalogs":{"kids-film":[
		{"id":"tt0000001","type":"movie","name":"Film","releaseInfo":"2019"},
		{"id":"tt0000002","type":"movie","name":"Film 2","releaseInfo":"2019"}
	]}}`), "lane-test.json")
	if err != nil {
		t.Fatal(err)
	}
	a.snapshot.Store(snapshot)

	a.premeasurePass(context.Background(), time.Time{})

	if len(m.prepares) != 1 || m.prepares[0] != idDanish {
		t.Fatalf("prepares after pausing mid-run = %v, want only the current film's upload", m.prepares)
	}
	report := readPremeasureTestReport(t, a)
	if len(report.Films) != 2 || report.Films[0].Outcome != premeasureLibrary && report.Films[0].Outcome != premeasureCovered && report.Films[0].Outcome != premeasureReady {
		t.Fatalf("completed film result = %+v", report.Films)
	}
	if report.Films[1].Reason != "Nattekørslen er sat på pause" {
		t.Fatalf("paused film reason = %q, want Danish pause reason", report.Films[1].Reason)
	}
}

// TestPausedExploreLaneSkipsSpeculativeMeasuring proves the explore lane is
// skipped while paused with a Danish reason and without preparing an upload.
func TestPausedExploreLaneSkipsSpeculativeMeasuring(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"}},
		audio:    map[string][]string{idPlain: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(1)
	lanes := &fakeLanePauses{paused: map[string]bool{LaneExplore: true}}
	a.lanes = lanes

	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])

	if result.Outcome != premeasureMissing || result.Reason != "Udforskning er sat på pause" {
		t.Fatalf("result while explore paused = %+v, want missing with Danish pause reason", result)
	}
	if len(m.prepares) != 0 || a.usenet.exploreLeft.Load() != 1 {
		t.Fatalf("explored while paused: prepares=%v budget=%d", m.prepares, a.usenet.exploreLeft.Load())
	}
}

// TestPausedCatalogRefreshLaneSkipsTheRebuild proves the scheduled catalog
// rebuild is skipped without checking or consuming its due run while paused,
// and runs again once resumed.
func TestPausedCatalogRefreshLaneSkipsTheRebuild(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	cfg := config{
		CatalogConfig:   filepath.Join(data, "config", "catalogs.json"),
		CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"),
		TMDBToken:       "own-token",
	}
	lanes := &fakeLanePauses{paused: map[string]bool{LaneCatalogRefresh: true}}
	a := &addon{cfg: cfg, lanes: lanes}
	if err := os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 30, "b": 30})), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	dueCalls := 0
	if ok := a.refreshScheduledCatalog(context.Background(), script, Secrets{}, func() bool {
		dueCalls++
		return true
	}); ok {
		t.Fatal("catalog rebuild ran while paused")
	}
	if dueCalls != 0 {
		t.Fatalf("due checked %d times while paused, want 0", dueCalls)
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err == nil {
		t.Fatal("catalog snapshot installed while paused")
	}

	lanes.set(LaneCatalogRefresh, false)
	if ok := a.refreshScheduledCatalog(context.Background(), script, Secrets{}, func() bool {
		dueCalls++
		return true
	}); !ok {
		t.Fatal("catalog rebuild did not run after resume")
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err != nil {
		t.Fatalf("catalog snapshot not installed after resume: %v", err)
	}
}
