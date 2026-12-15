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
