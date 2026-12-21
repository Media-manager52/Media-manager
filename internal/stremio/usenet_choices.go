package stremio

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"time"
)

// maxChoices bounds the remembered release choices. When it is reached the
// oldest quarter is forgotten, so a viewer who is picking from an open stream
// list right now never loses their choice.
const maxChoices = 5000

// backgroundChoiceKeep is how long a choice only pre-measuring listed is
// kept for its own work when the memory is full.
const backgroundChoiceKeep = 10 * time.Minute

// capChoicesLocked makes room before a new choice is stored. A viewer's
// fresh choice is never dropped for pre-measuring: while background choices
// exist or a background choice is stored, only background choices older than
// backgroundChoiceKeep and expired choices go, and the memory may grow to
// twice its size meanwhile; at twice its size every background choice goes.
// With viewers' choices only, the oldest quarter goes, as before
// pre-measuring.
func (u *usenetService) capChoicesLocked(background bool) {
	if u.choices == nil {
		u.choices = map[string]choiceInfo{}
		return
	}
	if len(u.choices) < maxChoices {
		return
	}
	type aged struct {
		id         string
		at         time.Time
		background bool
	}
	all := make([]aged, 0, len(u.choices))
	anyBackground := false
	for id, info := range u.choices {
		all = append(all, aged{id, info.seenAt, info.background})
		anyBackground = anyBackground || info.background
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	if (background || anyBackground) && len(all) < 2*maxChoices {
		for _, entry := range all {
			if entry.background && time.Since(entry.at) >= backgroundChoiceKeep || time.Since(entry.at) >= choiceFreshFor {
				delete(u.choices, entry.id)
			}
		}
		return
	}
	if anyBackground {
		// At twice the size every background choice goes first.
		for _, entry := range all {
			if entry.background {
				delete(u.choices, entry.id)
			}
		}
		if len(u.choices) < 2*maxChoices {
			return
		}
		all = slices.DeleteFunc(all, func(entry aged) bool { return entry.background })
	}
	if background && len(all) < 2*maxChoices {
		// Viewers' choices only, and a background one to store: it never
		// costs a viewer a choice (the next viewer's choice trims).
		return
	}
	for _, entry := range all[:len(all)/4] {
		delete(u.choices, entry.id)
	}
}

func (u *usenetService) search(ctx context.Context, t target) ([]map[string]any, error) {
	entries, err := u.searchEntries(ctx, t)
	if err != nil {
		return nil, err
	}
	// One card per file. The same file from other indexers stays registered
	// (rememberChoice in searchEntries) as the playback fallback, see
	// alternateChoice.
	entries, roles := highlight(entries, u.a.cfg.KidsMode, u.a.cfg.ReadyFirst, t.Kind)
	streams := make([]map[string]any, 0, len(entries))
	for i, entry := range entries {
		streams = append(streams, u.releaseStream(entry.release, roles[i]))
	}
	orderForPreferences(streams, entries, roles, viewerFrom(ctx).Device, viewerFrom(ctx).Language, u.a.cfg.KidsMode)
	u.rememberRanks(entries)
	limit := maxUsenetStreams
	if u.a.cfg.ReadyFirst {
		// Apply the total limit after merging library cards. Early truncation
		// can otherwise discard every HD release before the TV sees them.
		limit = len(streams)
	}
	streams = trimCards(streams, entries, roles, limit)
	return streams, nil
}

// rememberRanks stores the order the viewer sees, for the automatic fallback.
func (u *usenetService) rememberRanks(entries []streamEntry) {
	u.mu.Lock()
	defer u.mu.Unlock()
	// TV keeps separate orderings for simultaneously open lists. Reserve
	// the first positions for cards that survive filtering and merging.
	var listID string
	offset := 0
	if len(entries) > 0 && u.a.cfg.ReadyFirst {
		listID = entries[0].release.ID
		offset = tvChoiceLimit
	} else if len(entries) > 0 {
		if first, ok := u.choices[entries[0].release.ID]; ok {
			// Earlier lists of the same title no longer count.
			for id, info := range u.choices {
				if info.rank != 0 && info.target == first.target {
					info.rank = 0
					u.choices[id] = info
				}
			}
		}
	}
	for i, entry := range entries {
		if info, ok := u.choices[entry.release.ID]; ok {
			info.resolution = qualityFromFacts(entry.release)
			info.rank = offset + i + 1
			info.listID = listID
			u.choices[entry.release.ID] = info
		}
	}
}

// stalePreparedAge is how old a finished preparation must be before a file
// missing from the mount counts as cleaned up rather than not yet visible.
const stalePreparedAge = 2 * time.Minute

// dropStalePrepared forgets a finished preparation whose file AltMount has
// since removed, so pressing the same card again prepares the release again
// instead of answering with the vanished file for up to 24 hours.
func (u *usenetService) dropStalePrepared(ctx context.Context, id string) error {
	for attempt := 0; ; attempt++ {
		if attempt >= maxRecordReadAttempts {
			return &prepareFailure{message: "Klargøringen kunne ikke kontrolleres. Prøv igen.", skipBlock: true}
		}
		if attempt > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		u.mu.Lock()
		p := u.streams[id]
		_, removing := u.recordRemoving[id]
		fallbackPending := u.fallbackPending[id] != nil
		if removing || fallbackPending {
			u.mu.Unlock()
			return nil
		}
		fromDisk := p == nil
		var read recordReadToken
		if fromDisk {
			read = u.beginRecordReadLocked(id)
		}
		u.mu.Unlock()
		releaseRead := func() {
			if !fromDisk {
				return
			}
			u.mu.Lock()
			u.finishRecordReadLocked(id, read)
			u.mu.Unlock()
		}
		if fromDisk {
			raw, err := os.ReadFile(u.recordPath(id))
			if err != nil {
				releaseRead()
				return nil
			}
			var saved preparedStream
			if json.Unmarshal(raw, &saved) != nil {
				releaseRead()
				return nil
			}
			p = &saved
		} else {
			select {
			case <-p.done:
			default:
				return nil
			}
		}
		if p.URL == "" || p.Error != "" {
			releaseRead()
			return nil
		}
		quarantined := false
		if prepared, ok := preparedPath(p.URL); ok && u.isBlocked(fileHealthKey(prepared)) {
			quarantined = true
		}
		if !quarantined && (time.Since(p.At) < stalePreparedAge || u.validPrepared(p.URL)) {
			releaseRead()
			return nil
		}
		u.mu.Lock()
		readCurrent := true
		if fromDisk {
			readCurrent = u.finishRecordReadLocked(id, read)
		}
		if _, busy := u.recordRemoving[id]; busy || u.fallbackPending[id] != nil {
			u.mu.Unlock()
			return nil
		}
		// Another request may have re-prepared it meanwhile (often to the same
		// path): only drop exactly the record that was checked. A write to the
		// same id invalidates the read generation; unrelated writes do not.
		if fromDisk {
			if u.streams[id] != nil {
				u.mu.Unlock()
				return nil
			}
			if !readCurrent {
				u.mu.Unlock()
				continue
			}
		} else if u.streams[id] != p {
			u.mu.Unlock()
			return nil
		}
		if p.FallbackAttempt != "" {
			// The one-shot fallback reservation must outlive the stale URL.
			// Turn the record into a definitive failure instead of deleting it,
			// otherwise a later preparation could walk to another provider.
			next := &preparedStream{
				Error:            errDeadRelease.Error(),
				Failure:          failureDead,
				At:               time.Now(),
				Target:           p.Target,
				Choice:           p.Choice,
				FallbackAttempt:  p.FallbackAttempt,
				FallbackConsumed: p.FallbackConsumed,
				FallbackSafe:     true,
				SkipBlock:        true,
				done:             make(chan struct{}),
			}
			close(next.done)
			u.trimFinishedLocked(1024)
			u.streams[id] = next
			if title := releaseTitleFromURL(p.URL); title != "" {
				u.evictPreparedLocked(title)
			}
			pending := u.queueRecordLocked(id, next)
			u.mu.Unlock()
			writeErr := u.writeRecord(pending)
			if writeErr != nil && !replacementCommitted(writeErr) {
				u.mu.Lock()
				if u.streams[id] == next {
					if fromDisk {
						delete(u.streams, id)
					} else {
						u.streams[id] = p
					}
				}
				u.mu.Unlock()
				return &prepareFailure{message: "Kunne ikke gemme klargøringen. Prøv igen.", skipBlock: true}
			}
			if fromDisk {
				u.mu.Lock()
				if u.streams[id] == next {
					delete(u.streams, id)
				}
				u.mu.Unlock()
			}
			if writeErr != nil {
				return &prepareFailure{message: "Kunne ikke gemme klargøringen. Prøv igen.", skipBlock: true}
			}
			logf("prepared file for %s is gone from the mount; preserving fallback reservation", id)
			return nil
		}
		ch, ok := u.beginRecordRemovalLocked(id)
		if !ok {
			u.mu.Unlock()
			return nil
		}
		delete(u.streams, id)
		if title := releaseTitleFromURL(p.URL); title != "" {
			u.evictPreparedLocked(title)
		}
		u.mu.Unlock()
		u.finishRecordRemoval(id, ch)
		logf("prepared file for %s is gone from the mount; preparing it again", id)
		return nil
	}
}

// trimFinishedLocked keeps fewer than limit preparations in memory by
// forgetting the oldest finished ones: their record stays on disk and is read
// again when the choice is played. Only preparations still running count
// against the limit, so a long pre-measuring run never turns a viewer's play
// into "too many preparations".
func (u *usenetService) trimFinishedLocked(limit int) {
	for len(u.streams) >= limit {
		oldest, at := "", time.Time{}
		for id, p := range u.streams {
			if u.fallbackPending[id] != nil || p.FallbackUnconfirmed {
				continue
			}
			select {
			case <-p.done:
				if oldest == "" || p.At.Before(at) {
					oldest, at = id, p.At
				}
			default:
			}
		}
		if oldest == "" {
			return
		}
		delete(u.streams, oldest)
	}
}
