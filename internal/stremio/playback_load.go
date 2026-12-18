package stremio

import (
	"context"
	"encoding/json"
	"os"
	"time"
)

func readHistorySessions(path string) ([]PlaybackSession, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var file struct {
		Sessions []PlaybackSession `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	return file.Sessions, nil
}

func (tracker *playbackTracker) applyLoadedHistoryLocked(sessions []PlaybackSession) {
	if len(tracker.history) > 0 {
		// Sessions that finished while the snapshot could not be read must
		// survive recovery instead of being replaced by the older file.
		pending := tracker.history
		tracker.history = sessions
		for i := len(pending) - 1; i >= 0; i-- {
			tracker.recordHistoryLocked(pending[i])
		}
		tracker.dirty = true
	} else {
		tracker.history = sessions
	}
	tracker.loaded = true
	tracker.loadErr = nil
	tracker.loadRetryAt = time.Time{}
}

func (tracker *playbackTracker) loadLocked() error {
	if tracker.loaded {
		return nil
	}
	if tracker.loadErr != nil && tracker.now().Before(tracker.loadRetryAt) {
		return tracker.loadErr
	}
	if tracker.path == "" {
		tracker.loaded = true
		tracker.loadErr = nil
		tracker.loadRetryAt = time.Time{}
		return nil
	}
	sessions, err := readHistorySessions(tracker.path)
	if err != nil {
		tracker.loadErr = err
		tracker.loadRetryAt = tracker.now().Add(playbackHistoryLoadRetry)
		return err
	}
	tracker.applyLoadedHistoryLocked(sessions)
	return nil
}

// loadHistoryForClear bounds the initial file read by ctx while keeping the
// tracker lock free for unrelated playback operations during slow I/O.
func (tracker *playbackTracker) lockContext(ctx context.Context) bool {
	if err := ctx.Err(); err != nil {
		return false
	}
	if tracker.mu.TryLock() {
		return true
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			if tracker.mu.TryLock() {
				return true
			}
		}
	}
}

func (tracker *playbackTracker) loadHistoryForClear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !tracker.lockContext(ctx) {
		return ctx.Err()
	}
	if tracker.loaded {
		tracker.mu.Unlock()
		return nil
	}
	if tracker.path == "" {
		tracker.loaded = true
		tracker.loadErr = nil
		tracker.loadRetryAt = time.Time{}
		tracker.mu.Unlock()
		return nil
	}
	path := tracker.path
	tracker.mu.Unlock()
	tracker.historyLoadMu.Lock()
	flight := tracker.historyLoad
	if flight == nil {
		flight = &historyLoadFlight{done: make(chan struct{})}
		tracker.historyLoad = flight
		go func() {
			sessions, err := readHistorySessions(path)
			flight.sessions = sessions
			flight.err = err
			close(flight.done)
		}()
	}
	tracker.historyLoadMu.Unlock()
	select {
	case <-flight.done:
		tracker.historyLoadMu.Lock()
		if tracker.historyLoad == flight {
			tracker.historyLoad = nil
		}
		tracker.historyLoadMu.Unlock()
		if !tracker.lockContext(ctx) {
			return ctx.Err()
		}
		if tracker.loaded {
			tracker.mu.Unlock()
			return nil
		}
		if flight.err != nil {
			tracker.loadErr = flight.err
			tracker.loadRetryAt = tracker.now().Add(playbackHistoryLoadRetry)
			tracker.mu.Unlock()
			return flight.err
		}
		tracker.applyLoadedHistoryLocked(flight.sessions)
		tracker.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (tracker *playbackTracker) lockClearGate(ctx context.Context) (chan struct{}, bool) {
	tracker.clearGateOnce.Do(func() {
		tracker.clearGate = make(chan struct{}, 1)
	})
	gate := tracker.clearGate
	select {
	case gate <- struct{}{}:
		return gate, true
	case <-ctx.Done():
		return nil, false
	}
}
