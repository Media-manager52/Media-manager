package acquisition

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
)

func TestCachedBrowseKeepsAvailableCrossPostWhenOtherIndexerExhausts(t *testing.T) {
	cached := BrowseResult{
		Releases:  []BrowseRelease{{ID: "blocked", Title: "Same.Release", Indexer: "Exhausted"}, {ID: "ready", Title: "Same.Release", Indexer: "Available"}},
		Providers: []BrowseProvider{{Name: "Exhausted", State: "complete"}, {Name: "Available", State: "complete"}},
	}
	filtered := filterBrowseGrabBudgets(cached, map[string]postgres.IndexerAllowance{"Exhausted": {Blocked: true}, "Available": {Remaining: 10}}, nil)
	if len(filtered.Releases) != 1 || filtered.Releases[0].ID != "ready" || filtered.Providers[0].State != "budget_exhausted" {
		t.Fatalf("unusable cross-post exposed: %+v", filtered)
	}
	if len(cached.Releases) != 2 || cached.Providers[0].State != "complete" {
		t.Fatal("budget filtering mutated shared search cache")
	}
	if got := filterBrowseGrabBudgets(cached, nil, nil); len(got.Releases) != 2 {
		t.Fatal("sources were lost after the allowance became available")
	}
	// A release whose NZB is cached needs no grab: an exhausted indexer does
	// not hide it (an upload already prepared or measured stays listed).
	cachedNZB := func(id string) bool { return id == "blocked" }
	kept := filterBrowseGrabBudgets(cached, map[string]postgres.IndexerAllowance{"Exhausted": {Limit: 300, Used: 300, Blocked: true}}, cachedNZB)
	if len(kept.Releases) != 2 || kept.Providers[0].State != "budget_exhausted" {
		t.Fatalf("a cached release of an exhausted indexer was hidden: %+v", kept)
	}
	// A provider still loading stays deferred.
	loading := BrowseResult{Providers: []BrowseProvider{{Name: "Exhausted", State: "deferred"}}}
	if got := filterBrowseGrabBudgets(loading, map[string]postgres.IndexerAllowance{"Exhausted": {Limit: 300, Blocked: true}}, nil); got.Providers[0].State != "deferred" {
		t.Fatalf("a loading provider became %q", got.Providers[0].State)
	}
	// A disabled indexer (blocked without a limit) is never kept.
	if disabled := filterBrowseGrabBudgets(cached, map[string]postgres.IndexerAllowance{"Exhausted": {Blocked: true}}, cachedNZB); len(disabled.Releases) != 1 {
		t.Fatalf("a disabled indexer's release was kept: %+v", disabled.Releases)
	}
}

func TestViewerRetrievalWaitsForPacingWithoutRepeatingFailedGrabs(t *testing.T) {
	calls := 0
	got, err := retryBrowseRetrieval(context.Background(), func() (newznab.NZBPackage, error) {
		calls++
		if calls == 1 {
			return newznab.NZBPackage{}, indexers.CooldownError{Until: time.Now()}
		}
		return newznab.NZBPackage{Body: []byte("nzb")}, nil
	})
	if err != nil || calls != 2 || string(got.Body) != "nzb" {
		t.Fatalf("viewer did not obtain the next permitted slot: calls=%d err=%v", calls, err)
	}
	for _, failure := range []error{errors.New("provider failed"), indexers.RequestBudgetError{Until: time.Now().Add(time.Hour)}, indexers.CooldownError{Until: time.Now().Add(time.Hour)}} {
		calls = 0
		_, err := retryBrowseRetrieval(context.Background(), func() (newznab.NZBPackage, error) {
			calls++
			return newznab.NZBPackage{}, failure
		})
		if calls != 1 || err != failure {
			t.Fatalf("failed grab or long deferral was retried: calls=%d err=%v", calls, err)
		}
	}
}
