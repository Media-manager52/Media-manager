package acquisition

import (
	"context"
	"testing"
	"time"
)

// TestBrowseCapacityReservesSlotsForLiveViewers proves background/premeasure
// searches cap at maxBackgroundBrowseSearches (4) while interactive live viewer
// searches can take up to maxLiveBrowseSearches (12) and wait cleanly for a
// slot to free instead of failing immediately.
func TestBrowseCapacityReservesSlotsForLiveViewers(t *testing.T) {
	service := &BrowseService{}
	var releases []func()
	defer func() {
		for _, release := range releases {
			release()
		}
	}()

	// 4 background slots succeed; the 5th is rejected immediately so live viewers
	// keep 8 dedicated slots.
	for i := range maxBackgroundBrowseSearches {
		release, err := service.acquireSearchSlot(context.Background(), true)
		if err != nil {
			t.Fatalf("background slot %d failed: %v", i+1, err)
		}
		releases = append(releases, release)
	}
	if _, err := service.acquireSearchSlot(context.Background(), true); err == nil {
		t.Fatal("5th background search should be refused to protect live viewer slots")
	}

	// Live viewer searches fill the remaining 8 reserved slots (up to 12 total).
	for i := maxBackgroundBrowseSearches; i < maxLiveBrowseSearches; i++ {
		release, err := service.acquireSearchSlot(context.Background(), false)
		if err != nil {
			t.Fatalf("live slot %d failed while background occupied %d slots: %v", i+1, maxBackgroundBrowseSearches, err)
		}
		releases = append(releases, release)
	}

	// A 13th live viewer waits until a slot releases rather than failing immediately.
	gotSlot := make(chan error, 1)
	go func() {
		release, err := service.acquireSearchSlot(context.Background(), false)
		if release != nil {
			release()
		}
		gotSlot <- err
	}()
	time.Sleep(20 * time.Millisecond)
	releases[0]()
	releases = releases[1:]

	select {
	case err := <-gotSlot:
		if err != nil {
			t.Fatalf("waiting live search failed after slot release: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiting live search did not wake when a slot freed")
	}
}
