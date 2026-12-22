package stremio

import (
	"fmt"
	"strconv"
)

// liveMetaCard builds the card of a title in a row that is filled on request
// (ready titles, family favourites): from the catalog snapshot when it knows
// the title, else from the library item, else from the name and year alone.
func (a *addon) liveMetaCard(kind, imdb, fallbackName string, fallbackYear int, media *mediaItem) (map[string]any, []string) {
	if snap := a.currentSnapshot(); snap != nil {
		if item, ok := snap.Lookup(imdb); ok {
			poster := item.Poster
			if poster == "" {
				poster = "https://images.metahub.space/poster/medium/" + imdb + "/img"
			}
			meta := map[string]any{
				"id":     imdb,
				"type":   kind,
				"name":   firstNonEmpty(item.Name, fallbackName, imdb),
				"poster": poster,
			}
			if item.Background != "" {
				meta["background"] = item.Background
			}
			if item.ReleaseInfo != "" {
				meta["releaseInfo"] = item.ReleaseInfo
			} else if fallbackYear > 0 {
				meta["releaseInfo"] = strconv.Itoa(fallbackYear)
			}
			if item.IMDbRating != nil {
				meta["imdbRating"] = fmt.Sprintf("%.1f", *item.IMDbRating)
			}
			if len(item.Genres) > 0 {
				if translated := translateDanishGenres(item.Genres); len(translated) > 0 {
					meta["genres"] = translated
				} else {
					meta["genres"] = item.Genres
				}
			}
			if item.Description != "" {
				meta["description"] = item.Description
			}
			return meta, item.Genres
		}
	}
	if media != nil {
		meta := metaPreview(*media)
		var genres []string
		if media.Metadata != nil {
			genres = media.Metadata.Genres
			if translated := translateDanishGenres(genres); len(translated) > 0 {
				meta["genres"] = translated
			}
		}
		return meta, genres
	}
	meta := map[string]any{
		"id":     imdb,
		"type":   kind,
		"name":   firstNonEmpty(fallbackName, imdb),
		"poster": "https://images.metahub.space/poster/medium/" + imdb + "/img",
	}
	if fallbackYear > 0 {
		meta["releaseInfo"] = strconv.Itoa(fallbackYear)
	}
	return meta, nil
}
