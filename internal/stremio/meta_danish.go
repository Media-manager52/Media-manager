package stremio

import (
	"encoding/json"
	"regexp"
	"strings"
)

// applyDanishMeta overlays Danish title, plot and genres from TMDB onto a
// Cinemeta meta object without touching episode lists, IDs, ratings, cast,
// links, trailers, or existing artwork.
func applyDanishMeta(meta map[string]any, overlay tmdbDanishMeta) {
	if overlay.Name != "" {
		meta["name"] = overlay.Name
	}
	if overlay.Description != "" {
		meta["description"] = overlay.Description
	}
	if len(overlay.Genres) > 0 {
		genres := make([]string, len(overlay.Genres))
		copy(genres, overlay.Genres)
		meta["genres"] = genres
	} else if overlay.matched {
		if translated := translateDanishGenres(meta["genres"]); len(translated) > 0 {
			meta["genres"] = translated
		}
	}
	if overlay.Poster != "" && upgradeableMetaArt(meta["poster"]) {
		meta["poster"] = overlay.Poster
	}
	if overlay.Background != "" && upgradeableMetaArt(meta["background"]) {
		meta["background"] = overlay.Background
	}
	if overlay.Logo != "" && upgradeableMetaArt(meta["logo"]) {
		meta["logo"] = overlay.Logo
	}
}

func videoSeasons(meta map[string]any) []int {
	raw, _ := meta["videos"].([]any)
	if len(raw) == 0 {
		return nil
	}
	seen := map[int]bool{}
	seasons := []int{}
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		season := metaInt(video["season"])
		if season >= 1 && !seen[season] {
			seen[season] = true
			seasons = append(seasons, season)
		}
	}
	return seasons
}

// applyDanishEpisodes overlays Danish episode names, overviews and HD still
// thumbnails from TMDB onto Cinemeta's video list without altering IDs,
// numbering, ordering or release dates.
func applyDanishEpisodes(meta map[string]any, episodes map[seasonEpisodeKey]tmdbDanishEpisode) {
	if len(episodes) == 0 {
		return
	}
	raw, _ := meta["videos"].([]any)
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		key := seasonEpisodeKey{season: metaInt(video["season"]), episode: metaInt(video["episode"])}
		ep, ok := episodes[key]
		if !ok {
			continue
		}
		if ep.Name != "" && !isGenericEpisodeName(ep.Name) {
			video["name"] = ep.Name
			if _, hasTitle := video["title"]; hasTitle {
				video["title"] = ep.Name
			}
		} else if ep.Name != "" && emptyMetaString(video["name"]) {
			video["name"] = ep.Name
		}
		if ep.Overview != "" {
			video["overview"] = ep.Overview
			if _, hasDesc := video["description"]; hasDesc {
				video["description"] = ep.Overview
			}
		}
		if ep.Still != "" && upgradeableMetaArt(video["thumbnail"]) {
			video["thumbnail"] = ep.Still
		}
	}
}

var genericEpisodePattern = regexp.MustCompile(`(?i)^(?:episode|afsnit|ep\.?)\s*\d+$`)

func isGenericEpisodeName(name string) bool {
	return genericEpisodePattern.MatchString(strings.TrimSpace(name))
}

func metaInt(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func emptyMetaString(value any) bool {
	s, ok := value.(string)
	return !ok || strings.TrimSpace(s) == ""
}

// upgradeableMetaArt reports whether an artwork field is missing or still uses
// Cinemeta's low-resolution Metahub thumbnail, so TMDB's w780/w1280 artwork
// can upgrade it without clobbering bespoke non-Metahub artwork.
func upgradeableMetaArt(value any) bool {
	if emptyMetaString(value) {
		return true
	}
	s, _ := value.(string)
	return strings.Contains(strings.ToLower(s), "metahub.space/")
}
