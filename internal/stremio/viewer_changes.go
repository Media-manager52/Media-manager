package stremio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

func validViewerName(name string) bool {
	if name == "" || len([]rune(name)) > 40 || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "\n\r\t/\\")
}

func (store *viewerStore) add(name, profile string, expiresAt *time.Time) (Viewer, error) {
	name = strings.TrimSpace(name)
	if !validViewerName(name) || !ValidViewerProfile(profile) {
		return Viewer{}, ErrViewerInvalid
	}
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return Viewer{}, err
	}
	viewer := Viewer{Name: name, Profile: profile, Token: hex.EncodeToString(random), CreatedAt: time.Now().UTC(), ExpiresAt: expiresAt}
	if expiresAt != nil && !expiresAt.IsZero() {
		// A guest pass gets one stream unless the owner changes it.
		viewer.MaxConcurrentStreams = 1
	}
	if store.backend != nil {
		store.writeMu.Lock()
		defer store.writeMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), viewerBackendTimeout)
		defer cancel()
		viewer.ID = newRecordID()
		if err := store.backend.Add(ctx, viewer); err != nil {
			return Viewer{}, err
		}
		store.mu.Lock()
		next := append(append([]Viewer(nil), store.viewers...), viewer)
		store.replaceStateLocked(next, store.sharedLinksDisabled)
		store.mu.Unlock()
		return viewer, nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	for _, existing := range store.viewers {
		if strings.EqualFold(existing.Name, name) {
			return Viewer{}, ErrViewerExists
		}
	}
	next := sortViewers(append(append([]Viewer(nil), store.viewers...), viewer))
	if err := store.saveListLocked(next); err != nil {
		return Viewer{}, fmt.Errorf("save viewers: %w", err)
	}
	store.replaceStateLocked(next, store.sharedLinksDisabled)
	return viewer, nil
}

func (store *viewerStore) remove(name string) error {
	name = strings.TrimSpace(name)
	if store.backend != nil {
		store.writeMu.Lock()
		defer store.writeMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), viewerBackendTimeout)
		defer cancel()
		if err := store.backend.Remove(ctx, name); err != nil {
			return err
		}
		store.mu.Lock()
		next := make([]Viewer, 0, len(store.viewers))
		for _, existing := range store.viewers {
			if !strings.EqualFold(existing.Name, name) {
				next = append(next, existing)
			}
		}
		store.replaceStateLocked(next, store.sharedLinksDisabled)
		store.mu.Unlock()
		return nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	for i, existing := range store.viewers {
		if strings.EqualFold(existing.Name, name) {
			next := make([]Viewer, 0, len(store.viewers)-1)
			next = append(next, store.viewers[:i]...)
			next = append(next, store.viewers[i+1:]...)
			if err := store.saveListLocked(next); err != nil {
				return err
			}
			store.replaceStateLocked(next, store.sharedLinksDisabled)
			return nil
		}
	}
	return ErrViewerNotFound
}

// sharedLinksEnabled reports whether the profile-wide shared links are allowed.
func (store *viewerStore) sharedLinksEnabled() bool {
	if store == nil {
		return true
	}
	if store.backend != nil {
		store.mu.RLock()
		disabled := store.sharedLinksDisabled
		store.mu.RUnlock()
		return !disabled
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.reloadLocked()
	return !store.sharedLinksDisabled
}

// setSharedLinksEnabled turns the profile-wide shared links on or off while
// keeping every personal viewer token active.
func (store *viewerStore) setSharedLinksEnabled(enabled bool) error {
	disabled := !enabled
	if store.backend != nil {
		store.writeMu.Lock()
		defer store.writeMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), viewerBackendTimeout)
		defer cancel()
		if err := store.backend.SetSharedLinksDisabled(ctx, disabled); err != nil {
			return fmt.Errorf("save viewer settings: %w", err)
		}
		store.mu.Lock()
		store.sharedLinksDisabled = disabled
		store.mu.Unlock()
		return nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	if err := store.saveStateLocked(store.viewers, disabled); err != nil {
		return fmt.Errorf("save viewer settings: %w", err)
	}
	store.sharedLinksDisabled = disabled
	return nil
}
