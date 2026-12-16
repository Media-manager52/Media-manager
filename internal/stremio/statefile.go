package stremio

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"
)

// orderedFileWriter serializes whole-file snapshot writes. Callers capture a
// snapshot and a version under their state mutex, release it, and then call
// write. The write mutex keeps disk I/O outside the state lock, and the
// version check makes sure a slow writer can never replace newer state with an
// older snapshot.
type orderedFileWriter struct {
	mu      sync.Mutex
	seen    uint64
	written uint64
}

// write runs save unless a newer snapshot was already observed or this version
// was already written. A failed save leaves the version eligible for retry
// while still suppressing snapshots that are older than the failed attempt.
// snapshotRetrier retries a failed snapshot write asynchronously. Only a
// newer snapshot version can replace a pending closure, so a descheduled older
// writer cannot overwrite a newer failed snapshot's retry.
type snapshotRetrier struct {
	mu      sync.Mutex
	running bool
	version uint64
	pending func() error
	delays  []time.Duration
}

var defaultSnapshotRetryDelays = []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second}

func (r *snapshotRetrier) schedule(version uint64, fn func() error) {
	if fn == nil || version == 0 {
		return
	}
	r.mu.Lock()
	if version <= r.version {
		r.mu.Unlock()
		return
	}
	r.version = version
	r.pending = fn
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	go r.run()
}

func (r *snapshotRetrier) run() {
	for {
		r.mu.Lock()
		fn := r.pending
		r.pending = nil
		delays := r.delays
		if len(delays) == 0 {
			delays = defaultSnapshotRetryDelays
		}
		if fn == nil {
			r.running = false
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		var err error
		for _, delay := range delays {
			time.Sleep(delay)
			if err = fn(); err == nil {
				break
			}
		}
		if err != nil {
			logf("snapshot retry failed: %v", err)
		}
	}
}

func (w *orderedFileWriter) write(version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if version <= w.written || version < w.seen {
		return nil
	}
	w.seen = version
	if err := save(); err != nil {
		return err
	}
	w.written = version
	return nil
}

// writeConfirmed is write for destructive operations that may only report
// success when this snapshot, or a newer one, is actually durable. A newer
// version that was attempted and failed suppresses this older snapshot, but
// does not prove the requested change reached disk, so it returns an error.
func (w *orderedFileWriter) writeConfirmed(version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if version <= w.written {
		return nil
	}
	if version < w.seen {
		return errors.New("et nyere snapshot er endnu ikke gemt")
	}
	w.seen = version
	if err := save(); err != nil {
		return err
	}
	w.written = version
	return nil
}

// orderedKeyedFileWriter is the same idea for a family of files written
// through one owner: versions stay ordered per key, so writing one file never
// suppresses an older snapshot for a different file. mu guards only the short
// ordering bookkeeping; io serializes file operations so reserving a record
// never waits for a slow disk write.
type orderedKeyedFileWriter struct {
	mu     sync.Mutex
	io     sync.Mutex
	states map[string]orderedKeyedVersion
}

type orderedKeyedVersion struct {
	seen    uint64
	written uint64
	removed uint64
	pending int
}

func (w *orderedKeyedFileWriter) write(key string, version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	if w.states == nil {
		w.states = map[string]orderedKeyedVersion{}
	}
	state := w.states[key]
	if version <= state.written || version < state.seen {
		w.mu.Unlock()
		return nil
	}
	state.seen = version
	w.states[key] = state
	w.mu.Unlock()
	if err := save(); err != nil {
		return err
	}
	w.mu.Lock()
	state = w.states[key]
	if version > state.written {
		state.written = version
	}
	w.states[key] = state
	w.mu.Unlock()
	return nil
}

// reserve records a version before it is written so removeRecord can block any
// older snapshot that is still on its way to the disk. It never waits for disk
// I/O, so callers may reserve while holding a service lock.
func (w *orderedKeyedFileWriter) reserve(key string, version uint64) {
	if version == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.states == nil {
		w.states = map[string]orderedKeyedVersion{}
	}
	state := w.states[key]
	if version > state.seen {
		state.seen = version
	}
	state.pending++
	w.states[key] = state
}

// complete writes a reserved version and drops its ordering state once no
// reserved write remains. State entries therefore stay bounded by in-flight
// writes instead of growing with every record ID seen by the process.
func (w *orderedKeyedFileWriter) complete(key string, version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	state := w.states[key]
	if version <= state.written || version <= state.removed {
		if state.pending > 0 {
			state.pending--
		}
		w.storeKeyedLocked(key, state)
		w.mu.Unlock()
		return nil
	}
	// A newer reservation that has not completed yet is not proof that this
	// snapshot is durable. Serialize the save under io: if the newer write
	// already succeeded this version is skipped above, and if it failed this
	// version still reaches disk before returning success.
	if version > state.seen {
		state.seen = version
	}
	w.states[key] = state
	w.mu.Unlock()

	err := save()
	committed := replacementCommitted(err)
	if committed {
		// The replacement is visible to later ordering checks, but callers that
		// need a durable intent before external work must still see the failure.
		logf("choice record %s replaced but directory sync failed: %v", key, err)
	}

	w.mu.Lock()
	state = w.states[key]
	if state.pending > 0 {
		state.pending--
	}
	if (err == nil || committed) && version > state.written {
		state.written = version
	}
	w.storeKeyedLocked(key, state)
	w.mu.Unlock()
	return err
}

func (w *orderedKeyedFileWriter) storeKeyedLocked(key string, state orderedKeyedVersion) {
	if state.pending == 0 {
		delete(w.states, key)
		return
	}
	w.states[key] = state
}

// removeRecord deletes the file under the I/O lock and records a floor so
// reserved writes for older snapshots cannot recreate it. A newer record still
// writes because versions increase monotonically.
func (w *orderedKeyedFileWriter) removeRecord(key string, remove func() error) error {
	_, err := w.removeRecordIf(key, func() (bool, error) {
		if err := remove(); err != nil && !os.IsNotExist(err) {
			return false, err
		}
		return true, nil
	})
	return err
}

// removeRecordIf runs remove under the I/O lock and records the removal floor
// only when remove reports that a record was actually deleted. It lets
// conditional pruning revalidate under the same serialization as normal writes.
func (w *orderedKeyedFileWriter) removeRecordIf(key string, remove func() (bool, error)) (bool, error) {
	w.io.Lock()
	defer w.io.Unlock()
	removed, err := remove()
	if err != nil {
		return false, err
	}
	if !removed {
		return false, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if state, ok := w.states[key]; ok {
		if state.seen > state.removed {
			state.removed = state.seen
		}
		w.states[key] = state
	}
	return true, nil
}

func (w *orderedKeyedFileWriter) serialized(save func() error) error {
	w.io.Lock()
	defer w.io.Unlock()
	return save()
}

// writeJSONState marshals value and replaces path atomically with mode. It
// must be called without holding a service mutex.
func writeJSONState(path string, value any, mode os.FileMode) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, raw, mode)
}
