package stremio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ReleaseHealthEntry is one durable blocked, dead or probed release decision.
type ReleaseHealthEntry struct {
	Profile      string
	HealthKey    string
	Status       string // "blocked", "dead" or "probed"
	Indexer      string
	ReleaseTitle string
	RecordedAt   time.Time
	ExpiresAt    time.Time
}

// ReleaseHealthBackend persists Usenet release health in PostgreSQL when wired
// by cmd/media-manager. When nil, usenetService falls back to release-health.json.
type ReleaseHealthBackend interface {
	Load(ctx context.Context, profile string, now time.Time) ([]ReleaseHealthEntry, error)
	ImportLegacy(ctx context.Context, profile string, entries []ReleaseHealthEntry) (imported int, ran bool, err error)
	Upsert(ctx context.Context, entry ReleaseHealthEntry) error
	Delete(ctx context.Context, profile, healthKey string) error
}

const healthBackendTimeout = 10 * time.Second

type healthPersistOp struct {
	upsert *ReleaseHealthEntry
	delKey string
}

type healthPersistQueue struct {
	backend ReleaseHealthBackend
	profile string
	ch      chan healthPersistOp
	done    chan struct{}
	once    sync.Once
}

func newHealthPersistQueue(backend ReleaseHealthBackend, profile string) *healthPersistQueue {
	q := &healthPersistQueue{
		backend: backend,
		profile: profile,
		ch:      make(chan healthPersistOp, 512),
		done:    make(chan struct{}),
	}
	go q.run()
	return q
}

func (q *healthPersistQueue) run() {
	defer close(q.done)
	for op := range q.ch {
		ctx, cancel := context.WithTimeout(context.Background(), healthBackendTimeout)
		switch {
		case op.upsert != nil:
			if err := q.backend.Upsert(ctx, *op.upsert); err != nil {
				logf("release health: save %s (%s): %v", op.upsert.Status, q.profile, err)
			}
		case op.delKey != "":
			if err := q.backend.Delete(ctx, q.profile, op.delKey); err != nil {
				logf("release health: delete (%s): %v", q.profile, err)
			}
		}
		cancel()
	}
}

func (q *healthPersistQueue) enqueue(op healthPersistOp) {
	if q == nil {
		return
	}
	q.ch <- op
}

func (q *healthPersistQueue) close() {
	if q == nil {
		return
	}
	q.once.Do(func() {
		close(q.ch)
		<-q.done
	})
}

func (u *usenetService) healthProfile() string {
	if u.a != nil && u.a.cfg.KidsMode {
		return "kids"
	}
	return "main"
}

func (u *usenetService) loadHealthFromBackend() bool {
	if u.healthBackend == nil {
		return false
	}
	profile := u.healthProfile()
	ctx, cancel := context.WithTimeout(context.Background(), healthBackendTimeout)
	defer cancel()

	// Import any legacy release-health.json once before loading from PostgreSQL.
	if u.healthPath != "" {
		if raw, err := os.ReadFile(u.healthPath); err == nil {
			var data struct {
				Version int                  `json:"version"`
				Blocked map[string]time.Time `json:"blocked"`
				Dead    map[string]time.Time `json:"dead"`
				Probed  map[string]time.Time `json:"probed"`
			}
			if json.Unmarshal(raw, &data) == nil && data.Version >= healthVersion {
				now := time.Now().UTC()
				byKey := map[string]ReleaseHealthEntry{}
				for key, at := range data.Probed {
					if strings.Count(key, "|") >= 3 && now.Sub(at) < probedReleaseTTL {
						byKey[key] = ReleaseHealthEntry{Profile: profile, HealthKey: key, Status: "probed", RecordedAt: at.UTC(), ExpiresAt: at.UTC().Add(probedReleaseTTL)}
					}
				}
				for key, at := range data.Blocked {
					if (strings.Count(key, "|") >= 3 || strings.HasPrefix(key, fileHealthPrefix)) && now.Sub(at) < blockedReleaseTTL {
						byKey[key] = ReleaseHealthEntry{Profile: profile, HealthKey: key, Status: "blocked", RecordedAt: at.UTC(), ExpiresAt: at.UTC().Add(blockedReleaseTTL)}
					}
				}
				for key, at := range data.Dead {
					if strings.Count(key, "|") >= 3 && now.Sub(at) < deadReleaseTTL {
						byKey[key] = ReleaseHealthEntry{Profile: profile, HealthKey: key, Status: "dead", RecordedAt: at.UTC(), ExpiresAt: at.UTC().Add(deadReleaseTTL)}
					}
				}
				entries := make([]ReleaseHealthEntry, 0, len(byKey))
				for _, e := range byKey {
					entries = append(entries, e)
				}
				imported, ran, err := u.healthBackend.ImportLegacy(ctx, profile, entries)
				if err != nil {
					logf("release health: legacy import (%s) failed: %v", profile, err)
				} else if ran {
					logf("release health: imported %d record(s) from %s (%s) into PostgreSQL", imported, filepath.Base(u.healthPath), profile)
					backupPath := u.healthPath + ".migrated.bak"
					if err := os.Rename(u.healthPath, backupPath); err != nil && !os.IsNotExist(err) {
						logf("release health: could not rename %s to %s: %v", filepath.Base(u.healthPath), filepath.Base(backupPath), err)
					}
				}
			}
		}
	}

	entries, err := u.healthBackend.Load(ctx, profile, time.Now().UTC())
	if err != nil {
		logf("release health: load from PostgreSQL (%s) failed: %v", profile, err)
		return false
	}
	for _, entry := range entries {
		switch entry.Status {
		case "dead":
			u.dead[entry.HealthKey] = entry.RecordedAt
		case "blocked":
			u.blocked[entry.HealthKey] = entry.RecordedAt
		case "probed":
			u.probed[entry.HealthKey] = entry.RecordedAt
		}
	}
	for key := range u.blocked {
		delete(u.probed, key)
	}
	for key := range u.dead {
		delete(u.probed, key)
	}
	return true
}

func (u *usenetService) persistHealthUpsert(key, status, indexer, title string, recordedAt time.Time, ttl time.Duration) {
	if u.healthWriter == nil || key == "" {
		return
	}
	entry := ReleaseHealthEntry{
		Profile:      u.healthProfile(),
		HealthKey:    key,
		Status:       status,
		Indexer:      indexer,
		ReleaseTitle: title,
		RecordedAt:   recordedAt.UTC(),
		ExpiresAt:    recordedAt.UTC().Add(ttl),
	}
	u.healthWriter.enqueue(healthPersistOp{upsert: &entry})
}

func (u *usenetService) persistHealthDelete(key string) {
	if u.healthWriter == nil || key == "" {
		return
	}
	u.healthWriter.enqueue(healthPersistOp{delKey: key})
}

func (u *usenetService) flushHealth() {
	if u != nil && u.healthWriter != nil {
		u.healthWriter.close()
	}
}
