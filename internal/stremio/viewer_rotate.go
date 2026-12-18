package stremio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

// rotate gives a person a new address; the old one stops working at once.
// The person keeps their id, settings and history.
func (store *viewerStore) rotate(name string) (Viewer, error) {
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return Viewer{}, err
	}
	token := hex.EncodeToString(random)
	name = strings.TrimSpace(name)
	if store.backend != nil {
		store.writeMu.Lock()
		defer store.writeMu.Unlock()
		store.mu.RLock()
		var current Viewer
		found := false
		for _, viewer := range store.viewers {
			if strings.EqualFold(viewer.Name, name) {
				current, found = viewer, true
			}
		}
		store.mu.RUnlock()
		if !found {
			return Viewer{}, ErrViewerNotFound
		}
		current.Token = token
		ctx, cancel := context.WithTimeout(context.Background(), viewerBackendTimeout)
		defer cancel()
		updated, err := store.backend.Rotate(ctx, current)
		if err != nil {
			return Viewer{}, err
		}
		store.mu.Lock()
		next := make([]Viewer, 0, len(store.viewers))
		for _, viewer := range store.viewers {
			if viewer.ID == updated.ID {
				viewer = updated
			}
			next = append(next, viewer)
		}
		store.replaceStateLocked(next, store.sharedLinksDisabled)
		store.mu.Unlock()
		return updated, nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	next := append([]Viewer(nil), store.viewers...)
	for i := range next {
		if strings.EqualFold(next[i].Name, name) {
			next[i].Token = token
			if err := store.saveListLocked(next); err != nil {
				return Viewer{}, err
			}
			store.replaceStateLocked(next, store.sharedLinksDisabled)
			return next[i], nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}
