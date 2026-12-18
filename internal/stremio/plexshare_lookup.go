package stremio

import (
	"context"
	"net/url"
	"strings"
	"time"
)

func (p *plexShare) coolingDown() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.unavailableUntil)
}

func (p *plexShare) markUnavailable() {
	p.mu.Lock()
	p.unavailableUntil = time.Now().Add(shareUnavailableTTL)
	p.mu.Unlock()
}

// Find returns every copy (one per library) of the title with this IMDb ID.
// The Plex search result is only trusted after the item's own metadata shows
// the same IMDb ID.
func (p *plexShare) Find(ctx context.Context, kind, imdb string, meta func() (cinemetaMeta, error)) ([]plexItem, error) {
	cacheKey := kind + ":" + imdb
	p.mu.Lock()
	cached, ok := p.lookups[cacheKey]
	guid := p.plexGUID[cacheKey]
	p.mu.Unlock()
	if ok && (len(cached.keys) > 0 && time.Since(cached.at) < shareLookupTTL || len(cached.keys) == 0 && time.Since(cached.at) < shareMissTTL) {
		return cached.keys, nil
	}
	if guid == "" {
		found, err := p.matchGUID(ctx, kind, imdb, meta)
		if err != nil {
			p.markUnavailable()
			return nil, err
		}
		guid = found
	}
	copies := []plexItem{}
	if guid != "" {
		plexType := "1"
		if kind == "series" {
			plexType = "2"
		}
		var container struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/all?type="+plexType+"&guid="+url.QueryEscape(guid), &container); err != nil {
			p.markUnavailable()
			return nil, err
		}
		for _, item := range container.Metadata {
			if item.GUID == guid && len(copies) < shareMaxCopies {
				copies = append(copies, item)
			}
		}
	}
	p.mu.Lock()
	p.lookups[cacheKey] = shareLookup{keys: copies, at: time.Now()}
	p.mu.Unlock()
	return copies, nil
}

func (p *plexShare) matchGUID(ctx context.Context, kind, imdb string, meta func() (cinemetaMeta, error)) (string, error) {
	info, err := meta()
	if err != nil {
		return "", err
	}
	searchType := "movies"
	if kind == "series" {
		searchType = "tv"
	}
	var container struct {
		SearchResult []struct {
			Metadata plexItem `json:"Metadata"`
		} `json:"SearchResult"`
	}
	if err := p.get(ctx, "/library/search?query="+url.QueryEscape(info.Name)+"&searchTypes="+searchType+"&limit=50", &container); err != nil {
		return "", err
	}
	year := info.FirstYear()
	checked := map[string]bool{}
	for _, result := range container.SearchResult {
		item := result.Metadata
		if item.Type != plexKind(kind) || !strings.HasPrefix(item.GUID, "plex://") || checked[item.GUID] {
			continue
		}
		if year > 0 && item.Year > 0 && (item.Year < year-1 || item.Year > year+1) {
			continue
		}
		checked[item.GUID] = true
		if len(checked) > 4 {
			break
		}
		var detail struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(item.RatingKey), &detail); err != nil {
			return "", err
		}
		if len(detail.Metadata) == 1 && imdbOf(detail.Metadata[0]) == imdb {
			return item.GUID, nil
		}
	}
	return "", nil
}
