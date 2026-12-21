package stremio

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A false name hint must not make a previously discoverable upload disappear.
func TestExploreAfterOneDisprovedHint(t *testing.T) {
	for _, quota := range []int32{0, 1} {
		m := &premeasureMM{releases: []usenetRelease{
			{ID: idEnglish, Title: "Film.2019.1080p.NORDiC.ENG-W", Indexer: "One"},
			{ID: idBluRay, Title: "Film.2019.1080p.BluRay-B", Indexer: "Two"},
		}, audio: map[string][]string{idEnglish: {"en"}, idBluRay: {"da"}}}
		a := newPremeasureAddon(t, m, "en")
		a.usenet.exploreLeft.Store(quota)
		got := a.premeasureOne(t.Context(), a.premeasureFilms()[0])
		if len(got.Attempts) != 1+int(quota) || (got.Outcome == premeasureCovered) != (quota > 0) || a.usenet.exploreLeft.Load() != 0 {
			t.Fatal(got)
		}
		if quota > 0 && !got.Attempts[1].Explored {
			t.Fatal("unaccounted exploration")
		}
		if quota == 0 && !got.Limited {
			t.Fatal("exhausted quota became a week-long negative")
		}
	}
}

func TestPriorityAndBoundOnDanishOriginal(t *testing.T) {
	releases := []usenetRelease{
		{ID: idWeb, Title: "Film.2019.FRENCH.1080p.WEB-DL-A", Indexer: "One"},
		{ID: idPlain, Title: "Film.2019.GERMAN.1080p.BluRay-X", Indexer: "Two"},
		{ID: idDanish, Title: "Film.2019.DKDUB.720p.WEB-DL-D", Indexer: "Two"},
	}
	for _, audio := range []string{"da", "en"} {
		m := &premeasureMM{releases: releases, audio: map[string][]string{idWeb: {"fr"}, idPlain: {"de"}, idDanish: {audio}}}
		a := newPremeasureAddon(t, m, "da")
		got := a.premeasureOne(t.Context(), a.premeasureFilms()[0])
		if len(m.prepares) == 0 || m.prepares[0] != idDanish {
			t.Fatalf("missed explicit audio hint %v", m.prepares)
		}
		if audio == "da" && (len(m.prepares) != 1 || got.Outcome != premeasureCovered) {
			t.Fatal(got)
		}
		if audio == "en" && (len(m.prepares) != 2 || !got.Limited || !strings.Contains(got.Reason, "budget")) {
			t.Fatal(got)
		}
		summary := a.usenet.selectionSummary(time.Now())
		if summary == nil || summary.UnknownCost != len(m.prepares) || summary.Grabs != 0 || len(summary.Recent[0].Skipped) == 0 {
			t.Fatal(summary)
		}
	}
}

func TestListMakesAtMostOnePreparationForMissingProfileGoal(t *testing.T) {
	m := &premeasureMM{releases: []usenetRelease{
		{ID: idWeb, Title: "Film.2019.FRENCH.1080p.WEB-DL-A", Indexer: "One"},
		{ID: idPlain, Title: "Film.2019.GERMAN.1080p.BluRay-X", Indexer: "Two"},
		{ID: idDanish, Title: "Film.2019.DKDUB.720p.WEB-DL-D", Indexer: "Two"},
	}, audio: map[string][]string{idDanish: {"da"}}}
	a := newPremeasureAddon(t, m, "en")
	a.cfg.MeasureOnOpen = true
	a.cfg.ReadyFirst = true
	tgt := a.premeasureFilms()[0].target()
	u := a.usenet
	streams, err := u.search(t.Context(), tgt)
	if err != nil {
		t.Fatal(err)
	}
	// An English ready card does not cover the children's profile.
	streams = append(streams, map[string]any{"name": readyShort, "url": "https://addon.invalid/play/example"})
	if u.listCovered(tgt, streams) {
		t.Fatal("English file stopped the kids search")
	}
	u.measureChoices(tgt, u.measureCandidates(tgt, streams, ""))
	if got := m.snapshotPrepares(); len(got) != 1 || got[0] != idDanish {
		t.Fatal(got)
	}
	fresh, err := u.search(withBackgroundSearch(t.Context()), tgt)
	if err != nil || !u.listCovered(tgt, fresh) {
		t.Fatalf("ready Danish release ignored %v %v", fresh, err)
	}
	if !u.measures.start(tgt) || u.measures.start(tgt) {
		t.Fatal("two owners of the same background target")
	}
	u.measures.finish(tgt)
}

func TestCachedUploadRespectsIdentityAndViewerReserve(t *testing.T) {
	u := &usenetService{}
	u.reserve.budgets = map[string]indexerBudget{"A": {Enabled: true, Grabs: budgetCount{Limit: 20, Remaining: 4}}}
	r := usenetRelease{ID: idWeb, Title: "Film.2019.DKDUB.1080p.WEB-DL-A", Indexer: "A"}
	if u.ownCopyUsable(r, true) {
		t.Fatal("allowed real grab")
	}
	r.Cached = true
	if !u.ownCopyUsable(r, true) {
		t.Fatal("rejected free grab")
	}
	r.Unreadable = true
	if u.ownCopyUsable(r, true) {
		t.Fatal("reused recent unreadable upload")
	}
	r.Indexer = "treasure-maps"
	r.Unreadable = false
	if u.ownCopyUsable(r, true) {
		t.Fatal("ignored provider exclusion")
	}
}

func TestNightBudgetSurvivesRestartAndReleasesConfirmedReuse(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	film := a.premeasureFilms()[0].target()
	a.clock = newFakePremeasureClock(time.Date(2026, 12, 19, 5, 30, 0, 0, copenhagen))
	u := a.usenet
	u.exploreLeft.Store(40)
	pay := func(cached, explore bool, attempt premeasureAttempt) {
		settle, err := u.reserveNight(film, cached, explore)
		if err != "" {
			t.Fatal(err)
		}
		settle(attempt)
	}
	pay(false, false, premeasureAttempt{})
	pay(false, false, premeasureAttempt{Grab: true})
	pay(false, true, premeasureAttempt{UnknownCost: true})
	b := newAddon(a.cfg, a.mm, cinemeta{})
	b.clock = a.clock
	u = b.usenet
	u.exploreLeft.Store(40)
	if _, refused := u.reserveNight(film, false, false); refused != titleBudgetUsed {
		t.Fatal("restart reset title budget")
	}
	if _, refused := u.reserveNight(film, true, true); refused == "" {
		t.Fatal("duplicate exploration")
	}
	pay(true, false, premeasureAttempt{})
	b.clock = newFakePremeasureClock(a.scheduleNow().AddDate(0, 0, 1))
	pay(false, true, premeasureAttempt{Grab: true})
}

func TestNightQueueGivesOtherTitlesTheirFirstTurn(t *testing.T) {
	m := &premeasureMM{releases: []usenetRelease{
		{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"},
		{ID: idTag, Title: "Film.2019.DANiSH.1080p.WEB-DL-B", Indexer: "One"},
	}, audio: map[string][]string{idEnglish: {"en"}, idTag: {"en"}}}
	a := newExploreTwoFilmAddon(t, m)
	a.clock = newFakePremeasureClock(time.Date(2026, 12, 19, 11, 0, 0, 0, copenhagen))
	var order []string
	m.onPrepare = func(string) { order = append(order, m.searches[len(m.searches)-1]) }
	films := []premeasureFilm{{ID: "tt0000001", Name: "Film One"}, {ID: "tt0000002", Name: "Film Two"}}
	var done, attempts int
	a.premeasureRun(t.Context(), films, []int{0, 1}, time.Time{}, func(i int, r premeasureResult) {
		done++
		attempts += len(r.Attempts)
		if r.Outcome != premeasureMissing {
			t.Error(r)
		}
	})
	if done != 2 || attempts != 2 || strings.Join(order, ",") != "tt0000001:0:0,tt0000002:0:0" {
		t.Fatal(done, attempts, order)
	}
}

func TestUnusedReservationOnlyReturnsToItsOriginalBudget(t *testing.T) {
	u := &usenetService{}
	u.reserve.budgets = map[string]indexerBudget{"A": {Enabled: true, Grabs: budgetCount{Limit: 20, Remaining: 6}}}
	info := choiceInfo{indexer: "A"}
	settle := u.reserveGrab(info)
	if settle == nil || u.reserveGrab(info) != nil {
		t.Fatal("viewer reserve spent twice")
	}
	free := &measurementCost{}
	free.state.Store(costFree)
	settle(free)
	settle = u.reserveGrab(info)
	if settle == nil {
		t.Fatal("failed to reclaim unused slot")
	}
	u.reserve.at = time.Now()
	settle(free)
	if !u.grabsReserved("A") {
		t.Fatal("inflated a newer budget")
	}
}

func TestDeferredCacheOnlyRequestDoesNotBlockViewer(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MM-Preparation") == "cached" {
			w.Header().Set("X-MM-Grab", "false")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"streaming_background_deferred"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/film/movie.mkv"}}`))
	}))
	t.Cleanup(server.Close)
	a.cfg.MMBaseURL = server.URL
	work, cost := meteredPreparation(t.Context(), true)
	if _, err := a.usenet.prepare(work, idDanish); err == nil || blockablePrepareError(err) || cost.state.Load() != costFree {
		t.Fatalf("expected free deferral: %v", err)
	}
	if raw, err := a.usenet.prepare(t.Context(), idDanish); err != nil || raw != "/nuvio/film/movie.mkv" {
		t.Fatal(raw, err)
	}
}

func TestCorruptNightBudgetQuarantinedAndAbortedExploreRefunded(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	film := a.premeasureFilms()[0].target()
	a.clock = newFakePremeasureClock(time.Date(2026, 12, 21, 5, 30, 0, 0, copenhagen))
	u := a.usenet
	u.exploreLeft.Store(10)
	path := u.premeasurePath(nightBudgetFile)
	if err := os.MkdirAll(u.premeasurePath(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	settle, refused := u.reserveNight(film, false, true)
	if refused != "" {
		t.Fatalf("corrupt night budget locked out premeasure: %s", refused)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("expected corrupt file quarantined: %v", err)
	}
	if u.exploreLeft.Load() != 9 {
		t.Fatalf("exploreLeft = %d, want 9", u.exploreLeft.Load())
	}
	settle(premeasureAttempt{aborted: true})
	if u.exploreLeft.Load() != 10 {
		t.Fatalf("aborted explore leaked quota: exploreLeft=%d", u.exploreLeft.Load())
	}
	// Title can still explore on the next try because the aborted one refunded.
	settle2, refused := u.reserveNight(film, false, true)
	if refused != "" {
		t.Fatalf("refunded explore still blocked title: %s", refused)
	}
	settle2(premeasureAttempt{Grab: true})
}

func TestRefreshReserveKeepsPreviousBudgetsOnErrorAndDeadReleaseIsFree(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	u := a.usenet
	u.reserve.budgets = map[string]indexerBudget{"One": {Enabled: true, Grabs: budgetCount{Limit: 20, Remaining: 4}}}
	u.reserve.at = time.Now().Add(-premeasureBudgetTTL - time.Minute)
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(failSrv.Close)
	a.mm = newMediaManager(failSrv.URL, "", failSrv.Client())
	u.refreshReserve(t.Context())
	if !u.grabsReserved("One") {
		t.Fatal("transient budget error dropped viewer reserve")
	}
	u.mu.Lock()
	u.choices["dead-id"] = choiceInfo{healthKey: "dead-key"}
	u.dead["dead-key"] = time.Now()
	u.mu.Unlock()
	work, meter := meteredPreparation(t.Context(), false)
	meter.state.Store(costUnknown)
	if _, err := u.prepareUnlessDead(work, "dead-id"); err == nil {
		t.Fatal("expected dead release error")
	}
	if meter.state.Load() != costFree {
		t.Fatalf("dead release left cost=%d, want costFree", meter.state.Load())
	}
}

func TestWaitMeasuredExitsImmediatelyOnUnreadableRelease(t *testing.T) {
	prevWait := premeasureMeasureWait.Swap(int64(30 * time.Second))
	prevPoll := premeasurePoll.Swap(int64(10 * time.Millisecond))
	t.Cleanup(func() {
		premeasureMeasureWait.Store(prevWait)
		premeasurePoll.Store(prevPoll)
	})
	m := &premeasureMM{releases: []usenetRelease{
		{ID: idDanish, Title: "Broken.2020.DANiSH.1080p-GRP", Indexer: "One", Unreadable: true},
	}}
	a := newPremeasureAddon(t, m, "en")
	started := time.Now()
	got, ok := a.usenet.waitMeasured(t.Context(), a.premeasureFilms()[0].target(), idDanish, choiceInfo{}, "/nuvio/broken.mkv")
	if !ok || !got.Unreadable {
		t.Fatalf("expected unreadable release returned immediately, got ok=%v unreadable=%v", ok, got.Unreadable)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("waitMeasured spun for %v on unreadable release", elapsed)
	}
}
