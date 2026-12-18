package metadataproviders

import (
	"context"
	"strconv"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
)

// Metadata describes one movie ("movie") or series ("tv") by TMDB id.
func (source *PlexDiscovery) Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error) {
	item, err := source.match(ctx, mediaType, tmdbID)
	if err != nil {
		return seerr.Metadata{}, err
	}
	value := seerr.Metadata{ID: tmdbID, Overview: item.Summary, PosterPath: tmdbImagePath(item.Thumb), BackdropPath: tmdbImagePath(item.Art), VoteAverage: item.Rating, Genres: []seerr.Genre{}, Networks: []seerr.Network{}}
	value.ExternalIDs.IMDbID = item.guid("imdb")
	if tvdb, parseErr := strconv.ParseInt(item.guid("tvdb"), 10, 64); parseErr == nil && tvdb > 0 {
		value.ExternalIDs.TVDBID = &tvdb
	}
	for _, genre := range item.Genres {
		if genre.Tag != "" {
			value.Genres = append(value.Genres, seerr.Genre{Name: genre.Tag})
		}
	}
	minutes := item.Duration / 60_000
	if mediaType == "tv" {
		value.Name, value.OriginalName, value.FirstAirDate = item.displayTitle(), item.OriginalTitle, item.OriginallyAvailableAt
		if minutes > 0 && minutes <= 1_440 {
			value.EpisodeRunTime = []uint16{uint16(minutes)}
		}
		if item.IsContinuingSeries != nil {
			value.Status = "Ended"
			if *item.IsContinuingSeries {
				value.Status = "Returning Series"
			}
		}
		for _, network := range item.Networks {
			if network.Tag != "" {
				value.Networks = append(value.Networks, seerr.Network{Name: network.Tag})
			}
		}
		seasons, err := source.children(ctx, item.RatingKey)
		if err != nil {
			return seerr.Metadata{}, err
		}
		for _, season := range seasons {
			if season.Type == "season" && season.Index >= 0 {
				value.Seasons = append(value.Seasons, seerr.SeasonSummary{SeasonNumber: season.Index})
			}
		}
		return value, nil
	}
	value.Title, value.OriginalTitle, value.ReleaseDate = item.displayTitle(), item.OriginalTitle, item.OriginallyAvailableAt
	if minutes > 0 && minutes <= 1_440 {
		runtime := uint16(minutes)
		value.Runtime = &runtime
	}
	return value, nil
}

// SeasonMetadata lists one season's episodes of a series by TMDB id.
func (source *PlexDiscovery) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error) {
	show, err := source.match(ctx, "tv", tmdbID)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	seasons, err := source.children(ctx, show.RatingKey)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	for _, candidate := range seasons {
		if candidate.Type != "season" || candidate.Index != int(season) {
			continue
		}
		episodes, err := source.children(ctx, candidate.RatingKey)
		if err != nil {
			return seerr.SeasonMetadata{}, err
		}
		result := seerr.SeasonMetadata{SeasonNumber: season, Episodes: []seerr.EpisodeMetadata{}}
		if id, parseErr := strconv.ParseInt(candidate.guid("tmdb"), 10, 64); parseErr == nil {
			result.ID = id
		}
		for _, episode := range episodes {
			if episode.Type != "episode" || episode.Index <= 0 || episode.Index > 32_767 {
				continue
			}
			number := seerr.EpisodeMetadata{EpisodeNumber: int16(episode.Index), Name: episode.Title, AirDate: episode.OriginallyAvailableAt}
			if id, parseErr := strconv.ParseInt(episode.guid("tmdb"), 10, 64); parseErr == nil {
				number.ID = id
			}
			result.Episodes = append(result.Episodes, number)
		}
		return result, nil
	}
	return seerr.SeasonMetadata{}, ErrIdentityUnavailable
}
