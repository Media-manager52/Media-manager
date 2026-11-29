package acquisition

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// WWE events are movies on TMDB/IMDb but TV/Sport uploads without an IMDb id
// on Usenet, so the stream list searches them by name in the TV categories.
func TestSportsEventMovieSearchesTVCategoriesByName(t *testing.T) {
	var query, categories, mode string
	transport := oldBoysPageTransport(func(r *http.Request) (*http.Response, error) {
		mode, query, categories = r.URL.Query().Get("t"), r.URL.Query().Get("q"), r.URL.Query().Get("cat")
		body := `<?xml version="1.0"?><rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel>` +
			`<item><title>WWE.Crown.Jewel.2026.1080p.WEB.h264-HEEL</title><guid>https://indexer.test/details/1</guid><link>https://indexer.test/getnzb/1.nzb</link><newznab:attr name="category" value="5060"/></item>` +
			`</channel></rss>`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/rss+xml"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	scheduler := indexers.NewScheduler(1, nil)
	id := uuid.NewV7()
	if err := scheduler.Configure(id.String(), indexers.Budget{MinimumInterval: time.Millisecond, FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, GrabLimit: 10, LimitWindow: time.Hour}); err != nil {
		t.Fatal(err)
	}
	client, err := newznab.New(newznab.Config{IndexerID: id.String(), BaseURL: "https://indexer.test/api", APIKey: "key", Timeout: time.Second}, scheduler, transport)
	if err != nil {
		t.Fatal(err)
	}
	year := uint16(2026)
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt44954660", Title: "WWE Crown Jewel 2026", Year: 2026}
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: in.Title, Year: &year, Identities: in.identities()}
	got, err := (&BrowseService{}).browseNewznab(context.Background(), client, postgres.Integration{ID: id}, indexerConfig{}, postgres.SearchContext{Media: media}, media, in)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "search" || query != "WWE Crown Jewel 2026" || categories != "5000" || len(got) != 1 {
		t.Fatalf("t=%q q=%q cat=%q rows=%d", mode, query, categories, len(got))
	}
}

func TestSportsEventMatchesSkipExtrasAndOtherYears(t *testing.T) {
	year := uint16(2026)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "WWE Crown Jewel 2026", Year: &year}
	in := BrowseInput{Kind: catalog.KindMovie}
	for title, want := range map[string]bool{
		"WWE.Crown.Jewel.2026.1080p.WEB.h264-HEEL":              true,
		"WWE.Crown.Jewel.2026.NF.iNT.1080p.WEB.H.265-HEEL":      true,
		"WWE.Crown.Jewel.2026.Post.Show.1080p.WEB.h264-HEEL":    false,
		"WWE.Crown.Jewel.2026.Kickoff.720p.WEB.h264-HEEL":       false,
		"WWE.Countdown.to.Crown.Jewel.2026.1080p.WEB.h264-HEEL": false,
		"WWE.Crown.Jewel.2025.1080p.WEB.h264-HEEL":              false,
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, in); got != want {
			t.Errorf("%s: match=%v want=%v", title, got, want)
		}
	}
	// Ordinary films keep every title match, including a "post show" word.
	film := catalog.MediaItem{Kind: catalog.KindMovie, Title: "Example", Year: &year}
	o := releases.InferTitleFacts(releases.Observation{Title: "Example.2026.Post.Show.1080p.WEB-DL"}, time.Now())
	if !browseMatches(o, film, in) {
		t.Fatal("non-event film rejected")
	}
}

// SmackDown airs Friday night US time, which Cinemeta stores as 04:00 UTC on
// Saturday; uploads are named by the Friday date in several spellings.
func TestSportsEpisodeMatchesDateNamedUploads(t *testing.T) {
	year := uint16(1999)
	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: "WWE Friday Night SmackDown", Year: &year}
	in := BrowseInput{Kind: catalog.KindSeries, IMDb: "tt0227972", Title: media.Title, Year: 1999, Season: 28, Episode: 48, AiredAt: "2026-11-28T04:00:00.000Z"}
	media.Identities = in.identities()
	if !in.Valid() {
		t.Fatal("aired_at rejected")
	}
	if got := in.airDates(); len(got) != 2 || got[0] != "2026-11-27" || got[1] != "2026-11-28" {
		t.Fatalf("air dates %v", got)
	}
	for title, want := range map[string]bool{
		"WWE.SmackDown.2026.11.27.1080p.WEB.h264-HEEL":                   true,
		"WWE.Friday.Night.SmackDown.2026.11.27.720p.WEB.H264-JFF":        true,
		"WWE.Friday.Night.Smackdown.2026.11.27.1080p.WEB-DL.MULTi-SkY":   true,
		"WWE.SmackDown.2026.11.27.NF.VOD.1080p.WEB.H.265-HEEL":           true,
		"WWE.SmackDown.2026.11.20.1080p.WEB.h264-HEEL":                   false,
		"WWE.Monday.Night.RAW.2026.11.27.1080p.WEB.h264-HEEL":            false,
		"WWE.SmackDown.2026.11.27.Pre.Show.1080p.WEB.h264-HEEL":          false,
		"WWE.Main.Event.SmackDown.Extra.Words.2026.11.27.1080p.WEB-HEEL": false,
		"WWE.SmackDown.LowDown.2026.11.27.1080p.WEB.h264-HEEL":           false,
		"WWE.SmackDown.Live.2026.11.27.1080p.WEB.h264-HEEL":              false,
		"WWE.Friday.Night.SmackDown.2026.11.28.1080p.WEB.h264-HEEL":      true,
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, in); got != want {
			t.Errorf("%s: match=%v want=%v", title, got, want)
		}
	}
	// Episode-numbered uploads keep the normal season/episode check.
	o := releases.InferTitleFacts(releases.Observation{Title: "WWE.Friday.Night.SmackDown.S28E48.1080p.WEB.h264-GRP", Facts: []releases.Fact{{Name: "imdb_id", Values: []string{"0227972"}, State: releases.FactObserved}}}, time.Now())
	if !browseMatches(o, media, in) {
		t.Fatal("S28E48 rejected")
	}
	bad := in
	bad.AiredAt = "yesterday"
	if bad.Valid() {
		t.Fatal("invalid aired_at accepted")
	}
}

func TestSportsEpisodeSearchAsksForTheUSAirDate(t *testing.T) {
	var query string
	transport := oldBoysPageTransport(func(r *http.Request) (*http.Response, error) {
		query = r.URL.Query().Get("q")
		body := `<?xml version="1.0"?><rss><channel></channel></rss>`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/rss+xml"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	scheduler := indexers.NewScheduler(1, nil)
	id := uuid.NewV7()
	if err := scheduler.Configure(id.String(), indexers.Budget{MinimumInterval: time.Millisecond, FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, GrabLimit: 10, LimitWindow: time.Hour}); err != nil {
		t.Fatal(err)
	}
	client, err := newznab.New(newznab.Config{IndexerID: id.String(), BaseURL: "https://indexer.test/api", APIKey: "key", Timeout: time.Second}, scheduler, transport)
	if err != nil {
		t.Fatal(err)
	}
	year := uint16(1999)
	in := BrowseInput{Kind: catalog.KindSeries, IMDb: "tt0227972", Title: "WWE Friday Night SmackDown!", Year: 1999, Season: 28, Episode: 48, AiredAt: "2026-11-28T04:00:00Z"}
	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: in.Title, Year: &year, Identities: in.identities()}
	if _, err := (&BrowseService{}).browseNewznab(context.Background(), client, postgres.Integration{ID: id}, indexerConfig{}, postgres.SearchContext{Media: media}, media, in); err != nil {
		t.Fatal(err)
	}
	if query != "WWE SmackDown 2026 11 27" {
		t.Fatalf("q=%q", query)
	}
}

// The library saves WWE Raw as "Raw" (TMDB's name); the viewer's IMDb name
// still marks it as a wrestling show searched by air date.
func TestSportsEpisodeUsesTheViewerNameForALibraryItemSavedAsRaw(t *testing.T) {
	year := uint16(1993)
	in := BrowseInput{Kind: catalog.KindSeries, IMDb: "tt0185103", Title: "WWE Monday Night RAW", Year: 1993, Season: 34, Episode: 47, AiredAt: "2026-11-24T04:00:00.000Z"}
	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: "Raw", Year: &year, Identities: in.identities()}
	if sportsTitle(media, in) != "WWE Monday Night RAW" {
		t.Fatalf("sports title %q", sportsTitle(media, in))
	}
	for title, want := range map[string]bool{
		"WWE.RAW.2026.11.23.NF.iNT.1080p.WEB-DL.HFR.H.265-PNiX":  true,
		"WWE.Monday.Night.RAW.2026.11.23.480p.WEBRip.H.264-Star": true,
		"WWE.RAW.2026.11.16.1080p.WEB.h264-HEEL":                 false,
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, in); got != want {
			t.Errorf("%s: match=%v want=%v", title, got, want)
		}
	}
	plain := in
	plain.Title = "Raw"
	if sportsTitle(media, plain) != "" {
		t.Fatal("bare Raw must not count as wrestling")
	}
}

func TestSportsEventIDRejectsOtherDates(t *testing.T) {
	year := uint16(2026)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "WWE Saturday Night's Main Event 2026", Year: &year}
	in := BrowseInput{Kind: catalog.KindMovie, Event: "wwe:2026-05-23", Title: media.Title, Year: 2026}
	if !in.Valid() {
		t.Fatal("event rejected")
	}
	for title, want := range map[string]bool{
		"WWE.Saturday.Nights.Main.Event.2026.05.23.YT.WEB.H264-RBB": true,
		"WWE Saturday Nights Main Event 2026 05 24 1080p WEB":       true,
		"WWE.Saturday.Nights.Main.Event.2026.07.18.WEB.H264-RBB":    false,
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, in); got != want {
			t.Errorf("%s: match=%v want=%v", title, got, want)
		}
	}
}
