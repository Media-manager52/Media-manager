package stremio

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// list returns the viewers, re-reading viewers.json at most every two seconds
// when running in file-backed fallback mode.
func (store *viewerStore) list() []Viewer {
	if store.backend != nil {
		store.mu.RLock()
		out := append([]Viewer(nil), store.viewers...)
		store.mu.RUnlock()
		return out
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.reloadLocked()
	return append([]Viewer(nil), store.viewers...)
}

func (store *viewerStore) reloadLocked() {
	if store.backend != nil {
		return
	}
	if time.Since(store.checkedAt) < 2*time.Second && !store.checkedAt.IsZero() {
		return
	}
	store.checkedAt = time.Now()
	info, err := os.Stat(store.path)
	if err != nil {
		if os.IsNotExist(err) {
			store.viewers, store.byTokenHash, store.sharedLinksDisabled, store.modTime = nil, map[[32]byte]Viewer{}, false, time.Time{}
		}
		return
	}
	if info.ModTime().Equal(store.modTime) {
		return
	}
	raw, err := os.ReadFile(store.path)
	if err != nil {
		return
	}
	var file viewerFile
	if json.Unmarshal(raw, &file) != nil {
		return
	}
	store.viewers = file.Viewers
	store.byTokenHash = buildTokenIndex(file.Viewers)
	store.sharedLinksDisabled = file.SharedLinksDisabled
	store.modTime = info.ModTime()
}

// markFileInUse writes the version into an older viewers.json that is served as
// it is, without an encryption key. Its Børn are without the teen section from
// here on, and stay so when a key later moves the viewers to PostgreSQL.
func (store *viewerStore) markFileInUse() {
	raw, err := os.ReadFile(store.path)
	if err != nil {
		return
	}
	var file viewerFile
	if json.Unmarshal(raw, &file) != nil || file.Version >= viewerFileVersion {
		return
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.saveStateLocked(file.Viewers, file.SharedLinksDisabled); err != nil {
		logf("viewers: %v", err)
	}
	store.modTime, store.checkedAt = time.Time{}, time.Time{} // read on the next lookup
}

func (store *viewerStore) saveListLocked(list []Viewer) error {
	return store.saveStateLocked(list, store.sharedLinksDisabled)
}

func (store *viewerStore) saveStateLocked(list []Viewer, sharedDisabled bool) error {
	raw, err := json.MarshalIndent(viewerFile{Version: viewerFileVersion, Viewers: list, SharedLinksDisabled: sharedDisabled}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
		return err
	}
	temporary := store.path + ".tmp"
	if err := os.WriteFile(temporary, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, store.path); err != nil {
		return err
	}
	if info, err := os.Stat(store.path); err == nil {
		store.modTime = info.ModTime()
	}
	store.checkedAt = time.Now()
	return nil
}

// lookup finds the viewer a token belongs to in O(1) via SHA-256 hash lookup
// followed by constant-time verification against the matched token.
func (store *viewerStore) lookup(token string) (Viewer, bool) {
	if token == "" {
		return Viewer{}, false
	}
	sum := sha256.Sum256([]byte(token))
	if store.backend != nil {
		store.mu.RLock()
		viewer, ok := store.byTokenHash[sum]
		store.mu.RUnlock()
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(viewer.Token)) != 1 || viewer.expired(time.Now()) {
			return Viewer{}, false
		}
		return viewer, true
	}
	store.mu.Lock()
	store.reloadLocked()
	viewer, ok := store.byTokenHash[sum]
	store.mu.Unlock()
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(viewer.Token)) != 1 || viewer.expired(time.Now()) {
		return Viewer{}, false
	}
	return viewer, true
}
