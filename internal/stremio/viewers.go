package stremio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Viewers are the people who watch through the addon. Each has an own token
// that opens the same profile (adult or kids) as the profile's token, so the
// playback dashboard can say who watches what. A viewer's token replaces the
// profile token in every address the addon hands out to that viewer, so
// playback requests carry it too.

// Viewer is one person with an own install address.
type Viewer struct {
	ID      string `json:"-"`
	Name    string `json:"name"`
	Profile string `json:"profile"` // "main" (Voksen), "teen" (Unge) or "kids" (Børn)
	// Token is empty when the saved address could not be read; the person
	// then needs a new one.
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
	// DolbyVision is whether the person's TV shows Dolby Vision: "yes",
	// "no" or "" (not known). See viewer_dolby_vision.go.
	DolbyVision string `json:"dolby_vision,omitempty"`
	Device      string `json:"device,omitempty"`
	// Language is the person's language preference: "danish_audio",
	// "danish_subtitles" or "" (no requirement). See viewer_language.go.
	Language             string `json:"language,omitempty"`
	MaxConcurrentStreams int    `json:"max_concurrent_streams,omitempty"`
	// ExpiresAt ends a guest pass: after it the address no longer works.
	// Nil keeps the address until the owner removes it.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// expired reports whether a guest pass has ended.
func (viewer Viewer) expired(now time.Time) bool {
	return viewer.ExpiresAt != nil && !now.Before(*viewer.ExpiresAt)
}

// ViewerState is the durable snapshot of all personal viewers and the
// addon-wide shared-link setting.
type ViewerState struct {
	Viewers             []Viewer
	SharedLinksDisabled bool
}

// ViewerBackend persists viewers in PostgreSQL when wired by cmd/media-manager.
// When nil, viewerStore falls back to the legacy viewers.json file.
type ViewerBackend interface {
	Load(ctx context.Context) (ViewerState, error)
	ImportLegacy(ctx context.Context, state ViewerState) (imported int, ran bool, err error)
	Add(ctx context.Context, viewer Viewer) error
	Update(ctx context.Context, currentName string, newName, dolbyVision, device *string, maxConcurrentStreams *int, profile *string, expiresAt *time.Time) (Viewer, error)
	Remove(ctx context.Context, name string) error
	// Rotate stores viewer's new token (viewer.ID identifies the person).
	Rotate(ctx context.Context, viewer Viewer) (Viewer, error)
	SetSharedLinksDisabled(ctx context.Context, disabled bool) error
}

// ViewerLanguageBackend persists the person's own language preference. It is
// optional so older test backends that only implement ViewerBackend keep
// compiling; production PostgreSQL implements it.
type ViewerLanguageBackend interface {
	UpdateLanguage(ctx context.Context, currentName, language string) (Viewer, error)
}

// ErrViewerExists and ErrViewerNotFound are returned by AddViewer and
// RemoveViewer.
var (
	ErrViewerExists   = errors.New("a viewer with that name already exists")
	ErrViewerNotFound = errors.New("no viewer with that name")
	ErrViewerInvalid  = errors.New("a viewer needs a name of 1-40 characters and the profile main or kids")
)

const viewerBackendTimeout = 10 * time.Second

type viewerStore struct {
	path    string
	backend ViewerBackend
	// support receives problem reports from Min side (nil: no button).
	support SupportBackend
	// healSupport runs the safe automatic step for a saved report (nil: off).
	healSupport func(ctx context.Context, report SupportReport, ticketID string, profile *addon)

	writeMu             sync.Mutex // serializes mutations without blocking hot token reads on DB I/O
	mu                  sync.RWMutex
	viewers             []Viewer
	byTokenHash         map[[32]byte]Viewer
	sharedLinksDisabled bool
	modTime             time.Time
	checkedAt           time.Time
}

type viewerFile struct {
	Version             int      `json:"version,omitempty"`
	Viewers             []Viewer `json:"viewers"`
	SharedLinksDisabled bool     `json:"shared_links_disabled,omitempty"`
}

// viewerFileVersion 2 tells Børn ("kids") and Unge ("teen") apart.
const viewerFileVersion = 2

// state is the file's content for PostgreSQL. A kids address from before the
// two were told apart always included the teen section, so it becomes Unge; a
// newer file's Børn stay Børn.
func (file viewerFile) state() ViewerState {
	viewers := append([]Viewer(nil), file.Viewers...)
	older := file.Version < viewerFileVersion && !slices.ContainsFunc(viewers, func(v Viewer) bool { return v.Profile == "teen" })
	for i := range viewers {
		if older && viewers[i].Profile == "kids" {
			viewers[i].Profile = "teen"
		}
	}
	return ViewerState{Viewers: viewers, SharedLinksDisabled: file.SharedLinksDisabled}
}

func newViewerStore(path string) *viewerStore {
	return &viewerStore{path: path, byTokenHash: map[[32]byte]Viewer{}}
}

// newViewerStoreWithBackend opens a viewer store backed by PostgreSQL (when
// backend is non-nil) and performs a one-time idempotent import of any legacy
// viewers.json file at legacyPath, renaming it to *.migrated.bak after import.
func newViewerStoreWithBackend(ctx context.Context, legacyPath string, backend ViewerBackend) (*viewerStore, error) {
	store := newViewerStore(legacyPath)
	if backend == nil {
		store.markFileInUse()
		return store, nil
	}
	store.backend = backend
	if err := store.importLegacyFile(ctx); err != nil {
		return nil, fmt.Errorf("import legacy viewers: %w", err)
	}
	state, err := backend.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load viewers: %w", err)
	}
	store.mu.Lock()
	store.replaceStateLocked(state.Viewers, state.SharedLinksDisabled)
	store.mu.Unlock()
	return store, nil
}

func (store *viewerStore) importLegacyFile(ctx context.Context) error {
	if store.backend == nil || store.path == "" {
		return nil
	}
	raw, err := os.ReadFile(store.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read %s: %w", store.path, err)
	}
	var file viewerFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse %s: %w", store.path, err)
	}
	imported, ran, err := store.backend.ImportLegacy(ctx, file.state())
	if err != nil {
		return err
	}
	if ran {
		logf("viewers: imported %d personal viewer(s) from %s into PostgreSQL", imported, filepath.Base(store.path))
		backupPath := store.path + ".migrated.bak"
		if err := os.Rename(store.path, backupPath); err != nil && !os.IsNotExist(err) {
			logf("viewers: could not rename %s to %s after PostgreSQL import: %v", filepath.Base(store.path), filepath.Base(backupPath), err)
		}
	}
	return nil
}

func buildTokenIndex(list []Viewer) map[[32]byte]Viewer {
	index := make(map[[32]byte]Viewer, len(list))
	for _, viewer := range list {
		if viewer.Token == "" {
			continue
		}
		index[sha256.Sum256([]byte(viewer.Token))] = viewer
	}
	return index
}

func sortViewers(list []Viewer) []Viewer {
	next := append([]Viewer(nil), list...)
	sort.SliceStable(next, func(i, j int) bool {
		return strings.ToLower(next[i].Name) < strings.ToLower(next[j].Name)
	})
	return next
}

func (store *viewerStore) replaceStateLocked(list []Viewer, sharedDisabled bool) {
	sorted := sortViewers(list)
	store.viewers = sorted
	store.byTokenHash = buildTokenIndex(sorted)
	store.sharedLinksDisabled = sharedDisabled
}
