package stremio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Release bans: releases the owner took out of Nuvio/Stremio for good,
// usually from a problem report (wrong language, wrong film). They are
// matched by normalized release name across every profile and indexer, so
// the same upload on another indexer is hidden too.

// ReleaseBan is one banned release.
type ReleaseBan struct {
	Key       string    `json:"key"`
	Release   string    `json:"release"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// ReleaseBanBackend stores bans in PostgreSQL when wired.
type ReleaseBanBackend interface {
	List(ctx context.Context) ([]ReleaseBan, error)
	Add(ctx context.Context, ban ReleaseBan) error
	Remove(ctx context.Context, key string) error
}

// ErrBansUnavailable means bans cannot be saved here.
var ErrBansUnavailable = errors.New("release bans need the database")

// releaseBans is shared by every profile of this process.
var releaseBans = struct {
	mu   sync.RWMutex
	keys map[string]bool
}{keys: map[string]bool{}}

func setReleaseBans(bans []ReleaseBan) {
	keys := make(map[string]bool, len(bans))
	for _, ban := range bans {
		keys[ban.Key] = true
	}
	releaseBans.mu.Lock()
	releaseBans.keys = keys
	releaseBans.mu.Unlock()
}

// releaseBanned reports whether a release name is banned.
func releaseBanned(title string) bool {
	key := normalizeReleaseTitle(title)
	releaseBans.mu.RLock()
	defer releaseBans.mu.RUnlock()
	return key != "" && releaseBans.keys[key]
}

func (s *Server) reloadReleaseBans(ctx context.Context) error {
	if s.bans == nil {
		return nil
	}
	bans, err := s.bans.List(ctx)
	if err != nil {
		return err
	}
	setReleaseBans(bans)
	return nil
}

// ReleaseBans lists the banned releases, newest first.
func (s *Server) ReleaseBans(ctx context.Context) ([]ReleaseBan, error) {
	if s.bans == nil {
		return []ReleaseBan{}, nil
	}
	return s.bans.List(ctx)
}

// BanRelease takes a release out of every Nuvio/Stremio list at once.
func (s *Server) BanRelease(ctx context.Context, release, reason string) (ReleaseBan, error) {
	if s.bans == nil {
		return ReleaseBan{}, ErrBansUnavailable
	}
	release = strings.TrimSpace(release)
	ban := ReleaseBan{Key: normalizeReleaseTitle(release), Release: release, Reason: strings.TrimSpace(reason), CreatedAt: time.Now().UTC()}
	if ban.Key == "" {
		return ReleaseBan{}, ErrBansUnavailable
	}
	if err := s.bans.Add(ctx, ban); err != nil {
		return ReleaseBan{}, err
	}
	logf("release ban: %s (%s)", release, ban.Reason)
	if err := s.reloadReleaseBans(ctx); err != nil {
		return ban, err
	}
	// Source lists are cached for a few minutes; a ban applies at once.
	for _, profile := range s.profiles {
		if profile != nil {
			profile.forgetStreams()
		}
	}
	return ban, nil
}

// UnbanRelease lifts a ban.
func (s *Server) UnbanRelease(ctx context.Context, key string) error {
	if s.bans == nil {
		return ErrBansUnavailable
	}
	if err := s.bans.Remove(ctx, key); err != nil {
		return err
	}
	return s.reloadReleaseBans(ctx)
}

// forgetStreams drops the cached source lists so the next request builds
// them again (a running search is left to finish).
func (a *addon) forgetStreams() {
	a.streamsMu.Lock()
	clear(a.streamsCache)
	a.streamsMu.Unlock()
}
