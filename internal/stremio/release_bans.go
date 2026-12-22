package stremio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Release bans: releases taken out of Nuvio/Stremio for good, usually from a
// problem report (wrong language, wrong film). They are matched by normalized
// release name across every profile and indexer, so the same upload on another
// indexer is hidden too. An owner ban is global; an automatic ban from a
// problem report is scoped to that one media title.

// ReleaseBan is one banned release.
type ReleaseBan struct {
	Key        string `json:"key"`
	ReleaseKey string `json:"-"`
	Release    string `json:"release"`
	Reason     string `json:"reason"`
	// Scope, when set, limits the ban to one media title. An unscoped ban
	// applies to every title, as it always has.
	Scope     *ReleaseBanScope `json:"scope,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
}

// ReleaseBanScope is the media title a scoped release ban applies to.
type ReleaseBanScope struct {
	Kind  string `json:"kind,omitempty"`
	IMDb  string `json:"imdb,omitempty"`
	Title string `json:"title,omitempty"`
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
	mu     sync.RWMutex
	global map[string]map[string]bool
	scoped map[string]map[string]map[string]bool
}{global: map[string]map[string]bool{}, scoped: map[string]map[string]map[string]bool{}}

func releaseScopeKey(kind, imdb string) string {
	return strings.TrimSpace(kind) + ":" + strings.TrimSpace(imdb)
}

func releaseBanKey(release string, scope *ReleaseBanScope) string {
	key := normalizeReleaseBanKey(release)
	if key == "" || scope == nil || (scope.Kind == "" && scope.IMDb == "") {
		return key
	}
	return key + "|" + releaseScopeKey(scope.Kind, scope.IMDb)
}

func addReleaseBanGroups(keys map[string]map[string]bool, key, group string) {
	if key == "" {
		return
	}
	if keys[key] == nil {
		keys[key] = map[string]bool{}
	}
	keys[key][group] = true
}

func releaseBanMatches(keys map[string]map[string]bool, key, group string) bool {
	if key == "" {
		return false
	}
	groups := keys[key]
	if len(groups) == 0 {
		return false
	}
	// A ban without a group suffix covers the release with or without one, and
	// a lookup without a suffix matches the release with one. Different named
	// release groups stay distinct.
	return groups[""] || group == "" || groups[group]
}

func setReleaseBans(bans []ReleaseBan) {
	global := make(map[string]map[string]bool, len(bans))
	scoped := map[string]map[string]map[string]bool{}
	for _, ban := range bans {
		releaseKey := ""
		if strings.TrimSpace(ban.Release) != "" {
			releaseKey = normalizeReleaseBanKey(ban.Release)
		}
		if releaseKey == "" {
			releaseKey = ban.ReleaseKey
		}
		if releaseKey == "" {
			releaseKey = ban.Key
		}
		group := releaseBanGroup(ban.Release)
		if ban.Scope == nil || (ban.Scope.Kind == "" && ban.Scope.IMDb == "") {
			addReleaseBanGroups(global, releaseKey, group)
			continue
		}
		scope := releaseScopeKey(ban.Scope.Kind, ban.Scope.IMDb)
		if scoped[scope] == nil {
			scoped[scope] = map[string]map[string]bool{}
		}
		addReleaseBanGroups(scoped[scope], releaseKey, group)
	}
	releaseBans.mu.Lock()
	releaseBans.global = global
	releaseBans.scoped = scoped
	releaseBans.mu.Unlock()
}

// releaseBanned reports whether a release name is banned.
func releaseBanned(title string) bool {
	key := normalizeReleaseBanKey(title)
	releaseBans.mu.RLock()
	defer releaseBans.mu.RUnlock()
	return releaseBanMatches(releaseBans.global, key, releaseBanGroup(title))
}

// releaseBannedFor reports whether a release is banned for this title,
// either globally or by a title-scoped ban.
func releaseBannedFor(t target, title string) bool {
	key := normalizeReleaseBanKey(title)
	if key == "" {
		return false
	}
	group := releaseBanGroup(title)
	releaseBans.mu.RLock()
	defer releaseBans.mu.RUnlock()
	if releaseBanMatches(releaseBans.global, key, group) {
		return true
	}
	return releaseBanMatches(releaseBans.scoped[releaseScopeKey(t.Kind, t.IMDb)], key, group)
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
	return s.banRelease(ctx, release, reason, nil)
}

// BanReleaseForTarget hides a release for one media title. Other titles that
// happen to have the same release name are not affected.
func (s *Server) BanReleaseForTarget(ctx context.Context, scope ReleaseBanScope, release, reason string) (ReleaseBan, error) {
	if strings.TrimSpace(scope.Kind) == "" || strings.TrimSpace(scope.IMDb) == "" {
		return ReleaseBan{}, ErrBansUnavailable
	}
	return s.banRelease(ctx, release, reason, &ReleaseBanScope{Kind: strings.TrimSpace(scope.Kind), IMDb: strings.TrimSpace(scope.IMDb), Title: strings.TrimSpace(scope.Title)})
}

func (s *Server) banRelease(ctx context.Context, release, reason string, scope *ReleaseBanScope) (ReleaseBan, error) {
	if s.bans == nil {
		return ReleaseBan{}, ErrBansUnavailable
	}
	release = strings.TrimSpace(release)
	releaseKey := normalizeReleaseBanKey(release)
	ban := ReleaseBan{Key: releaseBanKey(release, scope), ReleaseKey: releaseKey, Release: release, Reason: strings.TrimSpace(reason), Scope: scope, CreatedAt: time.Now().UTC()}
	if ban.Key == "" || releaseKey == "" {
		return ReleaseBan{}, ErrBansUnavailable
	}
	if err := s.bans.Add(ctx, ban); err != nil {
		return ReleaseBan{}, err
	}
	logf("release ban: %s (%s)", release, ban.Reason)
	if err := s.reloadReleaseBans(ctx); err != nil {
		return ban, err
	}
	s.forgetAllStreams()
	return ban, nil
}

// forgetAllStreams clears cached source lists so a new ban or failure applies
// at once. The per-title raw caches are checked again on every read.
func (s *Server) forgetAllStreams() {
	for _, profile := range s.profiles {
		if profile != nil {
			profile.forgetStreams()
		}
	}
}

// UnbanRelease lifts a ban.
func (s *Server) UnbanRelease(ctx context.Context, key string) error {
	if s.bans == nil {
		return ErrBansUnavailable
	}
	if err := s.bans.Remove(ctx, key); err != nil {
		return err
	}
	if err := s.reloadReleaseBans(ctx); err != nil {
		return err
	}
	s.forgetAllStreams()
	return nil
}

// forgetStreams drops the cached source lists and ready titles so the next
// request builds them again (a running search is left to finish).
func (a *addon) forgetStreams() {
	a.streamsMu.Lock()
	clear(a.streamsCache)
	a.streamsMu.Unlock()
	a.readyMu.Lock()
	clear(a.readyCache)
	a.readyMu.Unlock()
}
