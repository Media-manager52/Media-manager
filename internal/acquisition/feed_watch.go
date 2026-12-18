package acquisition

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

// Newest-uploads watching.
//
// Searching asks every indexer about one title at a time, so a title that is
// still missing is asked about again and again. The newest-uploads list turns
// that around: one request per indexer shows everything uploaded since the
// last read, and that list is compared with every waiting title at once.
//
// The list is only a signal. A new upload that passes a waiting title's
// title, identity and season/episode checks brings that title's own, already
// scheduled search forward. That search asks the indexers as always and
// applies every language, quality and identity rule unchanged; nothing is
// selected or downloaded from the list itself.
//
// A title whose round of attempts is used up has no scheduled search. For it
// a match brings the paced discovery forward and, with OpenRounds, opens the
// next round once that discovery holds a newly observed eligible release: the
// owner's "start next round" under the same guards, at most once a day per
// title. The round's own search then selects under the unchanged rules. With
// OpenRounds the watcher also opens that round when the title's own scheduled
// rescan found such a release, under the same guards and the same daily limit.
const (
	feedTick = time.Minute
	// One indexer is read at most every feedMinInterval and at least every
	// feedMaxInterval; in between the interval follows how much of a page is
	// new since the last read.
	feedMinInterval   = 5 * time.Minute
	feedStartInterval = 10 * time.Minute
	feedMaxInterval   = 20 * time.Minute
	// feedMaxPages bounds one read. Further pages are only asked for while a
	// whole page holds nothing seen before, so uploads may lie further down;
	// a read that still sees nothing known after feedMaxPages counts as a
	// gap. Most reads take one page; feedBudgetPages is what the interval
	// floor counts per read.
	feedMaxPages    = 10
	feedBudgetPages = 3
	// feedBudgetShare is the part of an indexer's query allowance the reads
	// may use, counting every page of every read: one tenth.
	feedBudgetShare = 10
	// A failed read is retried after feedFailureBackoff, doubling up to
	// feedFailureCap, so a provider that cannot list its newest uploads costs
	// next to nothing and never keeps the indexer in cooldown for searches.
	feedFailureBackoff = time.Hour
	feedFailureCap     = 24 * time.Hour
	// feedQuiet is the least time between two searches of one title that the
	// list brings forward; feedAdvanceLimit bounds how many titles one tick
	// brings forward.
	feedQuiet        = 30 * time.Minute
	feedAdvanceLimit = 10
	// feedTitlesMaxAge is how long the list of waiting titles is reused.
	feedTitlesMaxAge = 3 * time.Minute
	// feedSeenLimit bounds the remembered upload IDs per indexer;
	// feedSavedSeen of them (the newest) are saved with the reader's state.
	feedSeenLimit = 5000
	feedSavedSeen = 1000
)

// feedCategories are the standard Newznab root categories for movies and TV,
// used when the indexer has no categories of its own configured.
var feedCategories = []int{2000, 5000}

// FeedWatcher reads the newest uploads of every enabled, commissioned Newznab
// indexer and brings the search of matching waiting titles forward.
type FeedWatcher struct {
	Search *SearchService
	Now    func() time.Time
	// OpenRounds lets a match open the next round of attempts for a title
	// whose round is used up, where the owner's own "start next round" would
	// be accepted and at most once a day per title. Without it a new round
	// stays the owner's action.
	OpenRounds bool
	// Streams decides which indexers are read as separate movie and series
	// requests; nil means newznab.FeedStreams. Tests set it.
	Streams FeedStreamDecision

	// seen is kept per indexer and stream (feedSeenKey).
	seen     map[string]*feedSeen
	titles   *feedTitles
	titlesAt time.Time
}

// Run reads until ctx ends. Every failure is logged and retried on a later
// tick; the watcher never stops the worker.
func (watcher *FeedWatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(feedTick)
	defer ticker.Stop()
	for {
		if err := watcher.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("Newest-uploads watching: a pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (watcher *FeedWatcher) now() time.Time {
	if watcher.Now != nil {
		return watcher.Now().UTC()
	}
	return time.Now().UTC()
}

// RunOnce reads every indexer that is due and then brings matched searches
// forward.
func (watcher *FeedWatcher) RunOnce(ctx context.Context) error {
	store := watcher.Search.Store
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return err
	}
	states, err := store.IndexerFeedStates(ctx)
	if err != nil {
		return err
	}
	streamStates, err := store.IndexerFeedStreamStates(ctx)
	if err != nil {
		return err
	}
	for _, integration := range integrations {
		var config indexerConfig
		if integration.Kind != "newznab" || !integration.Enabled || json.Unmarshal(integration.Config, &config) != nil || !config.ModeVerified {
			continue
		}
		// Each stream has its own progress and is due on its own; all of them
		// share the indexer's pacing and query allowance.
		streams := feedStreamsFor(config, watcher.Streams)
		for _, stream := range streams {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			state, known := states[integration.ID], true
			if stream.Name != "" {
				state, known = streamStates[postgres.FeedStreamKey{IndexerInstanceID: integration.ID, Stream: stream.Name}]
			}
			state.IndexerInstanceID, state.Stream = integration.ID, stream.Name
			now := watcher.now()
			if state.NextReadAt != nil && state.NextReadAt.After(now) {
				continue
			}
			if !known && watcher.seenFor(integration.ID, stream.Name).empty() {
				// A stream that was never read goes on from the uploads the
				// indexer's single request saw last, so the change of request
				// does not make a page of known uploads look new.
				state.RecentGUIDs = states[integration.ID].RecentGUIDs
			}
			titles, err := watcher.waitingTitles(ctx, now)
			if err != nil {
				return err
			}
			next, matches := watcher.read(ctx, integration, config, stream, len(streams), state, titles)
			inserted, err := store.RecordIndexerFeedRead(ctx, next, matches, watcher.now())
			if err != nil {
				// The matches were not saved: forget what this read saw, so the
				// next read compares the same uploads again.
				delete(watcher.seen, feedSeenKey(integration.ID, stream.Name))
				return err
			}
			if inserted > 0 {
				slog.Info("Newest-uploads watching: new uploads match waiting titles", "indexer", integration.Name, "stream", stream.Name, "matches", inserted)
			}
		}
	}
	result, err := store.AdvanceFeedMatches(ctx, watcher.now(), feedQuiet, feedAdvanceLimit, watcher.OpenRounds)
	if err != nil {
		return err
	}
	if result.SearchAdvanced+result.DiscoveryAdvanced > 0 {
		slog.Info("Newest-uploads watching: searches brought forward", "searches", result.SearchAdvanced, "discoveries", result.DiscoveryAdvanced)
	}
	if result.RoundsOpened > 0 {
		slog.Info("Newest-uploads watching: new rounds opened for titles with a new eligible release", "rounds", result.RoundsOpened)
	}
	if !watcher.OpenRounds {
		return nil
	}
	rescan, err := store.OpenRescanFoundRounds(ctx, watcher.now(), feedAdvanceLimit)
	if err != nil {
		return err
	}
	if rescan.RoundsOpened > 0 {
		slog.Info("Automatic rounds: new rounds opened for titles whose rescan found a new eligible release", "rounds", rescan.RoundsOpened)
	}
	return nil
}
