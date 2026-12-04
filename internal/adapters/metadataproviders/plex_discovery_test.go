package metadataproviders

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakePlexMetadata answers like Plex's discover and metadata services,
// including the capitalised lists ("Rating", "Image") next to lowercase fields.
func fakePlexMetadata(t *testing.T) *PlexDiscovery {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Plex-Token") != "plex-token" || request.URL.Query().Get("X-Plex-Language") != "en" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		item := func(key, kind, title, extra string) string {
			return `{"ratingKey":"` + key + `","type":"` + kind + `","title":"` + title + `","guid":"plex://` + kind + `/` + key + `","rating":7.5,"Rating":[{"type":"critic"}],"Image":[{"url":"x"}]` + extra + `}`
		}
		switch {
		case request.URL.Path == "/library/search":
			if request.URL.Query().Get("query") != "badehotellet" {
				_, _ = writer.Write([]byte(`{"MediaContainer":{}}`))
				return
			}
			_, _ = writer.Write([]byte(`{"MediaContainer":{"SearchResults":[{"SearchResult":[` +
				`{"Metadata":` + item("show1", "show", "Seaside Hotel (2013)", `,"year":2013`) + `},` +
				`{"Metadata":` + item("nogid", "movie", "Unknown", "") + `},` +
				`{"Metadata":` + item("person", "person", "Someone", "") + `},` +
				`{"Metadata":` + item("movie1", "movie", "Holiday Camp", "") + `}]}]}}`))
		case request.URL.Path == "/library/metadata/show1":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("show1", "show", "Seaside Hotel (2013)", `,"year":2013,"originalTitle":"Badehotellet","summary":"Hotel","originallyAvailableAt":"2013-12-29","duration":2700000,"isContinuingSeries":false,"thumb":"https://image.tmdb.org/t/p/original/poster.jpg","art":"https://metadata-static.plex.tv/art.jpg","Guid":[{"id":"imdb://tt3291632"},{"id":"tmdb://62474"},{"id":"tvdb://272140"}],"Genre":[{"tag":"Drama"}],"Network":[{"tag":"TV 2"}]`) + `]}}`))
		case request.URL.Path == "/library/metadata/movie1":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("movie1", "movie", "Holiday Camp", `,"originallyAvailableAt":"1947-08-05","duration":5820000,"Guid":[{"id":"tmdb://47228"}]`) + `]}}`))
		case request.URL.Path == "/library/metadata/nogid":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("nogid", "movie", "Unknown", "") + `]}}`))
		case request.URL.Path == "/library/metadata/wrong":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("wrong", "movie", "Other", `,"Guid":[{"id":"tmdb://1"}]`) + `]}}`))
		case request.URL.Path == "/library/metadata/matches":
			switch request.URL.Query().Get("guid") {
			case "tmdb://62474":
				_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("show1", "show", "Seaside Hotel (2013)", "") + `]}}`))
			case "tmdb://47228":
				_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("wrong", "movie", "Other", "") + `,` + item("movie1", "movie", "Holiday Camp", "") + `]}}`))
			case "tmdb://555":
				_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("wrong", "movie", "Other", "") + `]}}`))
			default:
				_, _ = writer.Write([]byte(`{"MediaContainer":{}}`))
			}
		case request.URL.Path == "/library/metadata/show1/children":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("s0", "season", "Specials", `,"index":0`) + `,` + item("s1", "season", "Season 1", `,"index":1,"Guid":[{"id":"tmdb://900"}]`) + `]}}`))
		case request.URL.Path == "/library/metadata/s1/children":
			_, _ = writer.Write([]byte(`{"MediaContainer":{"Metadata":[` + item("e1", "episode", "Pilot", `,"index":1,"originallyAvailableAt":"2013-12-29","Guid":[{"id":"tmdb://901"}]`) + `,` + item("e2", "episode", "Two", `,"index":2`) + `]}}`))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return &PlexDiscovery{Token: func(context.Context) (string, error) { return "plex-token", nil }, HTTP: server.Client(), DiscoverURL: server.URL, MetadataURL: server.URL}
}

func TestPlexSearchReturnsTMDBKeyedTitlesWithoutPlexYears(t *testing.T) {
	source := fakePlexMetadata(t)
	page, err := source.Search(context.Background(), "badehotellet", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Results) != 2 || page.TotalPages != 1 {
		t.Fatalf("results = %+v, want the series and the movie only", page)
	}
	series, movie := page.Results[0], page.Results[1]
	if series.ID != 62474 || series.MediaType != "tv" || series.Name != "Seaside Hotel" || series.FirstAirDate != "2013-12-29" || series.PosterPath != "/poster.jpg" {
		t.Fatalf("series = %+v", series)
	}
	if movie.ID != 47228 || movie.MediaType != "movie" || movie.Title != "Holiday Camp" || movie.PosterPath != "" {
		t.Fatalf("movie = %+v", movie)
	}
	if next, err := source.Search(context.Background(), "badehotellet", 2); err != nil || len(next.Results) != 0 {
		t.Fatalf("page 2 = %+v, %v", next, err)
	}
}

func TestPlexMetadataIsOnlyUsedForTheExactTMDBID(t *testing.T) {
	source := fakePlexMetadata(t)
	series, err := source.Metadata(context.Background(), "tv", 62474)
	if err != nil {
		t.Fatal(err)
	}
	if series.ID != 62474 || series.Name != "Seaside Hotel" || series.OriginalName != "Badehotellet" || series.Status != "Ended" || series.ExternalIDs.IMDbID != "tt3291632" || series.ExternalIDs.TVDBID == nil || *series.ExternalIDs.TVDBID != 272140 {
		t.Fatalf("series = %+v", series)
	}
	if len(series.Seasons) != 2 || series.Seasons[1].SeasonNumber != 1 || len(series.EpisodeRunTime) != 1 || series.EpisodeRunTime[0] != 45 || series.BackdropPath != "" || len(series.Networks) != 1 {
		t.Fatalf("series details = %+v", series)
	}
	// The first match names another TMDB id; only the proven one is used.
	movie, err := source.Metadata(context.Background(), "movie", 47228)
	if err != nil || movie.Title != "Holiday Camp" || movie.Runtime == nil || *movie.Runtime != 97 {
		t.Fatalf("movie = %+v, %v", movie, err)
	}
	if _, err := source.Metadata(context.Background(), "movie", 555); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("mismatched match = %v, want ErrIdentityUnavailable", err)
	}
	if _, err := source.Metadata(context.Background(), "movie", 777); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("no match = %v, want ErrIdentityUnavailable", err)
	}
}

func TestPlexSeasonMetadataListsEpisodes(t *testing.T) {
	source := fakePlexMetadata(t)
	season, err := source.SeasonMetadata(context.Background(), 62474, 1)
	if err != nil {
		t.Fatal(err)
	}
	if season.ID != 900 || season.SeasonNumber != 1 || len(season.Episodes) != 2 || season.Episodes[0].ID != 901 || season.Episodes[0].Name != "Pilot" || season.Episodes[0].AirDate != "2013-12-29" || season.Episodes[1].EpisodeNumber != 2 {
		t.Fatalf("season = %+v", season)
	}
	if _, err := source.SeasonMetadata(context.Background(), 62474, 7); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("missing season = %v", err)
	}
}

func TestPlexDiscoveryNeedsAToken(t *testing.T) {
	source := &PlexDiscovery{Token: func(context.Context) (string, error) { return "", nil }}
	if source.Configured(context.Background()) {
		t.Fatal("configured without a token")
	}
	if _, err := source.Search(context.Background(), "x", 1); !errors.Is(err, ErrPlexDiscoveryUnavailable) {
		t.Fatalf("search = %v", err)
	}
	if label := source.MetadataSourceLabel(); !strings.HasPrefix(label, "plex") {
		t.Fatalf("label = %q", label)
	}
}
