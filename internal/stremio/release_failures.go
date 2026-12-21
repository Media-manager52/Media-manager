package stremio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// A release that a viewer reported would not start is skipped for that one
// media title. It is a temporary health decision, not a permanent ban: after
// a week it may be tried again, and the owner can lift it at once.
const releaseFailureTTL = 7 * 24 * time.Hour

// ReleaseFailure is one title-scoped failed release.
type ReleaseFailure struct {
	ScopeKey   string
	ReleaseKey string
	Release    string
	ScopeKind  string
	ScopeIMDb  string
	ScopeTitle string
	Reason     string
	RecordedAt time.Time
	ExpiresAt  time.Time
}

// ReleaseFailureBackend stores title-scoped failed releases in PostgreSQL.
type ReleaseFailureBackend interface {
	List(ctx context.Context, now time.Time) ([]ReleaseFailure, error)
	Add(ctx context.Context, failure ReleaseFailure) error
	Remove(ctx context.Context, scopeKey, releaseKey string) error
}

// ErrReleaseFailuresUnavailable means the failed-release list cannot be saved.
var ErrReleaseFailuresUnavailable = errors.New("release failures need the database")

var releaseFailures = struct {
	mu     sync.RWMutex
	active map[string]map[string]time.Time
}{active: map[string]map[string]time.Time{}}

func setReleaseFailures(failures []ReleaseFailure, now time.Time) {
	active := map[string]map[string]time.Time{}
	for _, failure := range failures {
		if !failure.ExpiresAt.After(now) || failure.ScopeKey == "" || failure.ReleaseKey == "" {
			continue
		}
		if active[failure.ScopeKey] == nil {
			active[failure.ScopeKey] = map[string]time.Time{}
		}
		active[failure.ScopeKey][failure.ReleaseKey] = failure.ExpiresAt
	}
	releaseFailures.mu.Lock()
	releaseFailures.active = active
	releaseFailures.mu.Unlock()
}

func releaseFailedFor(t target, title string) bool {
	key := normalizeReleaseTitle(title)
	if key == "" {
		return false
	}
	now := time.Now()
	releaseFailures.mu.RLock()
	expires, ok := releaseFailures.active[releaseScopeKey(t.Kind, t.IMDb)][key]
	releaseFailures.mu.RUnlock()
	return ok && expires.After(now)
}

const (
	automaticFailureThreshold = 3
	automaticFailureWindow    = 24 * time.Hour
	maxAutomaticFailureCounts = 4096
)

// countablePrepareFailure reports whether a preparation error is specific
// enough to the release to count toward the repeated-failure blacklist.
// Transient service, timeout, retrieval and network errors never count.
func countablePrepareFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var failure *prepareFailure
	return errors.As(err, &failure) && failure.countable
}

type automaticFailureEntry struct {
	count int
	first time.Time
}

var automaticPrepareFailures = struct {
	mu     sync.Mutex
	counts map[string]automaticFailureEntry
}{counts: map[string]automaticFailureEntry{}}

// noteAutomaticReleaseFailure remembers preparation failures that are not
// immediately classified as dead or blocked. After three failures of the same
// release for the same title inside the window it is skipped for that title
// like a reported failed release, so the stream list stops offering a release
// that reliably fails without blocking it for other titles. Success clears
// the counter.
func noteAutomaticReleaseFailure(backend ReleaseFailureBackend, t target, release, reason string) bool {
	key := normalizeReleaseTitle(release)
	if key == "" || t.Kind == "" || t.IMDb == "" {
		return false
	}
	scope := releaseScopeKey(t.Kind, t.IMDb)
	now := time.Now().UTC()
	entryKey := scope + "|" + key
	automaticPrepareFailures.mu.Lock()
	if len(automaticPrepareFailures.counts) >= 256 {
		for k, v := range automaticPrepareFailures.counts {
			if now.Sub(v.first) > automaticFailureWindow {
				delete(automaticPrepareFailures.counts, k)
			}
		}
	}
	if _, exists := automaticPrepareFailures.counts[entryKey]; !exists && len(automaticPrepareFailures.counts) >= maxAutomaticFailureCounts {
		var oldestKey string
		var oldestAt time.Time
		for k, v := range automaticPrepareFailures.counts {
			if oldestKey == "" || v.first.Before(oldestAt) {
				oldestKey, oldestAt = k, v.first
			}
		}
		if oldestKey != "" {
			delete(automaticPrepareFailures.counts, oldestKey)
		}
	}
	entry := automaticPrepareFailures.counts[entryKey]
	if entry.first.IsZero() || now.Sub(entry.first) > automaticFailureWindow {
		entry = automaticFailureEntry{first: now}
	}
	entry.count++
	automaticPrepareFailures.counts[entryKey] = entry
	reached := entry.count >= automaticFailureThreshold
	if reached {
		delete(automaticPrepareFailures.counts, entryKey)
	}
	automaticPrepareFailures.mu.Unlock()
	return reached && hideFailedRelease(backend, t, release, reason, now)
}

// hideFailedRelease skips a release for one title for a week, for viewers too.
func hideFailedRelease(backend ReleaseFailureBackend, t target, release, reason string, now time.Time) bool {
	scope, key := releaseScopeKey(t.Kind, t.IMDb), normalizeReleaseTitle(release)
	if key == "" || t.Kind == "" || t.IMDb == "" {
		return false
	}
	failure := ReleaseFailure{
		ScopeKey: scope, ReleaseKey: key, Release: release, ScopeKind: t.Kind, ScopeIMDb: t.IMDb,
		Reason: reason, RecordedAt: now, ExpiresAt: now.Add(releaseFailureTTL),
	}
	if backend != nil {
		addCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := backend.Add(addCtx, failure)
		cancel()
		if err != nil {
			logf("release failure %s: %v", release, err)
		}
	}
	releaseFailures.mu.Lock()
	for s, entries := range releaseFailures.active {
		for rk, exp := range entries {
			if !exp.After(now) {
				delete(entries, rk)
			}
		}
		if len(entries) == 0 {
			delete(releaseFailures.active, s)
		}
	}
	if releaseFailures.active[scope] == nil {
		releaseFailures.active[scope] = map[string]time.Time{}
	}
	releaseFailures.active[scope][key] = failure.ExpiresAt
	releaseFailures.mu.Unlock()
	return true
}

func clearAutomaticReleaseFailure(t target, release string) {
	key := normalizeReleaseTitle(release)
	if key == "" || t.Kind == "" || t.IMDb == "" {
		return
	}
	automaticPrepareFailures.mu.Lock()
	delete(automaticPrepareFailures.counts, releaseScopeKey(t.Kind, t.IMDb)+"|"+key)
	automaticPrepareFailures.mu.Unlock()
}

func (s *Server) reloadReleaseFailures(ctx context.Context) error {
	if s.failures == nil {
		setReleaseFailures(nil, time.Now())
		return nil
	}
	now := time.Now().UTC()
	failures, err := s.failures.List(ctx, now)
	if err != nil {
		return err
	}
	setReleaseFailures(failures, now)
	return nil
}

// MarkReleaseFailedFor skips a release for one media title until the failure
// expires or the owner lifts it.
func (s *Server) MarkReleaseFailedFor(ctx context.Context, scope ReleaseBanScope, release, reason string) (ReleaseFailure, error) {
	if s.failures == nil {
		return ReleaseFailure{}, ErrReleaseFailuresUnavailable
	}
	scope.Kind, scope.IMDb, scope.Title = strings.TrimSpace(scope.Kind), strings.TrimSpace(scope.IMDb), strings.TrimSpace(scope.Title)
	release = strings.TrimSpace(release)
	if scope.Kind == "" || scope.IMDb == "" || release == "" {
		return ReleaseFailure{}, ErrReleaseFailuresUnavailable
	}
	now := time.Now().UTC()
	failure := ReleaseFailure{
		ScopeKey: releaseScopeKey(scope.Kind, scope.IMDb), ReleaseKey: normalizeReleaseTitle(release), Release: release,
		ScopeKind: scope.Kind, ScopeIMDb: scope.IMDb, ScopeTitle: scope.Title, Reason: strings.TrimSpace(reason),
		RecordedAt: now, ExpiresAt: now.Add(releaseFailureTTL),
	}
	if failure.ReleaseKey == "" {
		return ReleaseFailure{}, ErrReleaseFailuresUnavailable
	}
	if err := s.failures.Add(ctx, failure); err != nil {
		return ReleaseFailure{}, err
	}
	if err := s.reloadReleaseFailures(ctx); err != nil {
		return failure, err
	}
	s.forgetAllStreams()
	logf("release failed for %s: %s (%s)", failure.ScopeTitle, release, failure.Reason)
	return failure, nil
}

// ClearReleaseFailure lifts one title-scoped failure.
func (s *Server) ClearReleaseFailure(ctx context.Context, scopeKey, releaseKey string) error {
	if s.failures == nil {
		return ErrReleaseFailuresUnavailable
	}
	if err := s.failures.Remove(ctx, scopeKey, releaseKey); err != nil {
		return err
	}
	if err := s.reloadReleaseFailures(ctx); err != nil {
		return err
	}
	s.forgetAllStreams()
	return nil
}
