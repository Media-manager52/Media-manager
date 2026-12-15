package stremio

import (
	"encoding/json"
	"os"
	"sync"
)

// orderedFileWriter serializes whole-file snapshot writes. Callers capture a
// snapshot and a version under their state mutex, release it, and then call
// write. The write mutex keeps disk I/O outside the state lock, and the
// version check makes sure a slow writer can never replace newer state with an
// older snapshot.
type orderedFileWriter struct {
	mu      sync.Mutex
	version uint64
}

// write runs save for version unless a newer version was already written.
func (w *orderedFileWriter) write(version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if version <= w.version {
		return nil
	}
	w.version = version
	return save()
}

// orderedKeyedFileWriter is the same idea for a family of files written
// through one owner: versions stay ordered per key, so writing one file never
// suppresses an older snapshot for a different file.
type orderedKeyedFileWriter struct {
	mu      sync.Mutex
	written map[string]uint64
}

func (w *orderedKeyedFileWriter) write(key string, version uint64, save func() error) error {
	if version == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.written == nil {
		w.written = map[string]uint64{}
	}
	if version <= w.written[key] {
		return nil
	}
	w.written[key] = version
	return save()
}

func (w *orderedKeyedFileWriter) serialized(save func() error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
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
