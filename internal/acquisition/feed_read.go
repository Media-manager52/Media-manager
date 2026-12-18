package acquisition

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func (watcher *FeedWatcher) waitingTitles(ctx context.Context, now time.Time) (*feedTitles, error) {
	if watcher.titles != nil && now.Sub(watcher.titlesAt) < feedTitlesMaxAge {
		return watcher.titles, nil
	}
	waiting, err := watcher.Search.Store.ListFeedWorkflows(ctx)
	if err != nil {
		return nil, err
	}
	watcher.titles, watcher.titlesAt = newFeedTitles(waiting), now
	return watcher.titles, nil
}

// read asks one indexer for its newest uploads and returns the reader state
// to save together with the uploads that match a waiting title.
func (watcher *FeedWatcher) read(ctx context.Context, integration postgres.Integration, config indexerConfig, stream feedStream, streams int, state postgres.IndexerFeedState, titles *feedTitles) (postgres.IndexerFeedState, []postgres.FeedMatch) {
	service := watcher.Search
	budget := indexers.IndexerBudget(integration.Kind, config.MinimumIntervalMS, config.QueryLimit, config.GrabLimit, config.BudgetWindow)
	interval := feedStreamInterval(time.Duration(state.IntervalSeconds)*time.Second, budget, streams)
	failed := func(outcome string) (postgres.IndexerFeedState, []postgres.FeedMatch) {
		now := watcher.now()
		state.ConsecutiveFailures++
		retry := now.Add(feedFailureDelay(state.ConsecutiveFailures))
		state.LastReadAt, state.NextReadAt, state.LastOutcome, state.IntervalSeconds = &now, &retry, outcome, int(interval/time.Second)
		return state, nil
	}
	if err := service.Scheduler.Configure(integration.ID.String(), budget); err != nil {
		return failed("indexer_configuration_unavailable")
	}
	secret, err := service.ResolveSecret(integration.SecretRef)
	if err != nil {
		return failed("indexer_secret_unavailable")
	}
	client, err := newznab.New(newznab.Config{IndexerID: integration.ID.String(), BaseURL: config.BaseURL, APIKey: secret, AllowHTTP: config.AllowHTTP}, service.Scheduler, service.Transport)
	if err != nil {
		return failed("indexer_client_invalid")
	}
	request := newznab.SearchRequest{Mode: stream.Mode, Categories: stream.Categories, Limit: searchPageLimit(config), Extended: true}
	seen := watcher.seenFor(integration.ID, stream.Name)
	if seen.empty() {
		// After a restart: go on from the uploads the last read saw.
		for _, id := range state.RecentGUIDs {
			seen.add(id)
		}
	}
	firstRead := seen.empty()
	pages, err := readFeedPages(request, seen, func(next newznab.SearchRequest) (newznab.SearchPage, error) {
		return client.FeedPage(ctx, next)
	})
	if err != nil {
		var deferred interface{ RetryAt() time.Time }
		if errors.As(err, &deferred) {
			// Pacing, a cooldown or a used-up allowance: not a failure of the
			// list. Read when the indexer is free again.
			now := watcher.now()
			retry := deferred.RetryAt().UTC().Add(time.Second)
			if retry.Before(now.Add(feedTick)) {
				retry = now.Add(feedTick)
			}
			state.NextReadAt, state.LastOutcome, state.IntervalSeconds = &retry, "deferred", int(interval/time.Second)
			return state, nil
		}
		return failed(safeIndexerOutcomeCode(err))
	}
	now := watcher.now()
	interval = nextFeedStreamInterval(interval, pages.firstPageFresh, pages.firstPageSize, firstRead, budget, streams)
	if pages.gap {
		// Uploads may have been missed: read again as soon as allowed.
		interval = feedStreamInterval(feedMinInterval, budget, streams)
		slog.Warn("Newest-uploads watching: a read did not reach the uploads seen before; some may have been missed", "indexer", integration.Name, "stream", stream.Name, "uploads", pages.items)
	}
	next := now.Add(interval)
	state.LastReadAt, state.NextReadAt, state.LastOutcome, state.ConsecutiveFailures = &now, &next, "ok", 0
	state.IntervalSeconds, state.LastItemCount, state.LastNewCount = int(interval/time.Second), pages.items, len(pages.fresh)
	state.RecentGUIDs = seen.newest(feedSavedSeen)
	state.ReadsTotal++
	state.LastReadComplete = !pages.gap
	if pages.gap {
		state.GapReadsTotal++
	}
	return state, titles.match(pages.fresh, now)
}

// feedPages is what one read of an indexer's newest uploads returned.
type feedPages struct {
	// items counts every upload listed; fresh holds those not seen before.
	items int
	fresh []releases.Observation
	// firstPageFresh of the firstPageSize uploads on the first page were new.
	firstPageFresh, firstPageSize int
	// gap is true when the read stopped (page limit or a failed later page)
	// while its last page still held only new uploads: it never reached an
	// upload seen before, so some between this read and the last may have
	// been missed.
	gap bool
}

// readFeedPages reads the first page and, while a whole page holds nothing
// seen before, up to feedMaxPages pages: uploads between this read and the
// last one may then lie further down. The very first read has nothing to
// catch up with and stays at one page. A failed first page is the read's
// error; a failed later page keeps what was read, and the next read goes on
// from there. Uploads without a provider ID of their own are skipped: they
// cannot be recognised again.
func readFeedPages(request newznab.SearchRequest, seen *feedSeen, fetch func(newznab.SearchRequest) (newznab.SearchPage, error)) (feedPages, error) {
	var pages feedPages
	firstRead := seen.empty()
	for page := 0; ; page++ {
		if page == feedMaxPages {
			pages.gap = true
			break
		}
		result, err := fetch(request)
		if err != nil {
			if page == 0 {
				return pages, err
			}
			pages.gap = true
			break
		}
		pageFresh, identifiable := 0, 0
		for _, observation := range result.Observations {
			if observation.NativeGUID == "" || strings.HasPrefix(observation.NativeGUID, "weak:") {
				continue
			}
			identifiable++
			if seen.add(observation.NativeGUID) {
				pageFresh++
				pages.fresh = append(pages.fresh, observation)
			}
		}
		pages.items += len(result.Observations)
		if page == 0 {
			pages.firstPageFresh, pages.firstPageSize = pageFresh, len(result.Observations)
		}
		// Only uploads with their own ID say whether the page reached ones
		// seen before; skipped ones count as neither.
		if firstRead || identifiable == 0 || pageFresh < identifiable {
			break
		}
		request.Offset += len(result.Observations)
	}
	return pages, nil
}
