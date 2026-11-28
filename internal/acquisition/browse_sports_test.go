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
