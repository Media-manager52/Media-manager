package stremio

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fixedClock(at time.Time) (func() time.Time, func(time.Duration)) {
	current := at
	return func() time.Time { return current }, func(step time.Duration) { current = current.Add(step) }
}

func TestMinSideLimiterAllowsUpToLimit(t *testing.T) {
	now, _ := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	for i := 1; i <= minSidePostLimit; i++ {
		if !limiter.allow("token-a") {
			t.Fatalf("post %d of %d was refused", i, minSidePostLimit)
		}
	}
	if limiter.allow("token-a") {
		t.Fatalf("post %d was allowed", minSidePostLimit+1)
	}
}

func TestMinSideLimiterRefusedPostIsNotCounted(t *testing.T) {
	now, advance := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	for i := 0; i < minSidePostLimit; i++ {
		limiter.allow("token-a")
	}
	advance(minSidePostWindow - time.Second)
	if limiter.allow("token-a") {
		t.Fatal("a post inside the window was allowed past the limit")
	}
	limiter.mu.Lock()
	count := limiter.entries["token-a"].count
	limiter.mu.Unlock()
	if count != minSidePostLimit {
		t.Fatalf("refused post was counted: count = %d, want %d", count, minSidePostLimit)
	}
	advance(time.Second)
	if !limiter.allow("token-a") {
		t.Fatal("a post after the window ended was refused")
	}
}

func TestMinSideLimiterWindowStartsAgainAfterItEnds(t *testing.T) {
	now, advance := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	for i := 0; i < minSidePostLimit; i++ {
		limiter.allow("token-a")
	}
	advance(minSidePostWindow)
	for i := 1; i <= minSidePostLimit; i++ {
		if !limiter.allow("token-a") {
			t.Fatalf("post %d in the new window was refused", i)
		}
	}
	if limiter.allow("token-a") {
		t.Fatal("the new window did not limit")
	}
}

func TestMinSideLimiterCountsEachTokenSeparately(t *testing.T) {
	now, _ := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	for i := 0; i < minSidePostLimit; i++ {
		limiter.allow("token-a")
	}
	if limiter.allow("token-a") {
		t.Fatal("token-a posted past the limit")
	}
	if !limiter.allow("token-b") {
		t.Fatal("token-b was refused because of token-a")
	}
}

func TestMinSideLimiterNilLetsEveryPostThrough(t *testing.T) {
	var limiter *minSideLimiter
	for i := 0; i < minSidePostLimit+5; i++ {
		if !limiter.allow("token-a") {
			t.Fatalf("post %d was refused by a nil limiter", i+1)
		}
	}
}

func TestMinSideLimiterForgetsEndedWindows(t *testing.T) {
	now, advance := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	limiter.allow("token-a")
	advance(minSidePostWindow)
	limiter.allow("token-b")
	limiter.mu.Lock()
	_, kept := limiter.entries["token-a"]
	limiter.mu.Unlock()
	if kept {
		t.Fatal("an ended window was kept in memory")
	}
}

func TestMinSideLimiterIsSafeForConcurrentPosts(t *testing.T) {
	now, _ := fixedClock(time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC))
	limiter := newMinSideLimiter()
	limiter.now = now
	var allowed atomic.Int64
	var wait sync.WaitGroup
	for worker := 0; worker < 40; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for post := 0; post < 5; post++ {
				if limiter.allow("token-a") {
					allowed.Add(1)
				}
			}
		}()
	}
	wait.Wait()
	if got := allowed.Load(); got != minSidePostLimit {
		t.Fatalf("allowed %d posts, want exactly %d", got, minSidePostLimit)
	}
}
