package acquisition

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/oldboys"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func seriesFixture(t *testing.T, answers map[string][]string) (*oldboys.Client, postgres.Integration, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	transport := oldBoysPageTransport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		key := q.Get("name") + "/" + q.Get("page")
		mu.Lock()
		calls = append(calls, key)
		mu.Unlock()
		titles, ok := answers[key]
		if !ok || r.URL.Path != "/api/nzbs/filter" || q.Get("categories[]") != "2" {
			t.Errorf("unexpected series request %q", key)
		}
		var rows []string
		for idx, title := range titles {
			rows = append(rows, fmt.Sprintf(`{"id":"%d","attributes":{"name":%q,"category_id":2}}`, idx+1, title))
		}
		body := `{"data":[` + strings.Join(rows, ",") + `]}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	scheduler := indexers.NewScheduler(1, nil)
	i := postgres.Integration{ID: uuid.NewV7(), Kind: "oldboys"}
	if err := scheduler.Configure(i.ID.String(), indexers.Budget{MinimumInterval: time.Millisecond, FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, GrabLimit: 10, LimitWindow: time.Hour}); err != nil {
		t.Fatal(err)
	}
	client, err := oldboys.New(i.ID, oldboyscredentials.Credentials{APIToken: "token", PassKey: "pid", RSSKey: "rid"}, scheduler, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client, i, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(calls) }
}

func crowdedSeriesPage() []string {
	var titles []string
	for idx := 0; idx < oldboys.PageSize; idx++ {
		titles = append(titles, "Robinson.Ekspeditionen.S27E19.DANiSH.720p.WEB-DL")
	}
	// A row rejected by the adapter still takes a place on the provider page.
	titles[0] = "Other.Show.S01E01.English"
	return titles
}

func TestOldBoysSeriesNarrowsAndSharesPages(t *testing.T) {
	c, i, calls := seriesFixture(t, map[string][]string{
		"Robinson Ekspeditionen/1":        crowdedSeriesPage(),
		"Robinson Ekspeditionen S13/1":    {"Robinson.Ekspeditionen.S13.DANiSH.480p.SDTV.XViD.MP3-P2P"},
		"Robinson Ekspeditionen S20/1":    {"Robinson.Ekspeditionen.S20.DANiSH.720p.WEB-DL.H.264-GRACiOUS"},
		"Robinson Ekspeditionen S27/1":    crowdedSeriesPage(),
		"Robinson Ekspeditionen S27E01/1": {"Robinson.Ekspeditionen.S27E01.DANiSH.1080p.WEB-DL"},
	})
	s := &BrowseService{}
	media := catalog.MediaItem{Title: "Robinson Ekspeditionen", Kind: catalog.KindSeries}
	check := func(season, ep uint16) {
		in := BrowseInput{Kind: media.Kind, Title: media.Title, Season: season, Episode: ep}
		rows, err := s.oldBoysSeries(t.Context(), c, i, media, in, packs.EpisodeNumbering{})
		if err != nil || len(rows) == 0 || !oldBoysBrowseMatches(rows[0], media, in) {
			t.Errorf("S%dE%d rows=%d, err=%v", season, ep, len(rows), err)
			return
		}
		rows[0].Facts[0].Name = "private"
	}
	var wg sync.WaitGroup
	for ep := uint16(1); ep <= 10; ep++ {
		wg.Go(func() { check(13, ep) })
	}
	wg.Wait()
	check(20, 1)
	check(27, 1)
	check(27, 19)
	check(13, 1)
	want := []string{"Robinson Ekspeditionen/1", "Robinson Ekspeditionen S13/1", "Robinson Ekspeditionen S20/1", "Robinson Ekspeditionen S27/1", "Robinson Ekspeditionen S27E01/1"}
	if !slices.Equal(calls(), want) {
		t.Fatalf("queries %v", calls())
	}
	i.Config = []byte("{}")
	check(20, 2)
	if len(calls()) != len(want)+2 {
		t.Fatal("reused old configuration")
	}
}

func TestOldBoysSeriesNoSpinOffOrInventedAlias(t *testing.T) {
	c, i, calls := seriesFixture(t, map[string][]string{
		"Robinson Ekspeditionen/1":            {"Robinson.Ekspeditionen.Planken.Ud.S01.DANISH", "Robinson.Ekspeditionen-Planken.Ud.S01E01.DANiSH"},
		"Robinson Ekspeditionen Planken Ud/1": {"Robinson.Ekspeditionen.Planken.Ud.S01.DANISH"},
		"Original/1":                          nil, "Forraeder S01/1": {"Forraeder.S01.E01.DANISH"},
	})
	s := &BrowseService{}
	in := BrowseInput{Kind: catalog.KindSeries, Title: "Robinson Ekspeditionen", Season: 1, Episode: 1}
	media := catalog.MediaItem{Kind: in.Kind, Title: in.Title}
	check := func(want int) {
		rows, err := s.oldBoysSeries(t.Context(), c, i, media, in, packs.EpisodeNumbering{})
		if err != nil || len(rows) != want {
			t.Fatalf("got %d rows, want %d, err=%v", len(rows), want, err)
		}
	}
	check(0)
	media.Title += " Planken Ud"
	check(1)
	media.Title = "Original"
	media.Metadata = &catalog.MediaMetadata{Aliases: []catalog.MetadataAlias{{Name: "Unverified"}, {Name: "Forræder", Language: "da", Source: "tmdb"}}}
	check(1)
	if len(calls()) != 4 {
		t.Fatalf("queries %v", calls())
	}
}

func TestOldBoysSeriesCalendarAndIdentity(t *testing.T) {
	search := numberingSearch()
	media, n := search.Media, search.EpisodeNumbering
	media.ID = uuid.NewV7()
	in := BrowseInput{Kind: catalog.KindSeries, Title: media.Title, Season: 23, Episode: 2, IMDb: "tt0451553"}
	for title, want := range map[string]bool{
		"Operation.X.2026.06.10.DANISH": true, "Operation.X.S2026E02.DANISH": true,
		"Operation.X.S2026.DANISH": false, "Operation.X.S2025E02.DANISH": false,
		"Operation.X.2026.04.15.DANISH": false, "Operation.X.Extra.2026.06.10.DANISH": false,
		"Operation.X.2004.S23.E02.DANISH": true, "Operation.X.2020.S23.E02.DANISH": false,
		"Operation_X_S23_E02_DANiSH": true, "Operation.X.S23.S22E02.DANiSH": false,
	} {
		o := releases.Observation{Title: title, ParseVersion: "oldboys-v1"}
		if got := oldBoysMatch(o, media, in, n); got != want {
			t.Errorf("%s matched=%v", title, got)
		}
		o.Facts = []releases.Fact{{Name: "imdb_id", State: releases.FactObserved, Values: []string{"tt12345"}}}
		if oldBoysMatch(o, media, in, n) {
			t.Errorf("conflicting identity accepted for %s", title)
		}
	}
	o := releases.Observation{Title: "Operation.X.2026.06.10.DANISH", ParseVersion: "oldboys-v1"}
	if oldBoysBrowseMatches(o, media, in) {
		t.Fatal("date accepted without frozen snapshot")
	}
	c, i, calls := seriesFixture(t, map[string][]string{
		"Operation X/1": crowdedSeriesPage(), "Operation X S23/1": nil, "Operation X 2026/1": crowdedSeriesPage(), "Operation X 2026 06 10/1": {o.Title},
	})
	rows, err := (&BrowseService{}).oldBoysSeries(t.Context(), c, i, media, in, n)
	if err != nil || len(rows) != 1 || len(calls()) != 4 {
		t.Fatalf("queries %v, rows=%d err=%v", calls(), len(rows), err)
	}
}

func TestOldBoysSeriesKeepsOtherTitlePagesAndBoundsMisses(t *testing.T) {
	c, i, calls := seriesFixture(t, map[string][]string{
		"Robinson Ekspeditionen/1":     crowdedSeriesPage(),
		"Robinson Ekspeditionen/2":     crowdedSeriesPage(),
		"Robinson Ekspeditionen/3":     crowdedSeriesPage(),
		"Robinson Ekspeditionen/4":     {"Robinson.Ekspeditionen.S2.E1.DANiSH"},
		"Robinson Ekspeditionen S02/1": nil,
	})
	s := &BrowseService{}
	media := catalog.MediaItem{Title: "Robinson Ekspeditionen", Kind: catalog.KindSeries}
	in := BrowseInput{Kind: media.Kind, Title: media.Title, Season: 2, Episode: 1}
	for _, expected := range []int{1, 0, 0} {
		rows, err := s.oldBoysSeries(t.Context(), c, i, media, in, packs.EpisodeNumbering{})
		if err != nil || len(rows) != expected {
			t.Fatalf("rows=%d err=%v", len(rows), err)
		}
		in.Episode++
	}
	if len(calls()) != 5 {
		t.Fatalf("queries %v", calls())
	}
}
