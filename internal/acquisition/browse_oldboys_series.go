package acquisition

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/oldboys"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// oldBoysSeries runs in the existing bounded provider worker. Slow replies
// populate the provider cache after the viewer deadline. Keep the old four
// title pages as a last resort for nonstandard spellings such as S1.E2.
func (s *BrowseService) oldBoysSeries(ctx context.Context, client *oldboys.Client, i postgres.Integration, media catalog.MediaItem, in BrowseInput, n packs.EpisodeNumbering) ([]releases.Observation, error) {
	names := searchTitles(postgres.SearchContext{Media: media})
	if len(names) == 0 {
		return nil, nil
	}
	title := names[0]
	season := fmt.Sprintf(" S%02d", in.Season)
	var hits []releases.Observation
	counts := map[string]int{}
	var steps []string
	cached := 0
	defer func() {
		slog.Info("OldBoys series search", "season", in.Season, "episode", in.Episode, "steps", steps, "cached_or_shared", cached, "matched", len(hits), "filtered", counts)
	}()
	// OldBoys matches all words. Narrowing a complete, short page under
	// the same name cannot uncover a hidden episode. Use the raw row count
	// because the adapter may have excluded some rows before we see them.
	query := func(step, name string, page int) (bool, error) {
		result, hit, err := s.oldBoysSeriesPage(ctx, client, i, oldboys.SearchRequest{Name: name, Category: oldboys.SeriesCategory, Page: page})
		if err != nil {
			return false, err
		}
		steps = append(steps, fmt.Sprintf("%s/%d=%d", step, page, len(result.observations)))
		if hit {
			cached++
		}
		for _, o := range result.observations {
			reason := oldBoysSeriesVerdict(o, media, in, n)
			if reason != "match" {
				counts[reason]++
				continue
			}
			hits = append(hits, cloneObservation(o))
		}
		return result.partial, nil
	}
	full, err := query("title", title, 1)
	if err != nil || len(hits) > 0 {
		return hits, err
	}
	if full {
		more, err := query("season", title+season, 1)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
		if more {
			if _, err = query("episode", fmt.Sprintf("%s%sE%02d", title, season, in.Episode), 1); err != nil || len(hits) > 0 {
				return hits, err
			}
		}
	}
	// Try one other catalogued name. Unknown translations supplied by a
	// viewer must never replace a saved identity.
	if len(names) > 1 {
		if _, err = query("alias", names[1]+season, 1); err != nil || len(hits) > 0 {
			return hits, err
		}
	}
	if full && n.Year > 0 && n.Season == in.Season && n.Episodes[in.Episode] {
		more, err := query("year", fmt.Sprintf("%s %d", title, n.Year), 1)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
		if more {
			for date, episode := range n.Dates {
				if episode == in.Episode {
					if _, err = query("date", title+" "+strings.ReplaceAll(date, "-", " "), 1); err != nil || len(hits) > 0 {
						return hits, err
					}
					break
				}
			}
		}
	}
	for page := 2; full && page <= oldboys.MaxPage; page++ {
		full, err = query("title", title, page)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}
	return hits, nil
}

// Share the unfiltered answer across episodes and simultaneous viewers.
// A seasonal response never replaces the series-wide page, and a change of
// provider settings cannot reuse an answer from the previous configuration.
func (s *BrowseService) oldBoysSeriesPage(ctx context.Context, client *oldboys.Client, i postgres.Integration, req oldboys.SearchRequest) (oldBoysBrowseCache, bool, error) {
	key := fmt.Sprintf("series|%s|%x|%d|%s", i.ID, postgres.IntegrationFingerprint(i), req.Page, req.Name)
	lookup := func() (oldBoysBrowseCache, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		page, ok := s.oldBoysCache[key]
		return page, ok && time.Now().Before(page.until)
	}
	if page, ok := lookup(); ok {
		return page, true, nil
	}
	ch := s.flights.DoChan(key, func() (any, error) {
		if page, ok := lookup(); ok {
			return page, nil
		}
		rows, total, err := client.ProbeSearch(ctx, req, indexers.WorkloadBrowse, nil)
		if err != nil {
			return nil, err
		}
		full := total >= oldboys.PageSize
		ttl := oldBoysBrowseCacheTTL
		if total == 0 {
			ttl = providerAnswerTTL
		}
		s.storeOldBoysBrowse(key, rows, full, ttl)
		return oldBoysBrowseCache{observations: rows, partial: full}, nil
	})
	select {
	case <-ctx.Done():
		return oldBoysBrowseCache{}, false, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return oldBoysBrowseCache{}, false, result.Err
		}
		return result.Val.(oldBoysBrowseCache), result.Shared, nil
	}
}
