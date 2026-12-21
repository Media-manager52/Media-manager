package stremio

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

func (s *siloServer) handleSeriesSeasons(w http.ResponseWriter, r *http.Request, v Viewer) {
	id := r.PathValue("id")
	ref, ok := parseSiloContentID(id)
	if !ok {
		if strings.HasPrefix(id, "tt") || strings.HasPrefix(id, "tmdb:") {
			ref = siloContentRef{Kind: "series", IMDb: id}
			ok = true
		}
	}
	if !ok || ref.IMDb == "" {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	a := s.addonFor(v)
	if a == nil {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	resolved, allowed := s.siloTitleAllowed(r.Context(), a, v, "series", ref.IMDb)
	if !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	item, _, found, _ := s.mediaItemByIMDBKind(r.Context(), a, v, "series", resolved)
	meta := s.fetchMeta(r.Context(), a, "series", resolved)
	if !found {
		if len(meta) == 0 {
			siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
			return
		}
		item = siloFallbackItem(ref, "series", meta)
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": siloSeasonsJSON(a, item, meta, ref.IMDb)})
}

func (s *siloServer) mediaItemByIMDBKind(ctx context.Context, a *addon, v Viewer, kind, imdb string) (mediaItem, mediaDetail, bool, error) {
	return s.mediaItemByIMDb(ctx, a, v, kind, imdb, 0, 0)
}

func siloSeasonsJSON(a *addon, series mediaItem, meta map[string]any, imdb string) []any {
	raw, _ := meta["videos"].([]any)
	order := []int{}
	counts := map[int]int{}
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		season := siloInt(video["season"])
		if season < 0 {
			continue
		}
		if _, ok := counts[season]; !ok {
			order = append(order, season)
		}
		counts[season]++
	}
	sort.Ints(order)
	poster := ""
	if series.Metadata != nil {
		poster = series.Metadata.PosterURL
	}
	if poster == "" {
		poster = "https://images.metahub.space/poster/medium/" + imdb + "/img"
	}
	out := make([]any, 0, len(order))
	for _, season := range order {
		title := fmt.Sprintf("Sæson %d", season)
		if season == 0 {
			title = "Specials"
		}
		out = append(out, map[string]any{
			"content_id": fmt.Sprintf("season:%s:%d:0", imdb, season), "season_number": season,
			"title": title, "episode_count": counts[season], "is_specials": season == 0,
			"poster_url": poster,
		})
	}
	return out
}

func (s *siloServer) handleSeriesSeasonEpisodes(w http.ResponseWriter, r *http.Request, v Viewer) {
	id := r.PathValue("id")
	ref, ok := parseSiloContentID(id)
	if !ok {
		if strings.HasPrefix(id, "tt") || strings.HasPrefix(id, "tmdb:") {
			ref = siloContentRef{Kind: "series", IMDb: id}
			ok = true
		}
	}
	if !ok || ref.IMDb == "" {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	season, err := strconv.Atoi(r.PathValue("num"))
	if err != nil {
		siloProblem(w, http.StatusBadRequest, "invalid_request", "Season number is invalid.")
		return
	}
	s.writeSeasonEpisodes(w, r, v, ref.IMDb, season)
}

func (s *siloServer) handleCatalogItemEpisodes(w http.ResponseWriter, r *http.Request, v Viewer) {
	ref, ok := parseSiloContentID(r.PathValue("id"))
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	switch ref.Kind {
	case "series":
		season := -1
		if rawSeason := strings.TrimSpace(r.URL.Query().Get("season_number")); rawSeason != "" {
			season = siloIntParam(rawSeason)
		}
		s.writeSeasonEpisodes(w, r, v, ref.IMDb, season)
	case "season":
		s.writeSeasonEpisodes(w, r, v, ref.IMDb, ref.Season)
	default:
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
	}
}

func (s *siloServer) writeSeasonEpisodes(w http.ResponseWriter, r *http.Request, v Viewer, imdb string, season int) {
	a := s.addonFor(v)
	if a == nil {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	resolved, allowed := s.siloTitleAllowed(r.Context(), a, v, "series", imdb)
	if !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
		return
	}
	item, _, found, _ := s.mediaItemByIMDBKind(r.Context(), a, v, "series", resolved)
	meta := s.fetchMeta(r.Context(), a, "series", resolved)
	if !found {
		if len(meta) == 0 {
			siloProblem(w, http.StatusNotFound, "not_found", "Series not found.")
			return
		}
		item = siloFallbackItem(siloContentRef{Kind: "series", IMDb: imdb}, "series", meta)
	}
	var videos []map[string]any
	if season < 0 {
		raw, _ := meta["videos"].([]any)
		for _, entry := range raw {
			if video, ok := entry.(map[string]any); ok && video != nil {
				videos = append(videos, video)
			}
		}
		sort.SliceStable(videos, func(i, j int) bool {
			si, sj := siloInt(videos[i]["season"]), siloInt(videos[j]["season"])
			if si != sj {
				return si < sj
			}
			return siloVideoEpisode(videos[i]) < siloVideoEpisode(videos[j])
		})
	} else {
		videos = siloVideosForSeason(meta, season)
		sort.SliceStable(videos, func(i, j int) bool {
			return siloVideoEpisode(videos[i]) < siloVideoEpisode(videos[j])
		})
	}
	out := make([]any, 0, len(videos))
	for _, video := range videos {
		card, _, _ := siloEpisodeFromVideo(imdb, item.Title, item, video)
		runtime := parseMetaRuntimeMinutes(siloString(video["runtime"]))
		if runtime == 0 && item.Metadata != nil {
			runtime = item.Metadata.RuntimeMinutes
		}
		card["runtime"] = runtime
		out = append(out, card)
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *siloServer) handleWatch(w http.ResponseWriter, r *http.Request, v Viewer) {
	ref, ok := parseSiloContentID(r.PathValue("id"))
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	a := s.addonFor(v)
	if a == nil {
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	ctx := siloViewerContext(r, v)
	resolved, allowed := s.siloTitleAllowed(ctx, a, v, ref.Kind, ref.IMDb)
	if !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	var item mediaItem
	var meta map[string]any
	var watch map[string]any
	var views []siloFileView
	switch ref.Kind {
	case "movie":
		found := false
		item, _, found, _ = s.mediaItemByIMDBKind(ctx, a, v, "movie", resolved)
		meta = s.fetchMeta(ctx, a, "movie", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "movie", meta)
		} else {
			views, _ = s.fileViews(ctx, a, v, "movie", resolved, 0, 0)
		}
		watch = map[string]any{"content_id": "movie:" + ref.IMDb, "type": "movie", "title": item.Title}
		if name := siloString(meta["name"]); name != "" {
			watch["title"] = name
		}
		watch["year"] = item.Year
		if description := siloString(meta["description"]); description != "" {
			watch["overview"] = description
		} else if item.Metadata != nil {
			watch["overview"] = item.Metadata.Overview
		}
		if poster := siloString(meta["poster"]); poster != "" {
			watch["poster_url"] = poster
		} else if item.Metadata != nil && item.Metadata.PosterURL != "" {
			watch["poster_url"] = item.Metadata.PosterURL
		}
		if background := siloString(meta["background"]); background != "" {
			watch["backdrop_url"] = background
		}
	case "episode":
		found := false
		item, _, found, _ = s.mediaItemByIMDBKind(ctx, a, v, "series", resolved)
		meta = s.fetchMeta(ctx, a, "series", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "series", meta)
		}
		if found {
			views, _ = s.fileViews(ctx, a, v, "series", resolved, ref.Season, ref.Episode)
		}
		card, _, _ := s.episodeCard(a, item, meta, ref.Season, ref.Episode)
		if card == nil && len(views) > 0 {
			card = siloSyntheticEpisodeCard(resolved, item, ref.Season, ref.Episode)
		}
		if card == nil {
			siloProblem(w, http.StatusNotFound, "not_found", "Episode not found.")
			return
		}
		watch = map[string]any{
			"content_id":     card["content_id"],
			"type":           "episode",
			"title":          card["title"],
			"series_id":      "series:" + ref.IMDb,
			"series_title":   item.Title,
			"season_number":  ref.Season,
			"episode_number": ref.Episode,
			"year":           item.Year,
		}
		if overview, ok := card["overview"]; ok {
			watch["overview"] = overview
		}
		if poster, ok := card["poster_url"]; ok {
			watch["poster_url"] = poster
		}
		if backdrop, ok := card["backdrop_url"]; ok {
			watch["backdrop_url"] = backdrop
		}
		if airDate, ok := card["air_date"]; ok {
			watch["air_date"] = airDate
		}
	case "series", "season":
		siloProblem(w, http.StatusNotFound, "not_found", "Open an episode to play a series.")
		return
	default:
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	versions := make([]any, 0, len(views))
	subtitles := []any{}
	for i, view := range views {
		versions = append(versions, siloFileVersion(view, true))
		if i == 0 {
			for _, sub := range view.Subtitles {
				subtitles = append(subtitles, sub)
			}
		}
	}
	if a.usenet != nil {
		for _, source := range s.siloUsenetVersions(ctx, a, v, ref) {
			versions = append(versions, source.Watch)
		}
	}
	watch["versions"] = versions
	watch["subtitles"] = subtitles
	if contentID := siloString(watch["content_id"]); contentID != "" {
		card := map[string]any{
			"content_id": contentID, "type": watch["type"], "title": watch["title"],
			"status": "matched", "genres": []string{},
		}
		if item.Metadata != nil {
			if len(item.Metadata.Genres) > 0 {
				card["genres"] = item.Metadata.Genres
			}
		}
		for _, key := range []string{"year", "overview", "poster_url", "backdrop_url", "air_date",
			"series_id", "series_title", "season_number", "episode_number", "imdb_id"} {
			if value, ok := watch[key]; ok {
				card[key] = value
			}
		}
		if genres := siloMetaGenres(meta, item); len(genres) > 0 {
			card["genres"] = genres
		}
		s.rememberCard(contentID, card)
		watch["user_data"] = s.watchUserData(v, contentID)
	}
	writeSiloJSON(w, http.StatusOK, watch)
}
