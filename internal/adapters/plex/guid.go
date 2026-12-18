package plex

import (
	"context"
	"encoding/xml"
	"net/url"
	"strconv"
	"strings"
)

// unidentifiedItemGUID returns the item's own Plex GUID (plex://, local://)
// when Plex lists no external provider identity for it at all, and "" when it
// has one. External IDs are requested explicitly so an omitted list is never
// mistaken for an unidentified item.
func (client *Client) unidentifiedItemGUID(ctx context.Context, ratingKey string) (string, error) {
	if !numeric(ratingKey) {
		return "", ErrNotConfirmed
	}
	body, err := client.get(ctx, "/library/metadata/"+ratingKey, url.Values{"includeGuids": []string{"1"}})
	if err != nil {
		return "", err
	}
	var document struct {
		Videos      []Item `xml:"Video"`
		Directories []Item `xml:"Directory"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return "", err
	}
	for _, item := range append(document.Videos, document.Directories...) {
		if item.RatingKey != ratingKey {
			continue
		}
		for _, guid := range append(item.GUIDs, GUID{ID: item.GUID}) {
			id := strings.ToLower(strings.TrimSpace(guid.ID))
			if strings.HasPrefix(id, "imdb://") || strings.HasPrefix(id, "tmdb://") || strings.HasPrefix(id, "tvdb://") || strings.Contains(id, "agents.") {
				return "", nil
			}
		}
		if own := strings.TrimSpace(item.GUID); own != "" {
			return own, nil
		}
		return "plex-item://" + ratingKey, nil
	}
	return "", ErrNotConfirmed
}

func matchingGUID(item Item, expected []string) string {
	available := append([]GUID{{ID: item.GUID}}, item.GUIDs...)
	for _, wanted := range expected {
		for _, current := range available {
			if strings.EqualFold(strings.TrimSpace(wanted), strings.TrimSpace(current.ID)) {
				return current.ID
			}
		}
	}
	return ""
}

func numeric(value string) bool {
	number, err := strconv.ParseInt(value, 10, 64)
	return err == nil && number > 0
}
