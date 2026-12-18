package stremio

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Library returns every media item with a cached, paged read of /api/v1/media.
// Library returns the whole library, indexed by IMDb id. Reading it takes
// seconds (thousands of titles, 200 per page), so only the very first read
// waits for it: after that an index older than the TTL is still answered at
// once while one background read replaces it.
func (mm *mediaManager) Library(ctx context.Context) (*libraryIndex, error) {
	mm.mu.Lock()
	library := mm.library
	if library != nil {
		if time.Since(mm.libraryAt) >= mm.ttl && !mm.refreshing {
			mm.refreshing = true
			go mm.refreshLibrary()
		}
		mm.mu.Unlock()
		return library, nil
	}
	mm.mu.Unlock()
	mm.loading.Lock()
	defer mm.loading.Unlock()
	mm.mu.Lock()
	library = mm.library
	mm.mu.Unlock()
	if library != nil {
		return library, nil
	}
	index, err := mm.readLibrary(ctx)
	if err != nil {
		return nil, err
	}
	mm.mu.Lock()
	mm.library, mm.libraryAt = index, time.Now()
	mm.mu.Unlock()
	return index, nil
}

// refreshLibrary replaces a stale index; on failure the last good one stays
// and the next request tries again.
func (mm *mediaManager) refreshLibrary() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	index, err := mm.readLibrary(ctx)
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.refreshing = false
	if err != nil {
		logf("library refresh: %v", err)
		return
	}
	mm.library, mm.libraryAt = index, time.Now()
}

func (mm *mediaManager) readLibrary(ctx context.Context) (*libraryIndex, error) {
	if mm.libraryBackend != nil {
		items, err := mm.libraryBackend.LoadLibrary(ctx)
		if err != nil {
			return nil, err
		}
		index := &libraryIndex{items: make([]mediaItem, 0, len(items)), byIMDb: make(map[string]mediaItem, len(items))}
		for _, raw := range items {
			item := mediaItemFromLibrary(raw)
			index.items = append(index.items, item)
			if imdb := item.identity("imdb"); imdb != "" {
				index.byIMDb[imdb] = item
			}
		}
		return index, nil
	}
	const pageSize, maxPages = 200, 100
	index := &libraryIndex{byIMDb: map[string]mediaItem{}}
	for page := 0; page < maxPages; page++ {
		var items []mediaItem
		path := "/api/v1/media?limit=" + strconv.Itoa(pageSize) + "&offset=" + strconv.Itoa(page*pageSize)
		if err := mm.do(ctx, http.MethodGet, path, nil, &items); err != nil {
			return nil, err
		}
		for _, item := range items {
			index.items = append(index.items, item)
			if imdb := item.identity("imdb"); imdb != "" {
				index.byIMDb[imdb] = item
			}
		}
		if len(items) < pageSize {
			break
		}
	}
	return index, nil
}

func (mm *mediaManager) InvalidateLibrary() {
	mm.mu.Lock()
	mm.library = nil
	mm.mu.Unlock()
}

// Lookup reads the exact verified identity instead of paging through the
// entire library on the playback critical path.
func (mm *mediaManager) Lookup(ctx context.Context, kind, imdb string) (mediaItem, bool, error) {
	if mm.libraryBackend != nil {
		raw, found, err := mm.libraryBackend.LookupByIMDb(ctx, kind, imdb)
		if err != nil || !found {
			return mediaItem{}, false, err
		}
		item := mediaItemFromLibrary(raw)
		if item.Kind == kind && item.identity("imdb") == imdb {
			return item, true, nil
		}
		return mediaItem{}, false, nil
	}
	var items []mediaItem
	err := mm.do(ctx, http.MethodGet, "/api/v1/media?kind="+url.QueryEscape(kind)+"&imdb_id="+url.QueryEscape(imdb)+"&limit=1&offset=0", nil, &items)
	for _, item := range items {
		if item.Kind == kind && item.identity("imdb") == imdb {
			return item, true, err
		}
	}
	return mediaItem{}, false, err
}
