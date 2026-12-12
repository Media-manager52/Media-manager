package acquisition

import (
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

// Season searches are kept for a binge (seasonCacheTTL); see browseNewznab.

func seasonHasEpisode(observations []releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	for _, observation := range observations {
		if browseMatches(releases.InferTitleFacts(cloneObservation(observation), time.Now().UTC()), media, in) {
			return true
		}
	}
	return false
}

func (s *BrowseService) storeSeasonCache(key string, observations []releases.Observation, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seasonCache == nil {
		s.seasonCache = map[string]seasonBrowseCache{}
	}
	if len(s.seasonCache) >= 200 {
		for oldKey, entry := range s.seasonCache {
			if now.After(entry.until) {
				delete(s.seasonCache, oldKey)
			}
		}
		if len(s.seasonCache) >= 200 {
			for oldKey := range s.seasonCache {
				delete(s.seasonCache, oldKey)
				break
			}
		}
	}
	s.seasonCache[key] = seasonBrowseCache{observations: cloneObservations(observations), until: now.Add(seasonCacheTTL)}
}

func (s *BrowseService) mergeSeasonCache(key string, observations []releases.Observation, now time.Time) {
	s.mu.Lock()
	entry := s.seasonCache[key]
	if entry.until.IsZero() || now.After(entry.until) {
		entry = seasonBrowseCache{until: now.Add(seasonCacheTTL)}
	}
	merged := cloneObservations(entry.observations)
	seen := map[string]bool{}
	for _, observation := range merged {
		seen[observation.NativeGUID] = true
	}
	for _, observation := range observations {
		if !seen[observation.NativeGUID] {
			seen[observation.NativeGUID] = true
			merged = append(merged, cloneObservation(observation))
		}
	}
	entry.observations = merged
	s.seasonCache[key] = entry
	s.mu.Unlock()
}
