package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type tmdbImage struct {
	Path        string  `json:"file_path"`
	Lang        string  `json:"iso_639_1"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
}

func bestTMDBLogo(logos []tmdbImage) string {
	for _, want := range []string{"da", "en", ""} {
		var best tmdbImage
		bestScore := -1.0
		for _, img := range logos {
			if !strings.HasPrefix(img.Path, "/") || img.Lang != want {
				continue
			}
			// Prefer raster PNGs over SVGs for maximum compatibility across NuvioTV/Mobile image loaders.
			if strings.HasSuffix(strings.ToLower(img.Path), ".svg") {
				continue
			}
			score := img.VoteAverage*10 + float64(img.VoteCount)
			if score > bestScore {
				best, bestScore = img, score
			}
		}
		if best.Path != "" {
			return "https://image.tmdb.org/t/p/w500" + best.Path
		}
	}
	return ""
}

type seasonEpisodeKey struct {
	season  int
	episode int
}

type tmdbDanishEpisode struct {
	Name     string
	Overview string
	Still    string
}

var errTMDBNotFound = errors.New("TMDB metadata returned HTTP 404")

func (r *tmdbResolver) getJSON(ctx context.Context, endpoint string, into any) error {
	if r == nil {
		return errors.New("TMDB is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+endpoint, nil)
	if err != nil {
		return err
	}
	response, err := r.do(req)
	if err != nil {
		return fmt.Errorf("TMDB metadata is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return errTMDBNotFound
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB metadata returned HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(into)
}

// tmdbDanishMeta holds the Danish title-page fields TMDB provides for an IMDb
// title, kept separate from English Meta so indexer searches stay unaffected.
type tmdbDanishMeta struct {
	TMDBID      int
	Name        string
	Description string
	Genres      []string
	Poster      string
	Background  string
	Logo        string
	// matched is true when TMDB returned a detail record, allowing Cinemeta's
	// English genres to be mapped when TMDB has none.
	matched bool
}

// DanishMeta looks up an IMDb title on TMDB in da-DK (find by IMDb id, then
// movie/tv details with language=da-DK) for overlaying onto Cinemeta title
// pages. Results are cached under a separate "da:" key so Meta stays English.
func (r *tmdbResolver) DanishMeta(ctx context.Context, kind, imdb string) (tmdbDanishMeta, error) {
	return r.danishMeta(ctx, kind, imdb, 0)
}

func (r *tmdbResolver) danishMeta(ctx context.Context, kind, imdb string, hint int) (tmdbDanishMeta, error) {
	if r == nil {
		return tmdbDanishMeta{}, errors.New("TMDB is not configured")
	}
	key := "da:" + kind + ":" + imdb
	r.mu.Lock()
	cached, ok := r.cache[key]
	r.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.danish, nil
	}

	if hint > 0 {
		return r.danishDetails(ctx, kind, imdb, hint, "", "", true)
	}
	var matches struct {
		Movies []struct {
			ID               int    `json:"id"`
			OriginalTitle    string `json:"original_title"`
			OriginalLanguage string `json:"original_language"`
		} `json:"movie_results"`
		Series []struct {
			ID               int    `json:"id"`
			OriginalName     string `json:"original_name"`
			OriginalLanguage string `json:"original_language"`
		} `json:"tv_results"`
	}
	if err := r.getJSON(ctx, "/find/"+url.PathEscape(imdb)+"?external_source=imdb_id", &matches); err != nil {
		return tmdbDanishMeta{}, err
	}
	var (
		tmdbID       int
		findOriginal string
		findLanguage string
	)
	if kind == "series" {
		if len(matches.Series) > 0 {
			tmdbID = matches.Series[0].ID
			findOriginal = matches.Series[0].OriginalName
			findLanguage = matches.Series[0].OriginalLanguage
		}
	} else if len(matches.Movies) > 0 {
		tmdbID = matches.Movies[0].ID
		findOriginal = matches.Movies[0].OriginalTitle
		findLanguage = matches.Movies[0].OriginalLanguage
	}
	if tmdbID <= 0 {
		// Not on TMDB (or a minimal /find answer without a TMDB id). Still
		// keep a Nordic original name if /find carried one.
		overlay := tmdbDanishMeta{Name: searchName("", findOriginal, findLanguage)}
		r.cacheDanish(key, overlay, 6*time.Hour)
		return overlay, nil
	}

	return r.danishDetails(ctx, kind, imdb, tmdbID, findOriginal, findLanguage, false)
}

// A catalog id saves the /find round trip only when TMDB confirms the
// requested IMDb identity. A stale snapshot never changes the title key.
func (r *tmdbResolver) danishDetails(ctx context.Context, kind, imdb string, tmdbID int, findOriginal, findLanguage string, verify bool) (tmdbDanishMeta, error) {
	section := "movie"
	if kind == "series" {
		section = "tv"
	}
	var detail struct {
		ID       int `json:"id"`
		External struct {
			IMDb string `json:"imdb_id"`
		} `json:"external_ids"`
		Title            string `json:"title"`
		Name             string `json:"name"`
		OriginalTitle    string `json:"original_title"`
		OriginalName     string `json:"original_name"`
		OriginalLanguage string `json:"original_language"`
		Overview         string `json:"overview"`
		Poster           string `json:"poster_path"`
		Backdrop         string `json:"backdrop_path"`
		Genres           []struct {
			Name string `json:"name"`
		} `json:"genres"`
		Images struct {
			Logos []tmdbImage `json:"logos"`
		} `json:"images"`
	}
	detailQuery := url.Values{
		"language":               {"da-DK"},
		"append_to_response":     {"images"},
		"include_image_language": {"da,en,null"},
	}
	if verify {
		detailQuery.Set("append_to_response", "images,external_ids")
	}
	if err := r.getJSON(ctx, "/"+section+"/"+strconv.Itoa(tmdbID)+"?"+detailQuery.Encode(), &detail); err != nil {
		if verify && errors.Is(err, errTMDBNotFound) {
			return r.DanishMeta(ctx, kind, imdb)
		}
		return tmdbDanishMeta{}, err
	}
	if verify && (detail.ID != tmdbID || detail.External.IMDb != imdb) {
		return r.DanishMeta(ctx, kind, imdb)
	}
	localized, original := strings.TrimSpace(detail.Title), strings.TrimSpace(detail.OriginalTitle)
	if kind == "series" {
		localized, original = strings.TrimSpace(detail.Name), strings.TrimSpace(detail.OriginalName)
	}
	if original == "" {
		original = strings.TrimSpace(findOriginal)
	}
	origLang := strings.TrimSpace(detail.OriginalLanguage)
	if origLang == "" {
		origLang = strings.TrimSpace(findLanguage)
	}
	overlay := tmdbDanishMeta{
		TMDBID:      tmdbID,
		Name:        searchName(localized, original, origLang),
		Description: strings.TrimSpace(detail.Overview),
		Logo:        bestTMDBLogo(detail.Images.Logos),
		matched:     true,
	}
	if len(detail.Genres) > 0 {
		genres := make([]string, 0, len(detail.Genres))
		for _, genre := range detail.Genres {
			if name := strings.TrimSpace(genre.Name); name != "" {
				genres = append(genres, name)
			}
		}
		overlay.Genres = genres
	}
	if strings.HasPrefix(detail.Poster, "/") {
		overlay.Poster = "https://image.tmdb.org/t/p/w780" + detail.Poster
	}
	if strings.HasPrefix(detail.Backdrop, "/") {
		overlay.Background = tmdbImageBase + detail.Backdrop
	}
	r.cacheDanish("da:"+kind+":"+imdb, overlay, 24*time.Hour)
	return overlay, nil
}
