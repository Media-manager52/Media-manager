package stremio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const stateRecordPruneInterval = time.Hour

// persistReadyChoice stores only a verified local path, never a new preparation
// intent. Its state is the same durable record prepare reads after a restart.
func (u *usenetService) persistReadyChoice(id, raw string, t target, info ...choiceInfo) error {
	prepared, ok := preparedPath(raw)
	if !releaseIDPattern.MatchString(id) || !ok || !u.validPrepared(prepared) {
		return errors.New("invalid ready stream")
	}
	u.mu.Lock()
	// A concurrent playback check may have rejected the file since lookup.
	if u.blockedLocked(fileHealthKey(prepared)) {
		u.mu.Unlock()
		return errors.New("unhealthy ready stream")
	}
	old := u.streams[id]
	if old != nil {
		select {
		case <-old.done:
		default:
			u.mu.Unlock()
			return errors.New("stream preparation is still running")
		}
		// A choice that gained (or changed) its measurement is saved again:
		// after a restart it must still play the measured upload.
		sameChoice := len(info) == 0 || old.Choice != nil && old.Choice.Measured == info[0].measured && old.Choice.MeasuredPath == info[0].measuredPath && old.Choice.Resolution == info[0].resolution && old.Choice.NeedsDolbyVision == info[0].needsDolbyVision
		if old.Error == "" && old.URL == prepared && old.Target != nil && *old.Target == t && time.Since(old.At) < time.Hour && sameChoice {
			u.mu.Unlock()
			return nil
		}
	}
	p := &preparedStream{URL: prepared, At: time.Now(), Target: &t, done: make(chan struct{})}
	if len(info) > 0 {
		p.Choice = storeChoice(info[0])
	}
	// Listing ready copies must not fill the in-flight preparation cache.
	// Replace completed records instead of mutating values other requests read.
	// Register the record while its write runs so a concurrent prepare waits
	// for the saved answer; a listing-only copy is dropped again below.
	registered := u.streams != nil
	if registered {
		u.streams[id] = p
	}
	pending := u.queueRecordLocked(id, p)
	shouldPrune := u.lastPrune.IsZero() || time.Since(u.lastPrune) >= stateRecordPruneInterval
	if shouldPrune {
		u.lastPrune = time.Now()
	}
	u.mu.Unlock()
	if err := u.writeRecord(pending); err != nil {
		u.mu.Lock()
		if registered && u.streams[id] == p {
			if old != nil {
				u.streams[id] = old
			} else {
				delete(u.streams, id)
			}
		}
		p.Error = err.Error()
		close(p.done)
		u.mu.Unlock()
		return err
	}
	close(p.done)
	if registered && old == nil {
		u.mu.Lock()
		if u.streams[id] == p {
			delete(u.streams, id)
		}
		u.mu.Unlock()
	}
	if shouldPrune {
		u.pruneExpiredStateRecords()
	}
	return nil
}

// pruneExpiredStateRecords removes stale per-choice UUID files from
// UsenetStateDir at runtime so long-lived processes do not grow unbounded.
func (u *usenetService) pruneExpiredStateRecords() {
	if u == nil || u.a == nil || u.a.cfg.UsenetStateDir == "" {
		return
	}
	entries, err := os.ReadDir(u.a.cfg.UsenetStateDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !releaseIDPattern.MatchString(id) {
			continue
		}
		fi, err := entry.Info()
		if err != nil || !fi.ModTime().Before(cutoff) {
			continue
		}
		u.mu.Lock()
		active := u.streams[id] != nil
		u.mu.Unlock()
		if active {
			continue
		}
		targetPath := filepath.Join(u.a.cfg.UsenetStateDir, entry.Name())
		raw, err := os.ReadFile(targetPath)
		if err != nil {
			continue
		}
		var p preparedStream
		if json.Unmarshal(raw, &p) != nil || (p.URL == "" && p.Error == "") || time.Since(p.At) <= 24*time.Hour {
			continue
		}
		_ = os.Remove(targetPath)
	}
}
