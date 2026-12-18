package plex

import (
	"context"
	"encoding/xml"
	"errors"
	"net/url"
	"path/filepath"
	"time"
)

func (client *Client) Confirm(ctx context.Context, expected Expected) (Confirmation, error) {
	if !numeric(expected.LibraryKey) || !filepath.IsAbs(expected.PlexVisiblePath) || len(expected.ProviderGUIDs) == 0 {
		return Confirmation{}, ErrInvalidConfig
	}
	body, err := client.get(ctx, "/library/sections/"+expected.LibraryKey+"/all", url.Values{"title": []string{expected.Title}})
	if err != nil {
		return Confirmation{}, err
	}
	var document struct {
		Items []Item `xml:"Video"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return Confirmation{}, err
	}
	confirmation, titleErr := client.confirmMovieItems(ctx, document.Items, expected)
	if !errors.Is(titleErr, ErrNotConfirmed) {
		return confirmation, titleErr
	}
	// The title filter only narrows the listing. Plex matches it against its
	// own (possibly localized) metadata title, so a correctly published file
	// can be invisible to it. Look the exact path up through the section's
	// folder tree instead; path and provider identity remain the only proof.
	items, err := client.itemsAtPath(ctx, expected.LibraryKey, expected.PlexVisiblePath)
	if err != nil {
		return Confirmation{}, err
	}
	confirmation, err = client.confirmMovieItems(ctx, items, expected)
	if errors.Is(titleErr, ErrIdentityMismatch) && errors.Is(err, ErrNotConfirmed) {
		return Confirmation{}, ErrIdentityMismatch
	}
	return confirmation, err
}

func (client *Client) confirmMovieItems(ctx context.Context, items []Item, expected Expected) (Confirmation, error) {
	expectedPath := filepath.Clean(expected.PlexVisiblePath)
	pathMatched := false
	for _, item := range items {
		matchedPath := matchingPartPath(item, expectedPath)
		if matchedPath == "" {
			continue
		}
		pathMatched = true
		guid := matchingGUID(item, expected.ProviderGUIDs)
		if guid == "" && numeric(item.RatingKey) {
			detailed, detailErr := client.metadataItem(ctx, item.RatingKey)
			if detailErr != nil && !errors.Is(detailErr, ErrNotConfirmed) {
				return Confirmation{}, detailErr
			}
			guid = matchingGUID(detailed, expected.ProviderGUIDs)
		}
		if guid == "" && numeric(item.RatingKey) {
			// See confirmShow: an item Plex never identified is proven by its
			// exact path alone; a differently identified one is not.
			unidentifiedGUID, err := client.unidentifiedItemGUID(ctx, item.RatingKey)
			if err != nil {
				return Confirmation{}, err
			}
			guid = unidentifiedGUID
		}
		if guid != "" {
			return Confirmation{RatingKey: item.RatingKey, Path: matchedPath, ProviderGUID: guid, ConfirmedAt: time.Now().UTC()}, nil
		}
	}
	if pathMatched {
		return Confirmation{}, ErrIdentityMismatch
	}
	return Confirmation{}, ErrNotConfirmed
}
