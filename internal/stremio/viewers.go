package stremio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	ID        string    `json:"-"`
	Name      string    `json:"name"`
	Profile   string    `json:"profile"` // "main" (Voksen), "teen" (Unge) or "kids" (Børn)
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
	Viewers             []Viewer `json:"viewers"`
	SharedLinksDisabled bool     `json:"shared_links_disabled,omitempty"`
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
	imported, ran, err := store.backend.ImportLegacy(ctx, ViewerState(file))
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

func (store *viewerStore) saveListLocked(list []Viewer) error {
	return store.saveStateLocked(list, store.sharedLinksDisabled)
}

func (store *viewerStore) saveStateLocked(list []Viewer, sharedDisabled bool) error {
	raw, err := json.MarshalIndent(viewerFile{Viewers: list, SharedLinksDisabled: sharedDisabled}, "", "  ")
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

// ValidViewerProfile reports whether profile is a viewer profile: "main"
// (Voksen), "teen" (Unge) or "kids" (Børn).
func ValidViewerProfile(profile string) bool {
	return profile == "main" || profile == "teen" || profile == "kids"
}

// addonProfile is the addon a viewer profile opens: Unge and Børn share the
// kids addon; Børn leaves out its teen section (noTeen).
func addonProfile(profile string) string {
	if profile == "main" {
		return "main"
	}
	return "kids"
}

// noTeen reports whether a viewer's own address leaves out the teen section.
func (viewer Viewer) noTeen() bool { return viewer.Profile == "kids" }

type viewerKey struct{}

// requestViewer is the person (or the shared profile link) a request came
// through.
type requestViewer struct {
	ID      string
	Name    string // "" for the profile's shared link
	Profile string
	// ViewerProfile is the person's own profile ("main", "teen" or "kids");
	// empty on a shared profile link.
	ViewerProfile        string
	DolbyVision          string
	Device               string
	Language             string
	MaxConcurrentStreams int
}

func withViewer(ctx context.Context, viewer requestViewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, viewer)
}

func viewerFrom(ctx context.Context) requestViewer {
	viewer, _ := ctx.Value(viewerKey{}).(requestViewer)
	return viewer
}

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
