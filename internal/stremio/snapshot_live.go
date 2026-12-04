package stremio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"time"
)

func (a *addon) currentSnapshot() *catalogSnapshot { return a.snapshot.Load() }

// Only the snapshot pointer changes. In-flight requests and prepared releases
// keep their profile state; catalog refresh never restarts movie playback.
// Both profiles reload: the nightly refresh rewrites their snapshot files.
func (a *addon) reloadSnapshot() error {
	if a.cfg.CatalogSnapshot == "" {
		return nil
	}
	raw, err := os.ReadFile(a.cfg.CatalogSnapshot)
	if err != nil {
		return err
	}
	stamp := fmt.Sprintf("%x", sha256.Sum256(raw))
	a.snapshotReloadMu.Lock()
	defer a.snapshotReloadMu.Unlock()
	if stamp == a.snapshotStamp {
		return nil
	}
	snapshot, err := parseCatalogSnapshot(raw, a.cfg.CatalogSnapshot)
	if err != nil {
		return err
	}
	a.snapshot.Store(snapshot)
	a.snapshotStamp = stamp
	a.collectionsMu.Lock()
	a.collectionsCache, a.collectionsUntil = nil, time.Time{}
	a.collectionsMu.Unlock()
	return nil
}

func (a *addon) watchCatalog(ctx context.Context) {
	if a.cfg.CatalogSnapshot == "" {
		return
	}
	// The snapshot loaded at startup counts as seen, so the first tick
	// doesn't reload it and empty the collections cache for nothing.
	if raw, err := os.ReadFile(a.cfg.CatalogSnapshot); err == nil && a.currentSnapshot() != nil {
		a.snapshotReloadMu.Lock()
		if a.snapshotStamp == "" {
			a.snapshotStamp = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		a.snapshotReloadMu.Unlock()
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.reloadSnapshot(); err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Printf("catalog refresh: keeping the previous snapshot: %v", err)
			}
		}
	}
}
