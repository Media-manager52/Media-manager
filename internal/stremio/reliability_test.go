package stremio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReliabilityRankForNormalizesGroupAndIgnoresEmpty(t *testing.T) {
	ranks := map[string]int{"goodgroup": 1, "badgroup": -1, "dl": -1, "ray": -1}
	if got := reliabilityRankFor(ranks, "Film.2020.1080p.WEB-DL-Good Group!"); got != 1 {
		t.Fatalf("good group rank = %d, want 1", got)
	}
	if got := reliabilityRankFor(ranks, "Film.2020.1080p.WEB-DL-BadGroup"); got != -1 {
		t.Fatalf("bad group rank = %d, want -1", got)
	}
	if got := reliabilityRankFor(ranks, "Film.2020.1080p.WEB-DL"); got != 0 {
		t.Fatalf("WEB-DL suffix rank = %d, want 0", got)
	}
	if got := reliabilityRankFor(ranks, "Film.2020.1080p.Blu-Ray"); got != 0 {
		t.Fatalf("Blu-Ray suffix rank = %d, want 0", got)
	}
	if got := reliabilityRankFor(ranks, "Film.2020.1080p.WEB-DL.DDP5.1.H264"); got != 0 {
		t.Fatalf("compound suffix rank = %d, want 0", got)
	}
	if got := reliabilityRankFor(nil, "Film.2020.1080p.WEB-DL-Good"); got != 0 {
		t.Fatalf("nil ranks = %d, want 0", got)
	}
}

func TestLoadReliabilityRanksCachesSuccessAndRetriesFailure(t *testing.T) {
	backend := &fakeInsightsBackend{insights: MeasurementInsights{Reliability: []ReleaseGroupReliability{
		{Name: "Good Group", Measured: 20, Unreadable: 1, Rank: 1},
		{Name: "Bad-Group", Measured: 5, Unreadable: 10, Rank: -1},
		{Name: "Neutral", Measured: 10, Unreadable: 2, Rank: 0},
	}}}
	a := &addon{insights: backend}
	ranks := a.loadReliabilityRanks(context.Background())
	if backend.calls != 1 || len(ranks) != 2 || ranks["goodgroup"] != 1 || ranks["badgroup"] != -1 || ranks["neutral"] != 0 {
		t.Fatalf("calls=%d ranks=%v", backend.calls, ranks)
	}
	if again := a.loadReliabilityRanks(context.Background()); backend.calls != 1 || again["goodgroup"] != 1 {
		t.Fatalf("cache miss: calls=%d ranks=%v", backend.calls, again)
	}

	failing := &fakeInsightsBackend{err: errors.New("database down")}
	b := &addon{insights: failing}
	if got := b.loadReliabilityRanks(context.Background()); got != nil {
		t.Fatalf("failed backend returned %v", got)
	}
	if backendNil := (&addon{}).loadReliabilityRanks(context.Background()); backendNil != nil {
		t.Fatalf("nil backend returned %v", backendNil)
	}
}

func TestEntryLessDemotesUnreliableGroupBelowNeutral(t *testing.T) {
	entry := func(id, title string, bitrate, size int64, rank int) streamEntry {
		return streamEntry{
			release: usenetRelease{ID: id, Title: title, Facts: []releaseFact{
				{Name: "bitrate", Values: []string{fmt.Sprint(bitrate)}, State: "observed"},
				{Name: "size", Values: []string{fmt.Sprint(size)}, State: "observed"},
			}},
			size: size, groupRank: rank,
		}
	}
	good := entry("good", "Film.2020.1080p.WEB-DL-Good", 5, 1<<30, 1)
	neutral := entry("neutral", "Film.2020.1080p.WEB-DL-Neutral", 10, 2<<30, 0)
	bad := entry("bad", "Film.2020.1080p.WEB-DL-Bad", 20, 3<<30, -1)
	if !entryLessKind(good, neutral, false, false, false) || !entryLessKind(neutral, bad, false, false, false) {
		t.Fatal("reliability rank did not order good > neutral > bad across different sizes")
	}
	if entryLessKind(bad, neutral, false, false, false) {
		t.Fatal("bad group was not demoted")
	}
	betterQuality := streamEntry{release: usenetRelease{ID: "4k", Title: "Film.2020.2160p.WEB-DL-Bad"}, groupRank: -1}
	if !entryLessKind(betterQuality, good, false, false, false) {
		t.Fatal("reliability overrode resolution")
	}
}

func TestPickExploreCandidatePrefersGoodAndDemotesBadGroup(t *testing.T) {
	film := target{Kind: "movie", IMDb: "tt0000001"}
	good := usenetRelease{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-Good", Indexer: "One"}
	bad := usenetRelease{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-Bad", Indexer: "Two"}
	entries := []streamEntry{{release: bad}, {release: good}}
	u := &usenetService{exploreReliability: map[string]int{"good": 1, "bad": -1}}
	if next, ok := u.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("picked %+v ok=%v, want good group", next, ok)
	}
	u.exploreReliability = map[string]int{"good": 0, "bad": -1}
	if next, ok := u.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("picked %+v ok=%v, want neutral/good before demoted bad group", next, ok)
	}
}

type lightweightReliabilityBackend struct {
	calls int32
	delay time.Duration
	err   error
	group ReleaseGroupReliability
	full  int32
}

func (b *lightweightReliabilityBackend) MeasurementInsights(context.Context) (MeasurementInsights, error) {
	atomic.AddInt32(&b.full, 1)
	return MeasurementInsights{}, errors.New("full insights must not be used")
}

func (b *lightweightReliabilityBackend) ReleaseGroupReliability(context.Context) ([]ReleaseGroupReliability, error) {
	atomic.AddInt32(&b.calls, 1)
	if b.delay > 0 {
		time.Sleep(b.delay)
	}
	if b.err != nil {
		return nil, b.err
	}
	return []ReleaseGroupReliability{b.group}, nil
}

func TestLoadReliabilityRanksUsesLightweightQueryCoalescedAndKeepsStale(t *testing.T) {
	backend := &lightweightReliabilityBackend{delay: 20 * time.Millisecond, group: ReleaseGroupReliability{Name: "Good", Measured: 20, Unreadable: 1, Rank: 1}}
	a := &addon{insights: backend}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ranks := a.loadReliabilityRanks(context.Background()); ranks["good"] != 1 {
				t.Errorf("ranks = %v", ranks)
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&backend.calls); got != 1 || atomic.LoadInt32(&backend.full) != 0 {
		t.Fatalf("calls=%d full=%d, want one lightweight call and no full insights call", got, backend.full)
	}

	// Force a refresh that fails; the last good ranks must remain available.
	a.reliabilityMu.Lock()
	a.reliabilityAt = time.Now().Add(-reliabilityCacheTTL - time.Second)
	a.reliabilityMu.Unlock()
	backend.err = errors.New("database down")
	if ranks := a.loadReliabilityRanks(context.Background()); ranks["good"] != 1 {
		t.Fatalf("stale ranks lost after failure: %v", ranks)
	}
}
