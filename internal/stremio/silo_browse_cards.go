package stremio

import (
	"fmt"
	"time"
)

func siloCardForItem(a *addon, item mediaItem) map[string]any {
	imdb := item.identity("imdb")
	kind := item.Kind
	card := map[string]any{
		"content_id": kind + ":" + imdb,
		"title":      item.Title,
		"type":       kind,
		"status":     "matched",
		"genres":     []string{},
		"imdb_id":    imdb,
	}
	if item.Year > 0 {
		card["year"] = item.Year
	}
	if !item.CreatedAt.IsZero() {
		card["added_at"] = item.CreatedAt.UTC().Format(time.RFC3339)
	}
	card["poster_url"] = "https://images.metahub.space/poster/medium/" + imdb + "/img"
	if item.Metadata != nil {
		if item.Metadata.PosterURL != "" {
			card["poster_url"] = item.Metadata.PosterURL
		}
		if item.Metadata.Overview != "" {
			card["overview"] = item.Metadata.Overview
		}
		if len(item.Metadata.Genres) > 0 {
			card["genres"] = item.Metadata.Genres
		}
		if item.Metadata.ReleaseDate != "" {
			card["release_date"] = item.Metadata.ReleaseDate
		}
		if item.Metadata.RuntimeMinutes > 0 {
			card["runtime"] = item.Metadata.RuntimeMinutes
			card["duration_seconds"] = item.Metadata.RuntimeMinutes * 60
		}
		if item.Metadata.Certification != "" {
			card["content_rating"] = item.Metadata.Certification
		}
		if rating, _, ok := bestRating(item.Metadata); ok {
			card["rating_imdb"] = rating
		}
	}
	return card
}

func siloEpisodeFromVideo(imdb, seriesTitle string, series mediaItem, video map[string]any) (map[string]any, int, int) {
	season := siloInt(video["season"])
	episode := siloInt(video["episode"])
	if episode == 0 {
		episode = siloInt(video["number"])
	}
	title := siloString(video["name"])
	if title == "" {
		title = siloString(video["title"])
	}
	if title == "" {
		title = fmt.Sprintf("Afsnit %d", episode)
	}
	contentID := fmt.Sprintf("episode:%s:%d:%d", imdb, season, episode)
	card := map[string]any{
		"content_id": contentID, "type": "episode", "title": title, "status": "matched",
		"genres": []string{}, "series_id": "series:" + imdb, "series_title": seriesTitle,
		"season_number": season, "episode_number": episode, "imdb_id": imdb,
	}
	if series.Year > 0 {
		card["year"] = series.Year
	}
	if !series.CreatedAt.IsZero() {
		card["added_at"] = series.CreatedAt.UTC().Format(time.RFC3339)
	}
	if overview := siloString(video["overview"]); overview != "" {
		card["overview"] = overview
	}
	if released := siloString(video["released"]); len(released) >= 10 {
		card["air_date"] = released[:10]
	}
	still := siloString(video["thumbnail"])
	if still != "" {
		card["poster_url"] = still
		card["backdrop_url"] = still
	} else if series.Metadata != nil && series.Metadata.PosterURL != "" {
		card["poster_url"] = series.Metadata.PosterURL
	}
	if series.Metadata != nil && len(series.Metadata.Genres) > 0 {
		card["genres"] = series.Metadata.Genres
	}
	return card, season, episode
}
