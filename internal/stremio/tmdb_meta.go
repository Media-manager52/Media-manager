package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type tmdbImage struct {
	Path string `json:"file_path"`
}

func (r *tmdbResolver) getJSON(ctx context.Context, endpoint string, into any) error {
	if r == nil {
		return errors.New("TMDB is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Accept", "application/json")
	response, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("TMDB metadata is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB metadata returned HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(into)
}

// tmdbDanishMeta holds the Danish title-page fields TMDB provides for an IMDb
// title, kept separate from English Meta so indexer searches stay unaffected.
type tmdbDanishMeta struct {
	Name        string
	Description string
	Genres      []string
	Poster      string
	Background  string
	// matched is true when TMDB returned a detail record, allowing Cinemeta's
	// English genres to be mapped when TMDB has none.
	matched bool
}

// DanishMeta looks up an IMDb title on TMDB in da-DK (find by IMDb id, then
// movie/tv details with language=da-DK) for overlaying onto Cinemeta title
// pages. Results are cached under a separate "da:" key so Meta stays English.
func (r *tmdbResolver) DanishMeta(ctx context.Context, kind, imdb string) (tmdbDanishMeta, error) {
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

	section := "movie"
	if kind == "series" {
		section = "tv"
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

	var detail struct {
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
	}
	if err := r.getJSON(ctx, "/"+section+"/"+strconv.Itoa(tmdbID)+"?language=da-DK", &detail); err != nil {
		return tmdbDanishMeta{}, err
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
		Name:        searchName(localized, original, origLang),
		Description: strings.TrimSpace(detail.Overview),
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
		overlay.Poster = "https://image.tmdb.org/t/p/w500" + detail.Poster
	}
	if strings.HasPrefix(detail.Backdrop, "/") {
		overlay.Background = tmdbImageBase + detail.Backdrop
	}
	r.cacheDanish(key, overlay, 24*time.Hour)
	return overlay, nil
}

func (r *tmdbResolver) cacheDanish(key string, overlay tmdbDanishMeta, ttl time.Duration) {
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	r.cache[key] = tmdbCacheEntry{danish: overlay, until: time.Now().Add(ttl)}
	r.mu.Unlock()
}

// FullMeta is an independent fallback when Cinemeta is unavailable and serves
// TMDB-native IDs directly. Episode IDs retain the requested identifier scheme.
func (r *tmdbResolver) FullMeta(ctx context.Context, kind, id string) (map[string]any, error) {
	if r == nil {
		return nil, errors.New("TMDB is not configured")
	}
	section := "movie"
	if kind == "series" {
		section = "tv"
	}
	tmdbID := 0
	if tmdbKeyPattern.MatchString(id) {
		tmdbID, _ = strconv.Atoi(strings.TrimPrefix(id, tmdbIDPrefix))
	} else {
		var matches struct {
			Movies []struct {
				ID int `json:"id"`
			} `json:"movie_results"`
			Series []struct {
				ID int `json:"id"`
			} `json:"tv_results"`
		}
		if err := r.getJSON(ctx, "/find/"+url.PathEscape(id)+"?external_source=imdb_id", &matches); err != nil {
			return nil, err
		}
		if kind == "series" && len(matches.Series) == 1 {
			tmdbID = matches.Series[0].ID
		} else if kind == "movie" && len(matches.Movies) == 1 {
			tmdbID = matches.Movies[0].ID
		}
	}
	if tmdbID <= 0 {
		return nil, errors.New("TMDB has no unambiguous metadata match")
	}
	var detail struct {
		Title      string `json:"title"`
		Name       string `json:"name"`
		Overview   string `json:"overview"`
		Poster     string `json:"poster_path"`
		Backdrop   string `json:"backdrop_path"`
		Released   string `json:"release_date"`
		FirstAired string `json:"first_air_date"`
		Runtime    int    `json:"runtime"`
		Genres     []struct {
			Name string `json:"name"`
		} `json:"genres"`
		tmdbDateFallbacks // also holds the season list
		Images            struct {
			Posters   []tmdbImage `json:"posters"`
			Backdrops []tmdbImage `json:"backdrops"`
		} `json:"images"`
	}
	// Danish text first. Brand-new titles can have artwork that TMDB has not
	// chosen as poster_path yet, so the image lists are the fallback.
	appended := "images"
	if section == "movie" {
		appended += ",release_dates"
	}
	query := url.Values{"language": {"da-DK"}, "append_to_response": {appended}, "include_image_language": {"da,null,en"}}
	if err := r.getJSON(ctx, "/"+section+"/"+strconv.Itoa(tmdbID)+"?"+query.Encode(), &detail); err != nil {
		return nil, err
	}
	if strings.TrimSpace(detail.Overview) == "" {
		// No Danish overview: the original/English one beats an empty page.
		var original struct {
			Overview string `json:"overview"`
		}
		if r.getJSON(ctx, "/"+section+"/"+strconv.Itoa(tmdbID), &original) == nil {
			detail.Overview = original.Overview
		}
	}
	if detail.Poster == "" && len(detail.Images.Posters) > 0 {
		detail.Poster = detail.Images.Posters[0].Path
	}
	if detail.Backdrop == "" && len(detail.Images.Backdrops) > 0 {
		detail.Backdrop = detail.Images.Backdrops[0].Path
	}
	name, date := detail.Title, detail.Released
	if kind == "series" {
		name, date = detail.Name, detail.FirstAired
	}
	date = r.titleDate(section, tmdbID, date, detail.tmdbDateFallbacks)
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("TMDB metadata has no title")
	}
	meta := map[string]any{"id": id, "type": kind, "name": name, "description": detail.Overview, "moviedb_id": tmdbID}
	if year := yearPrefix(date); year != "" {
		meta["releaseInfo"] = year
	}
	if len(date) == 10 {
		meta["released"] = date + "T00:00:00.000Z"
	}
	if strings.HasPrefix(detail.Poster, "/") {
		meta["poster"] = "https://image.tmdb.org/t/p/w500" + detail.Poster
	}
	if strings.HasPrefix(detail.Backdrop, "/") {
		meta["background"] = tmdbImageBase + detail.Backdrop
	}
	if detail.Runtime > 0 {
		meta["runtime"] = fmt.Sprintf("%d min", detail.Runtime)
	}
	genres := make([]string, 0, len(detail.Genres))
	for _, genre := range detail.Genres {
		genres = append(genres, genre.Name)
	}
	meta["genres"] = genres
	if kind != "series" {
		return meta, nil
	}
	if len(detail.Seasons) > 200 {
		return nil, errors.New("TMDB series has too many seasons")
	}
	type episode struct {
		Number   int    `json:"episode_number"`
		Name     string `json:"name"`
		Date     string `json:"air_date"`
		Overview string `json:"overview"`
		Still    string `json:"still_path"`
	}
	results := make([][]map[string]any, len(detail.Seasons))
	errs := make([]error, len(detail.Seasons))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(4, len(detail.Seasons)) {
		workers.Go(func() {
			for i := range jobs {
				season := detail.Seasons[i].Number
				if season < 0 || season > 999 {
					continue
				}
				var seasonData struct {
					Episodes []episode `json:"episodes"`
				}
				errs[i] = r.getJSON(ctx, "/tv/"+strconv.Itoa(tmdbID)+"/season/"+strconv.Itoa(season)+"?language=da-DK", &seasonData)
				for _, ep := range seasonData.Episodes {
					if ep.Number < 1 || ep.Number > 9999 {
						continue
					}
					video := map[string]any{"id": fmt.Sprintf("%s:%d:%d", id, season, ep.Number), "season": season, "episode": ep.Number, "name": ep.Name, "overview": ep.Overview}
					if ep.Name == "" {
						video["name"] = fmt.Sprintf("Afsnit %d", ep.Number)
					}
					if len(ep.Date) == 10 {
						video["released"] = ep.Date + "T00:00:00.000Z"
					}
					if strings.HasPrefix(ep.Still, "/") {
						video["thumbnail"] = "https://image.tmdb.org/t/p/w500" + ep.Still
					}
					results[i] = append(results[i], video)
				}
			}
		})
	}
	for i := range detail.Seasons {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	videos := make([]map[string]any, 0)
	for i, season := range results {
		if errs[i] != nil {
			return nil, errs[i]
		}
		videos = append(videos, season...)
	}
	sort.Slice(videos, func(i, j int) bool {
		if videos[i]["season"] != videos[j]["season"] {
			return videos[i]["season"].(int) < videos[j]["season"].(int)
		}
		return videos[i]["episode"].(int) < videos[j]["episode"].(int)
	})
	meta["videos"] = videos
	return meta, nil
}
