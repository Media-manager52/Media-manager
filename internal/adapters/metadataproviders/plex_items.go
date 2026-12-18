package metadataproviders

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// item reads one title, season or episode by its Plex rating key, cached.
func (source *PlexDiscovery) item(ctx context.Context, ratingKey string) (plexItem, error) {
	if ratingKey == "" || strings.ContainsAny(ratingKey, "/?#") {
		return plexItem{}, ErrIdentityUnavailable
	}
	source.mutex.Lock()
	cached, ok := source.items[ratingKey]
	source.mutex.Unlock()
	if ok && time.Since(cached.storedAt) < plexItemCacheTTL {
		return cached.item, nil
	}
	var payload plexContainer
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/"+url.PathEscape(ratingKey), nil, &payload); err != nil {
		return plexItem{}, err
	}
	if len(payload.MediaContainer.Metadata) == 0 {
		return plexItem{}, ErrIdentityUnavailable
	}
	item := payload.MediaContainer.Metadata[0]
	source.mutex.Lock()
	if source.items == nil || len(source.items) >= plexItemCacheMax {
		source.items = map[string]plexCachedItem{}
	}
	source.items[ratingKey] = plexCachedItem{item: item, storedAt: time.Now()}
	source.mutex.Unlock()
	return item, nil
}

func (source *PlexDiscovery) children(ctx context.Context, ratingKey string) ([]plexItem, error) {
	if ratingKey == "" || strings.ContainsAny(ratingKey, "/?#") {
		return nil, ErrIdentityUnavailable
	}
	var payload plexContainer
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/"+url.PathEscape(ratingKey)+"/children", nil, &payload); err != nil {
		return nil, err
	}
	return payload.MediaContainer.Metadata, nil
}

// guid returns the value of a namespace ("tmdb", "imdb", "tvdb") in Plex's
// external ids, or "".
func (item plexItem) guid(namespace string) string {
	prefix := namespace + "://"
	for _, guid := range item.GUIDs {
		if strings.HasPrefix(guid.ID, prefix) {
			return strings.TrimPrefix(guid.ID, prefix)
		}
	}
	return ""
}

func (item plexItem) tmdbID() int64 {
	id, err := strconv.ParseInt(item.guid("tmdb"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// tmdbImagePath turns a TMDB image URL into the path TMDB and Seerr return;
// other image hosts are not shown, so they are dropped.
func tmdbImagePath(value string) string {
	if !strings.HasPrefix(value, tmdbImagePrefix+"/") {
		return ""
	}
	return strings.TrimPrefix(value, tmdbImagePrefix)
}

// displayTitle is the title without the year Plex adds to tell same-named
// titles apart ("Seaside Hotel (2013)"): TMDB's title has no year, and the
// title is used to search for releases.
func (item plexItem) displayTitle() string {
	title := strings.TrimSpace(item.Title)
	years := []string{}
	if item.Year > 0 {
		years = append(years, strconv.Itoa(item.Year))
	}
	if len(item.OriginallyAvailableAt) >= 4 {
		years = append(years, item.OriginallyAvailableAt[:4])
	}
	for _, year := range years {
		if trimmed := strings.TrimSuffix(title, " ("+year+")"); trimmed != title && strings.TrimSpace(trimmed) != "" {
			return strings.TrimSpace(trimmed)
		}
	}
	return title
}

func plexMediaType(item plexItem) string {
	switch item.Type {
	case "movie":
		return "movie"
	case "show":
		return "tv"
	}
	return ""
}
