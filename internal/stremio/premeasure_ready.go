package stremio

import (
	"context"
	"time"
)

// premeasureSearch is the film's search, paced past the indexer interval after
// each uncached search and asked again when a slow provider was still loading,
// so its uploads are not missed.
func (u *usenetService) premeasureSearch(ctx context.Context, t target) ([]streamEntry, error) {
	key := t.Kind + ":" + t.stremioID()
	searchOnce := func() ([]streamEntry, error) {
		return runPacedPremeasureSearch(ctx, func() ([]streamEntry, bool, error) {
			entries, err := u.searchEntries(ctx, t)
			return entries, err == nil && u.wasIncomplete(key), err
		})
	}
	entries, err := searchOnce()
	for again := 0; err == nil && again < 2 && u.wasIncomplete(key); again++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(premeasureIncompleteWait):
		}
		entries, err = searchOnce()
	}
	return entries, err
}

// playableDanish is a measured upload with Danish speech that every TV shows
// right (not Dolby Vision without an HDR10 fallback).
func playableDanish(r usenetRelease) bool {
	return measuredDanishAudio(r) && !needsDolbyVision(r)
}

// readyDanishEntry is a ready card of the list whose own file was measured
// with Danish speech and is still on the mount.
func (u *usenetService) readyDanishEntry(t target, entries []streamEntry) (streamEntry, bool) {
	for _, entry := range entries {
		if !entry.release.Unreadable && playableDanish(entry.release) && !isPackEntry(entry) && u.onMount(t, entry, false) &&
			(measuredPath(entry.release) == "" || measuredUpload(measuredPath(entry.release), u.readyPathFor(t, entry.release), isSeasonPackEntry(entry))) {
			return entry, true
		}
	}
	return streamEntry{}, false
}

// onMount reports a ready entry whose prepared file is on the mount. With
// evict, a ready mark whose file is gone is dropped, so the upload is
// prepared again (the covered film stays listed until it is covered again).
func (u *usenetService) onMount(t target, entry streamEntry, evict bool) bool {
	if !entry.ready || isPackEntry(entry) {
		return false
	}
	if isSeasonPackEntry(entry) {
		// A saved season pack holding this episode.
		raw := u.readyPathFor(t, entry.release)
		return raw != "" && u.validPrepared(raw)
	}
	raw, ok := u.preparedFor(entry.release.Title)
	if ok && u.validPrepared(raw) {
		return true
	}
	if ok && evict {
		u.mu.Lock()
		if u.preparedTitles[normalizeReleaseTitle(entry.release.Title)] == raw {
			u.forgetPreparedSizeLocked(raw)
			delete(u.preparedTitles, normalizeReleaseTitle(entry.release.Title))
		}
		u.mu.Unlock()
	}
	return false
}

// waitOnMount gives a just-prepared file a moment to appear on the mount.
func (u *usenetService) waitOnMount(ctx context.Context, raw string) {
	deadline := time.Now().Add(premeasureVisibleWait)
	for !u.validPrepared(raw) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(premeasurePollDuration()):
		}
	}
}

// waitReadyDanish waits until the list has a ready card with measured
// Danish speech.
func (u *usenetService) waitReadyDanish(ctx context.Context, t target) bool {
	deadline := time.Now().Add(premeasureMeasureWaitDuration())
	key := t.Kind + ":" + t.stremioID()
	for {
		entries, err := runPacedPremeasureSearch(ctx, func() ([]streamEntry, bool, error) {
			entries, err := u.searchEntries(ctx, t)
			return entries, err == nil && u.wasIncomplete(key), err
		})
		if err == nil {
			if _, ok := u.readyDanishEntry(t, entries); ok {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(premeasurePollDuration()):
		}
	}
}
