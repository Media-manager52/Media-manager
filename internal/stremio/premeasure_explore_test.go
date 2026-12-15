package stremio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type exploreInsightsStub struct {
	insights MeasurementInsights
}

func (s exploreInsightsStub) MeasurementInsights(context.Context) (MeasurementInsights, error) {
	return s.insights, nil
}

func newExploreTwoFilmAddon(t *testing.T, m *premeasureMM) *addon {
	t.Helper()
	premeasurePoll.Store(int64(5 * time.Millisecond))
	premeasureMeasureWait.Store(int64(2 * time.Second))
	t.Cleanup(func() {
		premeasurePoll.Store(int64(4 * time.Second))
		premeasureMeasureWait.Store(int64(100 * time.Second))
	})
	t.Cleanup(setPremeasureSearchGap(0))
	if m.root == "" {
		m.root = t.TempDir()
	}
	if m.measured == nil {
		m.measured = map[string]string{}
	}
	server := httptest.NewServer(m.handler(t))
	t.Cleanup(server.Close)
	snapshot := filepath.Join(t.TempDir(), "snapshot.json")
	body, _ := json.Marshal(map[string]any{"catalogs": map[string]any{
		"kids-film": []map[string]any{
			{"id": "tt0000001", "type": "movie", "name": "Film One", "releaseInfo": "2019", "language": "en"},
			{"id": "tt0000002", "type": "movie", "name": "Film Two", "releaseInfo": "2019", "language": "en"},
		},
	}})
	if err := os.WriteFile(snapshot, body, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: m.root, MMBaseURL: server.URL,
		MMOwnerToken: "owner", AddonToken: testToken, CatalogSnapshot: snapshot, PremeasureRows: []string{"kids-film"}, PremeasureDepth: 8}
	return newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{})
}

func TestExploreRankEqualRanksWithAndWithoutPreferredGroup(t *testing.T) {
	alpha := usenetRelease{Title: "Film.2019.1080p.WEB-DL-Alpha"}
	beta := usenetRelease{Title: "Film.2019.1080p.WEB-DL-Beta"}
	a, okA := exploreRank(alpha, nil)
	b, okB := exploreRank(beta, nil)
	if !okA || !okB || a != b {
		t.Fatalf("without a preferred group: alpha=%v ok=%v beta=%v ok=%v, want equal ranks", a, okA, b, okB)
	}
	other, ok := exploreRank(alpha, map[string]bool{"other": true})
	if !ok || other != a {
		t.Fatalf("an unrelated preferred group changed the rank: %v, want %v", other, a)
	}
	preferred, ok := exploreRank(alpha, map[string]bool{"alpha": true})
	if !ok || preferred[0] != a[0] || preferred[1] != a[1] || preferred[2] != 0 || a[2] != 1 {
		t.Fatalf("preferred=%v plain=%v, want only the group rank to change", preferred, a)
	}
	if !lessKey(preferred[:], b[:]) {
		t.Fatalf("preferred %v is not before equally ranked plain %v", preferred, b)
	}
}

func TestLoadExploreGroupsIgnoresGroupsWithFewerThanTwoMeasurements(t *testing.T) {
	stub := exploreInsightsStub{insights: MeasurementInsights{Groups: []ReleaseGroupInsight{
		{Name: "Rare", Measured: 1, DanishAudio: 1},
		{Name: "RareZero", Measured: 1, DanishAudio: 0},
		{Name: "Empty", Measured: 0, DanishAudio: 0},
		{Name: "Half-Group", Measured: 2, DanishAudio: 1},
		{Name: "TwoNone", Measured: 2, DanishAudio: 0},
		{Name: "Good Group!", Measured: 4, DanishAudio: 3},
		{Name: "!!!", Measured: 3, DanishAudio: 3},
	}}}
	groups := (&addon{insights: stub}).loadExploreGroups(context.Background())
	want := map[string]bool{"halfgroup": true, "goodgroup": true}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("groups = %v, want %v", groups, want)
	}
	if (&addon{}).loadExploreGroups(context.Background()) != nil {
		t.Fatal("nil insights backend should keep the plain exploring order")
	}
	rare, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Rare"}, groups)
	plain, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Plain"}, groups)
	if rare != plain {
		t.Fatalf("a group with one measurement was preferred: rare=%v plain=%v", rare, plain)
	}
	good, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-GoodGroup"}, groups)
	if !lessKey(good[:], plain[:]) {
		t.Fatalf("a group with at least two measurements and half Danish was not preferred: good=%v plain=%v", good, plain)
	}
}

func TestExploreRankNeverExploresDolbyVisionOr2160p(t *testing.T) {
	rejected := []usenetRelease{
		{Title: "Film.2019.2160p.WEB-DL-U"},
		{Title: "Film.2019.2160p.BluRay.x264-U"},
		{Title: "Film.2019.1080p.DV.WEB-DL-D"},
		{Title: "Film.2019.1080p.Dolby.Vision.WEB-DL-D"},
		{Title: "Film.2019.720p.DV.BluRay-D"},
		{Title: "Film.2019.1080p.WEB-DL-D", Facts: []releaseFact{{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: "observed"}}},
		{Title: "Film.2019.1440p.WEB-DL-D"},
		{Title: "Film.2019.HDTV-D"},
	}
	for _, r := range rejected {
		if rank, ok := exploreRank(r, map[string]bool{"u": true, "d": true}); ok {
			t.Errorf("%s: explored with rank %v", r.Title, rank)
		}
	}
	entries := []streamEntry{}
	for i, r := range rejected {
		id := []string{idUHD, idBluRay, idPlain}[i%3]
		r.ID, r.Indexer = id, "One"
		entries = append(entries, streamEntry{release: r})
	}
	u := &usenetService{}
	if next, ok := u.pickExploreCandidate(target{Kind: "movie", IMDb: "tt0000001"}, entries, map[string]bool{}); ok {
		t.Fatalf("picked %+v, want no candidate among DV/2160p/unknown kinds", next)
	}
	web := usenetRelease{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"}
	entries = append(entries, streamEntry{release: web})
	next, ok := u.pickExploreCandidate(target{Kind: "movie", IMDb: "tt0000001"}, entries, map[string]bool{})
	if !ok || next.id != idWeb {
		t.Fatalf("picked %+v ok=%v, want the eligible 1080p upload %s", next, ok, idWeb)
	}
}

func TestPickExploreCandidateEqualRanksPreferMeasuredGroup(t *testing.T) {
	plain := usenetRelease{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-Plain", Indexer: "One"}
	good := usenetRelease{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-Good", Indexer: "Two"}
	retail := usenetRelease{ID: idBluRay, Title: "Film.2019.1080p.Retail.WEB-DL-Plain", Indexer: "Two"}
	film := target{Kind: "movie", IMDb: "tt0000001"}
	entries := []streamEntry{{release: plain}, {release: good}}
	u := &usenetService{}
	if next, ok := u.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("without group stats picked %+v ok=%v, want the first equal upload", next, ok)
	}
	u.exploreGroups = map[string]bool{"other": true}
	if next, ok := u.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("unrelated group stats picked %+v ok=%v, want the first equal upload", next, ok)
	}
	u.exploreGroups = map[string]bool{"good": true}
	if next, ok := u.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idPlain {
		t.Fatalf("with group stats picked %+v ok=%v, want the measured group", next, ok)
	}
	if next, ok := u.pickExploreCandidate(film, []streamEntry{{release: retail}, {release: good}}, map[string]bool{}); !ok || next.id != idBluRay {
		t.Fatalf("preferred group beat a better source: picked %+v ok=%v, want retail", next, ok)
	}
}

func TestTakeExploreBudgetExhaustedMidRun(t *testing.T) {
	releases := []usenetRelease{
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	m := &premeasureMM{releases: releases, audio: map[string][]string{idWeb: {"en"}, idBluRay: {"en"}}}
	a := newExploreTwoFilmAddon(t, m)
	a.usenet.exploreLeft.Store(1)
	first := a.premeasureOne(context.Background(), premeasureFilm{ID: "tt0000001", Kind: "movie", Name: "Film One", Phase: phaseFirstScreen})
	if len(first.Attempts) != 1 || !first.Attempts[0].Explored || first.Attempts[0].Release != releases[1].Title {
		t.Fatalf("first film did not explore within budget: %+v", first)
	}
	if left := a.usenet.exploreLeft.Load(); left != 0 {
		t.Fatalf("budget = %d after the first film, want 0", left)
	}
	second := a.premeasureOne(context.Background(), premeasureFilm{ID: "tt0000002", Kind: "movie", Name: "Film Two", Phase: phaseFirstScreen})
	if len(second.Attempts) != 0 {
		t.Fatalf("second film explored after the budget ran out: %+v", second)
	}
	if left := a.usenet.exploreLeft.Load(); left != 0 {
		t.Fatalf("budget = %d after exhaustion, want 0", left)
	}
	if len(m.prepares) != 1 {
		t.Fatalf("prepares = %v, want one exploration", m.prepares)
	}
}

func TestTakeExploreConcurrentCallsNeverExceedBudget(t *testing.T) {
	const budget, callers = 7, 200
	u := &usenetService{}
	u.exploreLeft.Store(budget)
	var taken atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if u.takeExplore() {
				taken.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := taken.Load(); got != budget {
		t.Fatalf("takeExplore succeeded %d times, want %d", got, budget)
	}
	if left := u.exploreLeft.Load(); left != 0 {
		t.Fatalf("budget = %d, want 0", left)
	}
	empty := &usenetService{}
	if empty.takeExplore() {
		t.Fatal("takeExplore succeeded with no budget")
	}
}
