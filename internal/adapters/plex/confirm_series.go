package plex

import (
	"context"
	"encoding/xml"
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
	"time"
)

// ConfirmSeries verifies the series identity on the show and every expected
// episode path on its leaves. A title match by itself is never confirmation.
func (client *Client) ConfirmSeries(ctx context.Context, expected ExpectedSeries) ([]Confirmation, error) {
	if !numeric(expected.LibraryKey) || len(expected.PlexVisiblePaths) == 0 || len(expected.ProviderGUIDs) == 0 {
		return nil, ErrInvalidConfig
	}
	for _, path := range expected.PlexVisiblePaths {
		if !filepath.IsAbs(path) {
			return nil, ErrInvalidConfig
		}
	}
	body, err := client.get(ctx, "/library/sections/"+expected.LibraryKey+"/all", url.Values{"title": []string{expected.Title}, "type": []string{"2"}})
	if err != nil {
		return nil, err
	}
	var shows struct {
		Items []Item `xml:"Directory"`
	}
	if err := xml.Unmarshal(body, &shows); err != nil {
		return nil, err
	}
	tried := make(map[string]bool, len(shows.Items))
	leafShowMismatch := make(map[string]bool)
	for _, show := range shows.Items {
		tried[show.RatingKey] = true
		confirmations, err := client.confirmShow(ctx, show, expected)
		// A same-titled show with another identity is not evidence by itself;
		// it only matters if the folder lookup proves it owns the path.
		leafShowMismatch[show.RatingKey] = errors.Is(err, ErrIdentityMismatch)
		if !errors.Is(err, ErrNotConfirmed) {
			return confirmations, err
		}
	}
	// Plex may list the show under a localized title the filter cannot match.
	// Find the show that owns the first expected episode path through the
	// folder tree, then apply the same identity and every-leaf checks.
	leaves, err := client.itemsAtPath(ctx, expected.LibraryKey, expected.PlexVisiblePaths[0])
	if err != nil {
		return nil, err
	}
	result := ErrNotConfirmed
	for _, leaf := range leaves {
		key := leaf.GrandparentRatingKey
		if !numeric(key) {
			continue
		}
		if tried[key] {
			// The title pass already evaluated this show; the path proves it
			// owns the expected episode, so its identity result is precise.
			if leafShowMismatch[key] {
				result = ErrIdentityMismatch
			}
			continue
		}
		tried[key] = true
		confirmations, err := client.confirmShow(ctx, Item{RatingKey: key}, expected)
		if errors.Is(err, ErrIdentityMismatch) {
			result = ErrIdentityMismatch
		}
		if !errors.Is(err, ErrNotConfirmed) {
			return confirmations, err
		}
	}
	return nil, result
}

func (client *Client) confirmShow(ctx context.Context, show Item, expected ExpectedSeries) ([]Confirmation, error) {
	guid := matchingGUID(show, expected.ProviderGUIDs)
	if guid == "" && numeric(show.RatingKey) {
		detailed, detailErr := client.metadataItem(ctx, show.RatingKey)
		if detailErr != nil && !errors.Is(detailErr, ErrNotConfirmed) {
			return nil, detailErr
		}
		guid = matchingGUID(detailed, expected.ProviderGUIDs)
	}
	if !numeric(show.RatingKey) {
		return nil, ErrNotConfirmed
	}
	if guid == "" {
		// Plex has not identified this show at all (common for small Danish
		// titles). Then the exact paths below are the only identity evidence,
		// and they are sufficient: every expected path and episode must be in
		// this one show. A show Plex identified differently is still rejected.
		unidentifiedGUID, err := client.unidentifiedItemGUID(ctx, show.RatingKey)
		if err != nil {
			return nil, err
		}
		if unidentifiedGUID == "" {
			return nil, ErrIdentityMismatch
		}
		guid = unidentifiedGUID
	}
	leavesBody, err := client.get(ctx, "/library/metadata/"+show.RatingKey+"/allLeaves", nil)
	if err != nil {
		return nil, err
	}
	var leaves struct {
		Items []Item `xml:"Video"`
	}
	if err := xml.Unmarshal(leavesBody, &leaves); err != nil {
		return nil, err
	}
	available := make(map[string]map[EpisodeLeaf]string)
	availablePaths := make(map[string]string)
	for _, leaf := range leaves.Items {
		season, seasonErr := strconv.ParseUint(leaf.Season, 10, 16)
		episode, episodeErr := strconv.ParseUint(leaf.Episode, 10, 16)
		for _, media := range leaf.Media {
			for _, part := range media.Parts {
				if filepath.IsAbs(part.File) {
					path := filepath.Clean(part.File)
					availablePaths[path] = leaf.RatingKey
					if seasonErr == nil && episodeErr == nil && season <= 65535 && episode > 0 && episode <= 65535 {
						if available[path] == nil {
							available[path] = make(map[EpisodeLeaf]string)
						}
						available[path][EpisodeLeaf{Season: uint16(season), Episode: uint16(episode)}] = leaf.RatingKey
					}
				}
			}
		}
	}
	confirmations := make([]Confirmation, 0, len(expected.PlexVisiblePaths))
	for _, wanted := range expected.PlexVisiblePaths {
		clean := filepath.Clean(wanted)
		expectedForPath := expected.ExpectedEpisodes[clean]
		itemKey := availablePaths[clean]
		if itemKey == "" {
			return nil, ErrNotConfirmed
		}
		for _, wantedEpisode := range expectedForPath {
			candidate, exists := available[clean][wantedEpisode]
			if !exists {
				return nil, ErrNotConfirmed
			}
			itemKey = candidate
		}
		confirmations = append(confirmations, Confirmation{RatingKey: itemKey, Path: clean, ProviderGUID: guid, ConfirmedAt: time.Now().UTC()})
	}
	return confirmations, nil
}
