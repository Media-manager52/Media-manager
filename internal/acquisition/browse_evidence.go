package acquisition

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// Scope enrichment to exactly the configuration that produced the listing.
func detailProvider(i postgres.Integration) string {
	return fmt.Sprintf("%s/%x", i.ID, postgres.IntegrationFingerprint(i))
}

func hasProviderAudio(o releases.Observation) bool {
	return len(observedAudio(o.Facts)) != 0
}

func observedAudio(facts []releases.Fact) []string {
	for _, name := range []string{"audio_languages", "language"} {
		for _, f := range facts {
			if f.Name == name && f.State == releases.FactObserved && len(f.Values) > 0 {
				for _, value := range f.Values {
					switch strings.ToLower(strings.TrimSpace(value)) {
					case "", "und", "zxx", "mul", "unknown", "ukendt":
						continue
					default:
						return f.Values
					}
				}
			}
		}
	}
	return nil
}

// Add only missing language facts. Never copy a stale locator, title, size,
// provider identity, or a previous release's complete observation.
func withDetailLanguages(facts []releases.Fact, detail detailBrowseCache, now time.Time) []releases.Fact {
	if !now.Before(detail.until) {
		return facts
	}
	for _, f := range detail.observation.Facts {
		if f.State != releases.FactObserved || len(f.Values) == 0 {
			continue
		}
		current := releases.Observation{Facts: facts}
		if f.Name == "audio_languages" && !hasProviderAudio(current) || f.Name == "subtitle_languages" && !hasProviderSubtitles(current) {
			out := make([]releases.Fact, 0, len(facts)+1)
			for _, old := range facts {
				if old.Name != f.Name {
					out = append(out, old)
				}
			}
			f.Values = slices.Clone(f.Values)
			facts = append(out, f)
		}
	}
	return facts
}

// streamEvidence receives a private copy of the list. A background request
// can wait briefly for pending NFOs after the viewer's search has returned.
// Enrichment is re-applied on cache hits, before authoritative measurements.
func (s *BrowseService) streamEvidence(ctx context.Context, result BrowseResult, background bool) BrowseResult {
	type lookup struct {
		index  int
		key    string
		choice browseChoice
	}
	var lookups []lookup
	var pending []chan struct{}
	s.mu.Lock()
	for n, r := range result.Releases {
		c, ok := s.choices[r.ID]
		if !ok || c.observation.NativeGUID == "" {
			continue
		}
		k := detailProvider(c.integration) + "|" + c.observation.NativeGUID
		lookups = append(lookups, lookup{n, k, c})
		if wait := s.nfoFlights[k]; background && wait != nil {
			pending = append(pending, wait)
		}
	}
	s.mu.Unlock()
	if len(pending) > 0 {
		wait, cancel := context.WithTimeout(ctx, browseEnrichmentTimeout)
		for _, done := range pending {
			select {
			case <-done:
			case <-wait.Done():
			}
		}
		cancel()
	}
	now := time.Now()
	s.mu.Lock()
	for _, item := range lookups {
		r := &result.Releases[item.index]
		r.Facts = withDetailLanguages(r.Facts, s.detailCache[item.key], now)
	}
	s.mu.Unlock()
	for _, item := range lookups {
		r := &result.Releases[item.index]
		// Choice tokens change on a new search. The addon must wait for this
		// upload and part, even if another provider listed an identical name.
		r.UploadKey = fmt.Sprintf("%x", sha256.Sum256([]byte(item.key+"|"+measurementPart(item.choice.input))))
		source := downloadCacheKey(item.choice)
		r.Cached = s.NZBCache.Has(source)
		if r.Cached {
			r.cachedHash = s.NZBCache.knownHash(source)
		}
	}
	return s.withMeasurements(ctx, result)
}

// A supplementary query must leave the viewer's allowance intact.
func (s *BrowseService) detailBudget(ctx context.Context, i postgres.Integration, in BrowseInput, guid string) bool {
	// An exact measurement takes precedence over supplementary provider facts.
	// Avoid a provider call even when the ordinary search omitted its languages.
	key := postgres.StreamMeasurementKey{IntegrationID: i.ID, NativeGUID: guid, Part: measurementPart(in)}
	keys := []postgres.StreamMeasurementKey{key}
	known, err := s.Search.Store.StreamMeasurements(ctx, keys)
	if err != nil {
		return false
	}
	if measured, ok := known[key]; ok && (measured.Outcome == "measured" || time.Since(measured.MeasuredAt) < unreadableRetryAfter) {
		return false
	}
	if key.Part != "" {
		pack, err := s.Search.Store.StreamUploadMeasurements(ctx, keys)
		if err != nil || pack[key].Outcome == "measured" {
			return false
		}
	}
	budgets, err := s.Search.Store.StreamingBudgets(ctx, time.Now().UTC())
	if err != nil {
		return false
	}
	for _, budget := range budgets {
		if budget.ID == i.ID {
			q := budget.EffectiveBudget.Queries
			return !q.Blocked && (q.Limit == 0 || q.Remaining*4 > q.Limit) && !budget.EffectiveBudget.BackgroundQueries.Blocked
		}
	}
	return false
}
