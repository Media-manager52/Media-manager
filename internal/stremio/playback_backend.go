package stremio

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// PlaybackBackend persists finished playback history in PostgreSQL when wired
// by cmd/media-manager. When nil, playbackTracker falls back to the legacy
// playback-history.json file.
type PlaybackBackend interface {
	LoadHistory(ctx context.Context, since time.Time, limit int) ([]PlaybackSession, error)
	ImportLegacyHistory(ctx context.Context, sessions []PlaybackSession) (imported int, ran bool, err error)
	UpsertHistory(ctx context.Context, session PlaybackSession) error
	RenameViewer(ctx context.Context, oldName, newName string) (int, error)
	ClearSharedHistory(ctx context.Context) (int, error)
	PruneHistory(ctx context.Context, keepAfter time.Time, maxRows int) error
}

const playbackBackendTimeout = 10 * time.Second

type playbackPersistOp struct {
	upsert    *PlaybackSession
	renameOld string
	renameNew string
	clearShr  bool
	pruneAt   *time.Time
}

type playbackPersistQueue struct {
	backend PlaybackBackend
	ch      chan playbackPersistOp
	done    chan struct{}
	once    sync.Once
}

func newPlaybackPersistQueue(backend PlaybackBackend) *playbackPersistQueue {
	q := &playbackPersistQueue{
		backend: backend,
		ch:      make(chan playbackPersistOp, 512),
		done:    make(chan struct{}),
	}
	go q.run()
	return q
}

func (q *playbackPersistQueue) run() {
	defer close(q.done)
	for op := range q.ch {
		q.exec(op)
	}
}

func (q *playbackPersistQueue) exec(op playbackPersistOp) {
	ctx, cancel := context.WithTimeout(context.Background(), playbackBackendTimeout)
	defer cancel()
	switch {
	case op.upsert != nil:
		if err := q.backend.UpsertHistory(ctx, *op.upsert); err != nil {
			logf("playback: save history session %s: %v", op.upsert.ID, err)
		}
	case op.renameOld != "" && op.renameNew != "":
		if _, err := q.backend.RenameViewer(ctx, op.renameOld, op.renameNew); err != nil {
			logf("playback: rename viewer in history: %v", err)
		}
	case op.clearShr:
		if _, err := q.backend.ClearSharedHistory(ctx); err != nil {
			logf("playback: clear shared history: %v", err)
		}
	case op.pruneAt != nil:
		if err := q.backend.PruneHistory(ctx, *op.pruneAt, playbackHistoryMax); err != nil {
			logf("playback: prune history: %v", err)
		}
	}
}

func (q *playbackPersistQueue) enqueue(op playbackPersistOp) {
	if q == nil {
		return
	}
	q.ch <- op
}

func (q *playbackPersistQueue) close() {
	if q == nil {
		return
	}
	q.once.Do(func() {
		close(q.ch)
		<-q.done
	})
}

// newRecordID generates an RFC 4122 UUIDv4 string using stdlib crypto/rand so
// internal/stremio stays free of internal/ dependencies.
func newRecordID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		now := time.Now().UnixNano()
		for i := range 8 {
			b[i] = byte(now >> (56 - 8*i))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// newPlaybackTrackerWithBackend opens a playback tracker backed by PostgreSQL
// (when backend is non-nil), performs a one-time idempotent import of any
// legacy playback-history.json file (renaming it to *.migrated.bak), and runs
// all persistence writes asynchronously outside tracker.mu.
func newPlaybackTrackerWithBackend(ctx context.Context, legacyPath string, backend PlaybackBackend) (*playbackTracker, error) {
	tracker := newPlaybackTracker(legacyPath)
	if backend == nil {
		return tracker, nil
	}
	tracker.backend = backend
	tracker.writer = newPlaybackPersistQueue(backend)
	if err := tracker.importLegacyHistory(ctx); err != nil {
		tracker.writer.close()
		return nil, fmt.Errorf("import legacy playback history: %w", err)
	}
	since := tracker.now().Add(-playbackHistoryKeep)
	history, err := backend.LoadHistory(ctx, since, playbackHistoryMax)
	if err != nil {
		tracker.writer.close()
		return nil, fmt.Errorf("load playback history: %w", err)
	}
	for i := range history {
		if history[i].RecordID == "" {
			history[i].RecordID = newRecordID()
		}
	}
	tracker.mu.Lock()
	tracker.history = history
	tracker.loaded = true
	tracker.mu.Unlock()
	return tracker, nil
}

func (tracker *playbackTracker) importLegacyHistory(ctx context.Context) error {
	if tracker.backend == nil || tracker.path == "" {
		return nil
	}
	raw, err := os.ReadFile(tracker.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read %s: %w", tracker.path, err)
	}
	var file struct {
		Sessions []PlaybackSession `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse %s: %w", tracker.path, err)
	}
	for i := range file.Sessions {
		if file.Sessions[i].RecordID == "" {
			file.Sessions[i].RecordID = newRecordID()
		}
	}
	imported, ran, err := tracker.backend.ImportLegacyHistory(ctx, file.Sessions)
	if err != nil {
		return err
	}
	if ran {
		logf("playback: imported %d history session(s) from %s into PostgreSQL", imported, filepath.Base(tracker.path))
		backupPath := tracker.path + ".migrated.bak"
		if err := os.Rename(tracker.path, backupPath); err != nil && !os.IsNotExist(err) {
			logf("playback: could not rename %s to %s after PostgreSQL import: %v", filepath.Base(tracker.path), filepath.Base(backupPath), err)
		}
	}
	return nil
}

// dispatchOpsLocked drains pending backend operations collected under tracker.mu.
// Callers MUST invoke dispatchOps after releasing tracker.mu so no DB I/O ever
// runs while holding the playback mutex.
func (tracker *playbackTracker) takePendingOpsLocked() []playbackPersistOp {
	if len(tracker.pendingOps) == 0 {
		return nil
	}
	ops := tracker.pendingOps
	tracker.pendingOps = nil
	return ops
}

func (tracker *playbackTracker) dispatchOps(ops []playbackPersistOp) {
	if tracker.writer == nil || len(ops) == 0 {
		return
	}
	for _, op := range ops {
		tracker.writer.enqueue(op)
	}
}
