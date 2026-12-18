package plex

import (
	"context"
	"encoding/xml"
	"net/url"
	"path/filepath"
)

// ItemAtPath returns the one Plex item whose media part is exactly path in a
// library section, found by walking the section's folders by exact name.
func (client *Client) ItemAtPath(ctx context.Context, libraryKey, path string) (Item, error) {
	items, err := client.itemsAtPath(ctx, libraryKey, path)
	if err != nil {
		return Item{}, err
	}
	if len(items) != 1 {
		return Item{}, ErrNotConfirmed
	}
	return items[0], nil
}

const sectionPageSize = 500

// ItemsWithoutAudioLanguage lists the movies (or episodes) of a library
// section that have no audio track tagged with language, an ISO 639-2 code
// such as "dan", using Plex's audio-language filter. An untagged track does
// not count as the language. Items carry their media file paths.
func (client *Client) ItemsWithoutAudioLanguage(ctx context.Context, libraryKey string, episodes bool, language string) ([]Item, error) {
	if !numeric(libraryKey) || language == "" {
		return nil, ErrInvalidConfig
	}
	itemType := "1"
	if episodes {
		itemType = "4"
	}
	var all []Item
	for start := 0; ; start += sectionPageSize {
		query := url.Values{
			"type":           {itemType},
			"audioLanguage!": {language},
		}
		body, err := client.getPage(ctx, "/library/sections/"+libraryKey+"/all", query, start, sectionPageSize)
		if err != nil {
			return nil, err
		}
		var document struct {
			TotalSize int    `xml:"totalSize,attr"`
			Videos    []Item `xml:"Video"`
		}
		if err := xml.Unmarshal(body, &document); err != nil {
			return nil, err
		}
		all = append(all, document.Videos...)
		if len(document.Videos) < sectionPageSize || (document.TotalSize > 0 && len(all) >= document.TotalSize) {
			break
		}
	}
	return all, nil
}

// SectionTitles lists every movie or show of a library section with its
// provider GUIDs (imdb://, tmdb://, tvdb://).
func (client *Client) SectionTitles(ctx context.Context, libraryKey string) ([]Item, error) {
	if !numeric(libraryKey) {
		return nil, ErrInvalidConfig
	}
	var all []Item
	for start := 0; ; start += sectionPageSize {
		query := url.Values{
			"includeGuids": {"1"},
		}
		body, err := client.getPage(ctx, "/library/sections/"+libraryKey+"/all", query, start, sectionPageSize)
		if err != nil {
			return nil, err
		}
		var document struct {
			TotalSize   int    `xml:"totalSize,attr"`
			Videos      []Item `xml:"Video"`
			Directories []Item `xml:"Directory"`
		}
		if err := xml.Unmarshal(body, &document); err != nil {
			return nil, err
		}
		page := append(document.Videos, document.Directories...)
		all = append(all, page...)
		if len(page) < sectionPageSize || (document.TotalSize > 0 && len(all) >= document.TotalSize) {
			break
		}
	}
	return all, nil
}

// Metadata returns one library item (movie, show or episode) with its
// provider GUIDs.
func (client *Client) Metadata(ctx context.Context, ratingKey string) (Item, error) {
	return client.metadataItem(ctx, ratingKey)
}

func (client *Client) metadataItem(ctx context.Context, ratingKey string) (Item, error) {
	if !numeric(ratingKey) {
		return Item{}, ErrInvalidConfig
	}
	body, err := client.get(ctx, "/library/metadata/"+ratingKey, nil)
	if err != nil {
		return Item{}, err
	}
	var document struct {
		Videos      []Item `xml:"Video"`
		Directories []Item `xml:"Directory"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return Item{}, err
	}
	for _, item := range append(document.Videos, document.Directories...) {
		if item.RatingKey == ratingKey {
			return item, nil
		}
	}
	return Item{}, ErrNotConfirmed
}

func matchingPartPath(item Item, expectedPath string) string {
	for _, media := range item.Media {
		for _, part := range media.Parts {
			if filepath.Clean(part.File) == expectedPath {
				return part.File
			}
		}
	}
	return ""
}
