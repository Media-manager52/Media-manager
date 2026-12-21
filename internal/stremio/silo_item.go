package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

type siloContentRef struct {
	Kind    string // movie, series, episode, season
	IMDb    string
	Season  int
	Episode int
}

func parseSiloContentID(id string) (siloContentRef, bool) {
	id = strings.TrimSpace(id)
	for _, kind := range []string{"movie", "series"} {
		if rest, ok := strings.CutPrefix(id, kind+":"); ok {
			if rest == "" {
				return siloContentRef{}, false
			}
			return siloContentRef{Kind: kind, IMDb: rest}, true
		}
	}
	for _, kind := range []string{"episode", "season"} {
		if rest, ok := strings.CutPrefix(id, kind+":"); ok {
			last := strings.LastIndex(rest, ":")
			if last < 0 {
				return siloContentRef{}, false
			}
			prev := strings.LastIndex(rest[:last], ":")
			if prev < 0 {
				return siloContentRef{}, false
			}
			mediaID := rest[:prev]
			season, errSeason := strconv.Atoi(rest[prev+1 : last])
			episode := 0
			var errEpisode error
			if kind == "episode" {
				episode, errEpisode = strconv.Atoi(rest[last+1:])
			}
			if mediaID == "" || errSeason != nil || errEpisode != nil {
				return siloContentRef{}, false
			}
			return siloContentRef{Kind: kind, IMDb: mediaID, Season: season, Episode: episode}, true
		}
	}
	return siloContentRef{}, false
}

func siloFallbackItem(ref siloContentRef, kind string, meta map[string]any) mediaItem {
	title := siloString(meta["name"])
	year := siloYear(siloString(meta["releaseInfo"]))
	if y := siloInt(meta["year"]); y > 0 {
		year = y
	}
	md := &mediaMetadata{
		Overview: siloString(meta["description"]), PosterURL: siloString(meta["poster"]),
		Genres: siloStrings(meta["genres"]), ReleaseDate: siloString(meta["releaseDate"]),
		RuntimeMinutes: parseMetaRuntimeMinutes(siloString(meta["runtime"])),
		Certification:  siloString(meta["certification"]),
		Status:         siloString(meta["status"]),
	}
	return mediaItem{
		Kind: kind, Title: title, Year: year, Metadata: md,
		Identities: []identity{{Namespace: "imdb", Value: ref.IMDb, State: "verified"}},
	}
}

func (s *siloServer) mediaItemByIMDb(ctx context.Context, a *addon, v Viewer, kind, imdb string, season, episode int) (mediaItem, mediaDetail, bool, error) {
	resolved, allowed := s.siloTitleAllowed(ctx, a, v, kind, imdb)
	if !allowed {
		return mediaItem{}, mediaDetail{}, false, nil
	}
	var item mediaItem
	var found bool
	var err error
	if a.cfg.ReadyFirst {
		item, found, err = a.mm.Lookup(ctx, kind, resolved)
	} else {
		var library *libraryIndex
		library, err = a.mm.Library(ctx)
		if err == nil && library != nil {
			item, found = library.byIMDb[resolved]
		}
	}
	if err != nil || !found || item.Kind != kind {
		return mediaItem{}, mediaDetail{}, found, err
	}
	detail, err := a.mm.Detail(ctx, item.ID)
	if err != nil {
		return mediaItem{}, mediaDetail{}, false, err
	}
	return item, detail, true, nil
}

func (s *siloServer) fetchMeta(ctx context.Context, a *addon, kind, imdb string) map[string]any {
	metaCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	body, err := a.contentMeta(metaCtx, kind, imdb)
	if err != nil {
		return map[string]any{}
	}
	var envelope struct {
		Meta map[string]any `json:"meta"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Meta == nil {
		return map[string]any{}
	}
	return envelope.Meta
}

func (s *siloServer) handleCatalogItem(w http.ResponseWriter, r *http.Request, v Viewer) {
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
	switch ref.Kind {
	case "movie":
		item, _, found, _ := s.mediaItemByIMDb(ctx, a, v, "movie", resolved, 0, 0)
		meta := s.fetchMeta(ctx, a, "movie", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "movie", meta)
		}
		var views []siloFileView
		if found {
			views, _ = s.fileViews(ctx, a, v, "movie", resolved, 0, 0)
		}
		writeSiloJSON(w, http.StatusOK, s.catalogDetail(a, item, meta, nil, views, "movie", ref))
	case "series":
		item, _, found, _ := s.mediaItemByIMDb(ctx, a, v, "series", resolved, 0, 0)
		meta := s.fetchMeta(ctx, a, "series", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "series", meta)
		}
		writeSiloJSON(w, http.StatusOK, s.seriesDetail(a, item, meta, ref))
	case "episode":
		item, _, found, _ := s.mediaItemByIMDb(ctx, a, v, "series", resolved, ref.Season, ref.Episode)
		meta := s.fetchMeta(ctx, a, "series", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "series", meta)
		}
		var views []siloFileView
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
		writeSiloJSON(w, http.StatusOK, s.catalogDetail(a, item, meta, card, views, "episode", ref))
	case "season":
		item, _, found, _ := s.mediaItemByIMDb(ctx, a, v, "series", resolved, 0, 0)
		meta := s.fetchMeta(ctx, a, "series", resolved)
		if !found {
			if len(meta) == 0 {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			item = siloFallbackItem(ref, "series", meta)
		}
		episodes := siloVideosForSeason(meta, ref.Season)
		card := map[string]any{
			"content_id": "season:" + ref.IMDb + ":" + strconv.Itoa(ref.Season) + ":0",
			"type":       "season", "title": fmt.Sprintf("Sæson %d", ref.Season), "status": "matched",
			"genres": []string{}, "series_id": "series:" + ref.IMDb, "series_title": item.Title,
			"season_number": ref.Season,
		}
		if item.Metadata != nil {
			if item.Metadata.PosterURL != "" {
				card["poster_url"] = item.Metadata.PosterURL
			}
			if len(item.Metadata.Genres) > 0 {
				card["genres"] = item.Metadata.Genres
			}
		}
		detail := s.catalogDetail(a, item, meta, card, nil, "season", ref)
		detail["episode_count"] = len(episodes)
		writeSiloJSON(w, http.StatusOK, detail)
	default:
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
	}
}

func siloVideosForSeason(meta map[string]any, season int) []map[string]any {
	var out []map[string]any
	raw, _ := meta["videos"].([]any)
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		if siloInt(video["season"]) == season {
			out = append(out, video)
		}
	}
	return out
}

func siloSyntheticEpisodeCard(imdb string, series mediaItem, season, episode int) map[string]any {
	return map[string]any{
		"content_id":     fmt.Sprintf("episode:%s:%d:%d", imdb, season, episode),
		"type":           "episode",
		"title":          fmt.Sprintf("Afsnit %d", episode),
		"status":         "matched",
		"genres":         []string{},
		"series_id":      "series:" + imdb,
		"series_title":   series.Title,
		"season_number":  season,
		"episode_number": episode,
	}
}

func (s *siloServer) episodeCard(a *addon, series mediaItem, meta map[string]any, season, episode int) (map[string]any, int, int) {
	imdb := series.identity("imdb")
	raw, _ := meta["videos"].([]any)
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		if siloInt(video["season"]) == season && episode > 0 && siloVideoEpisode(video) == episode {
			card, _, _ := siloEpisodeFromVideo(imdb, series.Title, series, video)
			return card, season, episode
		}
	}
	return nil, 0, 0
}

func siloCastCrew(meta map[string]any) ([]any, []any) {
	cast := []any{}
	for i, name := range siloStrings(meta["cast"]) {
		cast = append(cast, map[string]any{"name": name, "character": "", "order": i})
	}
	crew := []any{}
	for _, name := range siloStrings(meta["director"]) {
		crew = append(crew, map[string]any{"name": name, "job": "Director"})
	}
	for _, name := range siloStrings(meta["writer"]) {
		crew = append(crew, map[string]any{"name": name, "job": "Writer"})
	}
	return cast, crew
}

func siloMetaRatings(meta map[string]any) []any {
	ratings := []any{}
	if value := siloFloat(meta["imdbRating"]); value > 0 {
		ratings = append(ratings, map[string]any{
			"source": "imdb", "name": "IMDb", "score": value * 10,
			"display": fmt.Sprintf("%.1f", value),
		})
	}
	return ratings
}

func siloMetaGenres(meta map[string]any, fallback mediaItem) []string {
	if genres := siloStrings(meta["genres"]); len(genres) > 0 {
		return genres
	}
	if fallback.Metadata != nil && len(fallback.Metadata.Genres) > 0 {
		return fallback.Metadata.Genres
	}
	return []string{}
}

func (s *siloServer) seriesDetail(a *addon, item mediaItem, meta map[string]any, ref siloContentRef) map[string]any {
	imdb := ref.IMDb
	card := siloCardForItem(a, item)
	card["content_id"] = "series:" + imdb
	card["type"] = "series"
	if name := siloString(meta["name"]); name != "" {
		card["title"] = name
	}
	if description := siloString(meta["description"]); description != "" {
		card["overview"] = description
	}
	if background := siloString(meta["background"]); background != "" {
		card["backdrop_url"] = background
	}
	if logo := siloString(meta["logo"]); logo != "" {
		card["logo_url"] = logo
	}
	if poster := siloString(meta["poster"]); poster != "" {
		card["poster_url"] = poster
	}
	if year := siloInt(meta["year"]); year > 0 {
		card["year"] = year
	}
	if status := siloString(meta["status"]); status != "" {
		card["show_status"] = status
	}
	card["genres"] = siloMetaGenres(meta, item)
	if item.Metadata != nil && item.Metadata.ReleaseDate != "" {
		card["first_air_date"] = item.Metadata.ReleaseDate
		card["release_date"] = item.Metadata.ReleaseDate
	}
	cast, crew := siloCastCrew(meta)
	card["cast"] = cast
	card["crew"] = crew
	card["ratings"] = siloMetaRatings(meta)
	card["subtitles"] = []any{}
	card["versions"] = []any{}
	card["status"] = "matched"
	if tmdb := item.identity("tmdb"); tmdb != "" {
		card["tmdb_id"] = tmdb
	}
	if len(siloStrings(meta["videos"])) == 0 {
		if raw, _ := meta["videos"].([]any); len(raw) > 0 {
			seasons := map[int]bool{}
			for _, entry := range raw {
				if video, ok := entry.(map[string]any); ok {
					if season := siloInt(video["season"]); season >= 0 {
						seasons[season] = true
					}
				}
			}
			card["season_count"] = len(seasons)
		}
	}
	card["imdb_id"] = imdb
	return card
}

func (s *siloServer) catalogDetail(a *addon, item mediaItem, meta map[string]any, card map[string]any, views []siloFileView, kind string, ref siloContentRef) map[string]any {
	detail := map[string]any{}
	if card == nil {
		card = siloCardForItem(a, item)
	}
	for k, val := range card {
		detail[k] = val
	}
	detail["status"] = "matched"
	detail["genres"] = siloMetaGenres(meta, item)
	if cast, crew := siloCastCrew(meta); len(cast) > 0 || len(crew) > 0 {
		detail["cast"], detail["crew"] = cast, crew
	} else if _, ok := detail["cast"]; !ok {
		detail["cast"], detail["crew"] = []any{}, []any{}
	}
	if _, ok := detail["ratings"]; !ok {
		detail["ratings"] = siloMetaRatings(meta)
	}
	if description := siloString(meta["description"]); description != "" {
		detail["overview"] = description
	}
	if background := siloString(meta["background"]); background != "" {
		detail["backdrop_url"] = background
	}
	if poster := siloString(meta["poster"]); poster != "" {
		detail["poster_url"] = poster
	}
	if runtimeStr := siloString(meta["runtime"]); runtimeStr != "" {
		detail["runtime"] = parseMetaRuntimeMinutes(runtimeStr)
	}
	versions := make([]any, 0, len(views))
	subtitles := []any{}
	for i, view := range views {
		versions = append(versions, siloFileVersion(view, false))
		if i == 0 {
			for _, sub := range view.Subtitles {
				subtitles = append(subtitles, sub)
			}
		}
	}
	if views == nil {
		versions = []any{}
	}
	detail["versions"] = versions
	detail["subtitles"] = subtitles
	detail["imdb_id"] = ref.IMDb
	if tmdb := item.identity("tmdb"); tmdb != "" {
		detail["tmdb_id"] = tmdb
	}
	return detail
}

func parseMetaRuntimeMinutes(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var hours, minutes int
	if n, err := fmt.Sscanf(raw, "%dh %dmin", &hours, &minutes); err == nil && n >= 1 {
		return hours*60 + minutes
	}
	if _, err := fmt.Sscanf(raw, "%d min", &minutes); err == nil {
		return minutes
	}
	if total, err := strconv.Atoi(raw); err == nil {
		return total / 60
	}
	return 0
}

func siloFileVersion(view siloFileView, watch bool) map[string]any {
	version := map[string]any{
		"file_id": view.NumericID, "resolution": view.Resolution,
		"codec_video": view.VideoCodec, "codec_audio": view.AudioCodec, "hdr": view.HDR,
		"container": view.Container, "file_size": view.Size, "bitrate": view.Bitrate,
		"added_at": time.Now().UTC().Format(time.RFC3339),
	}
	name := path.Base(view.File.DestinationRelative)
	if name == "." || name == "/" || name == "" {
		name = path.Base(view.File.SourceRelative)
	}
	version["file_name"] = name
	if len(view.VideoTracks) > 0 {
		version["video_tracks"] = view.VideoTracks
	}
	if len(view.AudioTracks) > 0 {
		version["audio_tracks"] = view.AudioTracks
	}
	if len(view.SubtitleJSON) > 0 {
		version["subtitle_tracks"] = view.SubtitleJSON
	}
	if watch {
		version["duration_seconds"] = view.Duration
		version["marker_segments"] = []any{}
		version["trickplay_available"] = false
	} else {
		version["duration"] = view.Duration
	}
	return version
}

func (s *siloServer) handleCatalogItemVersions(w http.ResponseWriter, r *http.Request, v Viewer) {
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
	resolved, allowed := s.siloTitleAllowed(r.Context(), a, v, ref.Kind, ref.IMDb)
	if !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
		return
	}
	ref.IMDb = resolved
	views := s.viewsForRef(r.Context(), a, v, ref)
	out := make([]any, 0, len(views))
	for _, view := range views {
		out = append(out, siloFileVersion(view, false))
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *siloServer) viewsForRef(ctx context.Context, a *addon, v Viewer, ref siloContentRef) []siloFileView {
	switch ref.Kind {
	case "movie":
		views, _ := s.fileViews(ctx, a, v, "movie", ref.IMDb, 0, 0)
		return views
	case "episode":
		views, _ := s.fileViews(ctx, a, v, "series", ref.IMDb, ref.Season, ref.Episode)
		return views
	}
	return nil
}
