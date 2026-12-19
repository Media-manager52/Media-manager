package acquisition

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

// backgroundNFO returns the cached NFO-enriched release, or the release as
// it is while one bounded background request fetches the NFO for the next
// open. A failed or empty answer is cached too, so a release costs at most
// one NFO request per cache period.
func (s *BrowseService) backgroundNFO(client *newznab.Client, providerID string, observation releases.Observation) releases.Observation {
	if hasProviderSubtitles(observation) && hasProviderAudio(observation) {
		return observation
	}
	key := providerID + "|" + observation.NativeGUID
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.detailCache[key]; ok && now.Before(cached.until) {
		// Callers infer title facts in place; never hand out the cached copy.
		observation.Facts = withDetailLanguages(observation.Facts, cached, now)
		return cloneObservation(observation)
	}
	if s.nfoFlights == nil {
		s.nfoFlights = map[string]chan struct{}{}
	}
	if s.nfoFlights[key] != nil || len(s.nfoFlights) >= maxBackgroundNFO {
		return observation
	}
	s.nfoFlights[key] = make(chan struct{})
	work := cloneObservation(observation)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), backgroundNFOTimeout)
		defer cancel()
		enriched, err := client.InspectNFO(ctx, work)
		// The provider's search request just used its pacing slot; wait for
		// the next one instead of giving up.
		for attempt := 0; attempt < 3 && waitPacing(ctx, err, backgroundNFOTimeout); attempt++ {
			enriched, err = client.InspectNFO(ctx, work)
		}
		var retry interface{ RetryAt() time.Time }
		s.mu.Lock()
		defer s.mu.Unlock()
		close(s.nfoFlights[key])
		delete(s.nfoFlights, key)
		switch {
		case err == nil:
			s.storeDetail(key, enriched, time.Now().Add(24*time.Hour))
		case errors.As(err, &retry):
			// No request was sent (pacing or budget): the next open tries again.
		default:
			s.storeDetail(key, work, time.Now().Add(time.Hour))
		}
	}()
	return observation
}

// cloneObservation copies the slices a caller may change in place.
func cloneObservation(o releases.Observation) releases.Observation {
	o.Fields = slices.Clone(o.Fields)
	o.Problems = slices.Clone(o.Problems)
	o.Facts = slices.Clone(o.Facts)
	for n := range o.Facts {
		o.Facts[n].Values = slices.Clone(o.Facts[n].Values)
		o.Facts[n].EvidenceAt = slices.Clone(o.Facts[n].EvidenceAt)
	}
	return o
}

// cloneObservations deep-copies each cached observation so concurrent callers
// inferring title facts in place cannot race on shared Fact slices.
func cloneObservations(observations []releases.Observation) []releases.Observation {
	if observations == nil {
		return nil
	}
	copied := make([]releases.Observation, len(observations))
	for i, o := range observations {
		copied[i] = cloneObservation(o)
	}
	return copied
}

// hasFreshDetail reports whether a release already has a live detail/NFO
// cache entry, so enrichment can skip it and choose another candidate.
func (s *BrowseService) hasFreshDetail(providerID, nativeGUID string, now time.Time) bool {
	key := providerID + "|" + nativeGUID
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, ok := s.detailCache[key]
	return ok && now.Before(cached.until)
}

// selectEnrichmentIndex chooses the best-ranked matching release that still
// lacks observed subtitle metadata and has no fresh cache entry. Enrichment
// remains bounded to one release per provider, but no longer stops at the
// first matching result just because it already has subtitles or is cached.
func (s *BrowseService) selectEnrichmentIndex(observations []releases.Observation, media catalog.MediaItem, in BrowseInput, providerID string, now time.Time) (int, bool) {
	return s.selectDetail(observations, media, in, providerID, now, nil)
}
func (s *BrowseService) selectDetail(observations []releases.Observation, media catalog.MediaItem, in BrowseInput, providerID string, now time.Time, audioClient *newznab.Client) (int, bool) {
	bestIndex, bestRank := -1, 0
	for index, observation := range observations {
		if releases.FullDiscRelease(observation.Title) {
			continue
		}
		inferred := releases.InferTitleFacts(cloneObservation(observation), now)
		if !browseMatches(inferred, media, in) {
			continue
		}
		if audioClient != nil {
			if hasProviderAudio(inferred) || !audioClient.AdvertisesNFO(observation) {
				continue
			}
		} else if hasProviderSubtitles(inferred) {
			continue
		}
		if s.hasFreshDetail(providerID, observation.NativeGUID, now) {
			continue
		}
		rank := browseRank(inferred.Facts)
		if audioClient != nil {
			rank = 0
			for _, f := range inferred.Facts {
				if f.Name == "audio_language_hints" {
					rank += 4
				}
				if f.Name == "resolution" && slices.Contains(f.Values, "1080p") {
					rank += 2
				}
			}
		}
		if bestIndex < 0 || rank > bestRank {
			bestIndex, bestRank = index, rank
		}
	}
	return bestIndex, bestIndex >= 0
}

// enrichObservation caches optional details/NFO lookups by provider release.
// The same release is otherwise inspected again for every episode that hits
// the provider's search result.
func (s *BrowseService) enrichObservation(ctx context.Context, client *newznab.Client, providerID string, observation releases.Observation) releases.Observation {
	if hasProviderSubtitles(observation) && hasProviderAudio(observation) {
		return observation
	}
	key := providerID + "|" + observation.NativeGUID
	now := time.Now()
	s.mu.Lock()
	cached, ok := s.detailCache[key]
	s.mu.Unlock()
	if ok && now.Before(cached.until) {
		observation.Facts = withDetailLanguages(observation.Facts, cached, now)
		return cloneObservation(observation)
	}
	enriched, err := client.InspectMedia(ctx, observation)
	if waitBrowsePacing(ctx, err) {
		enriched, err = client.InspectMedia(ctx, observation)
	}
	if err == nil {
		observation = enriched
	}
	if ctx.Err() == nil && !hasProviderSubtitles(observation) && client.AdvertisesNFO(observation) {
		enriched, err = client.InspectNFO(ctx, observation)
		if waitBrowsePacing(ctx, err) {
			enriched, err = client.InspectNFO(ctx, observation)
		}
		if err == nil {
			observation = enriched
		}
	}
	s.mu.Lock()
	s.storeDetail(key, observation, now.Add(24*time.Hour))
	s.mu.Unlock()
	return cloneObservation(observation)
}

// storeDetail caches one enriched release; the caller holds s.mu.
func (s *BrowseService) storeDetail(key string, observation releases.Observation, until time.Time) {
	now := time.Now()
	if s.detailCache == nil {
		s.detailCache = map[string]detailBrowseCache{}
	}
	if len(s.detailCache) >= 2000 {
		for oldKey, entry := range s.detailCache {
			if now.After(entry.until) {
				delete(s.detailCache, oldKey)
			}
		}
		if len(s.detailCache) >= 2000 {
			for oldKey := range s.detailCache {
				delete(s.detailCache, oldKey)
				break
			}
		}
	}
	s.detailCache[key] = detailBrowseCache{observation: cloneObservation(observation), until: until}
}

func hasProviderSubtitles(o releases.Observation) bool {
	for _, f := range o.Facts {
		if f.Name == "subtitle_languages" && f.State == releases.FactObserved && len(f.Values) > 0 {
			return true
		}
	}
	return false
}
func waitBrowsePacing(ctx context.Context, err error) bool {
	return waitPacing(ctx, err, 5*time.Second)
}

// waitPacing waits for a paced provider's next slot when err says when it
// comes and it comes within limit.
func waitPacing(ctx context.Context, err error, limit time.Duration) bool {
	if err == nil {
		return false
	}
	var retry interface{ RetryAt() time.Time }
	if !errors.As(err, &retry) {
		return false
	}
	delay := time.Until(retry.RetryAt()) + 50*time.Millisecond
	if delay < 0 {
		delay = 0
	}
	if delay > limit {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
