package stremio

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (p *plexShare) Sections(ctx context.Context) ([]plexSection, error) {
	p.mu.Lock()
	if p.sections != nil && time.Since(p.sectAt) < shareSectionsTTL {
		defer p.mu.Unlock()
		return p.sections, nil
	}
	p.mu.Unlock()
	var container struct {
		Directory []plexSection `json:"Directory"`
	}
	if err := p.get(ctx, "/library/sections", &container); err != nil {
		return nil, err
	}
	sections := []plexSection{}
	for _, section := range container.Directory {
		if section.Type == "movie" || section.Type == "show" {
			sections = append(sections, section)
		}
	}
	sort.SliceStable(sections, func(i, j int) bool {
		a, _ := strconv.Atoi(sections[i].Key)
		b, _ := strconv.Atoi(sections[j].Key)
		return a < b
	})
	p.mu.Lock()
	p.sections, p.sectAt = sections, time.Now()
	p.mu.Unlock()
	return sections, nil
}

// sectionsFor returns the libraries of one Stremio type; the default library
// is the lowest-numbered one (normally "Movies" / "TV Shows").
func (p *plexShare) sectionsFor(ctx context.Context, kind string) ([]plexSection, error) {
	all, err := p.Sections(ctx)
	if err != nil {
		return nil, err
	}
	result := []plexSection{}
	for _, section := range all {
		if section.Type == plexKind(kind) {
			result = append(result, section)
		}
	}
	return result, nil
}

func imdbOf(item plexItem) string {
	for _, guid := range item.Guids {
		if id, ok := strings.CutPrefix(guid.ID, "imdb://"); ok && imdbPattern.MatchString(id) {
			return id
		}
	}
	return ""
}

func (p *plexShare) metaPreview(kind string, item plexItem) map[string]any {
	imdb := imdbOf(item)
	meta := map[string]any{"id": imdb, "type": kind, "name": item.Title, "poster": "https://images.metahub.space/poster/medium/" + imdb + "/img"}
	if item.Year > 0 {
		meta["releaseInfo"] = strconv.Itoa(item.Year)
	}
	if item.Summary != "" {
		meta["description"] = item.Summary
	}
	return meta
}

func (p *plexShare) rememberGUID(kind string, item plexItem) {
	if imdb := imdbOf(item); imdb != "" && strings.HasPrefix(item.GUID, "plex://") {
		p.mu.Lock()
		p.plexGUID[kind+":"+imdb] = item.GUID
		p.mu.Unlock()
	}
}

// Catalog lists one library newest first. Items without an IMDb ID cannot be
// opened by Stremio and are left out; skip counts returned items, so the
// ordered list is built from the start and cached.
func (p *plexShare) Catalog(ctx context.Context, kind, library string, skip int) ([]map[string]any, error) {
	sections, err := p.sectionsFor(ctx, kind)
	if err != nil || len(sections) == 0 {
		return []map[string]any{}, err
	}
	section := sections[0]
	for _, candidate := range sections {
		if library != "" && candidate.Title == library {
			section = candidate
		}
	}
	skip = max(skip, 0)
	if skip > shareMaxSkip {
		return []map[string]any{}, nil
	}
	p.mu.Lock()
	list := p.lists[section.Key]
	if time.Since(list.at) > shareListTTL {
		list = shareList{at: time.Now()}
	}
	p.mu.Unlock()
	for len(list.items) < skip+catalogPageSize && !list.done {
		var container struct {
			Size      int        `json:"size"`
			TotalSize int        `json:"totalSize"`
			Metadata  []plexItem `json:"Metadata"`
		}
		query := fmt.Sprintf("/library/sections/%s/all?sort=addedAt:desc&includeGuids=1&X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", url.PathEscape(section.Key), list.next, shareScanPage)
		if err := p.get(ctx, query, &container); err != nil {
			return nil, err
		}
		for _, item := range container.Metadata {
			if imdbOf(item) == "" {
				continue
			}
			p.rememberGUID(kind, item)
			list.items = append(list.items, p.metaPreview(kind, item))
		}
		list.next += len(container.Metadata)
		list.done = len(container.Metadata) < shareScanPage || (container.TotalSize > 0 && list.next >= container.TotalSize)
	}
	p.mu.Lock()
	p.lists[section.Key] = list
	p.mu.Unlock()
	end := min(skip+catalogPageSize, len(list.items))
	if skip >= end {
		return []map[string]any{}, nil
	}
	return list.items[skip:end], nil
}

// Search looks for a title in every library of one type and merges copies.
func (p *plexShare) Search(ctx context.Context, kind, query string) ([]map[string]any, error) {
	sections, err := p.sectionsFor(ctx, kind)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	result := []map[string]any{}
	for _, section := range sections {
		var container struct {
			Metadata []plexItem `json:"Metadata"`
		}
		path := fmt.Sprintf("/library/sections/%s/all?title=%s&includeGuids=1&X-Plex-Container-Start=0&X-Plex-Container-Size=50", url.PathEscape(section.Key), url.QueryEscape(query))
		if err := p.get(ctx, path, &container); err != nil {
			return nil, err
		}
		for _, item := range container.Metadata {
			imdb := imdbOf(item)
			if imdb == "" || seen[imdb] {
				continue
			}
			seen[imdb] = true
			p.rememberGUID(kind, item)
			result = append(result, p.metaPreview(kind, item))
		}
	}
	return result, nil
}
