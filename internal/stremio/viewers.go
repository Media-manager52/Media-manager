package stremio

import (
	"context"
	"crypto/rand"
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
	Name      string    `json:"name"`
	Profile   string    `json:"profile"` // "main" or "kids"
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
	// DolbyVision is whether the person's TV shows Dolby Vision: "yes",
	// "no" or "" (not known). See viewer_dolby_vision.go.
	DolbyVision string `json:"dolby_vision,omitempty"`
}

// ErrViewerExists and ErrViewerNotFound are returned by AddViewer and
// RemoveViewer.
var (
	ErrViewerExists   = errors.New("a viewer with that name already exists")
	ErrViewerNotFound = errors.New("no viewer with that name")
	ErrViewerInvalid  = errors.New("a viewer needs a name of 1-40 characters and the profile main or kids")
)

type viewerStore struct {
	path string

	mu                  sync.Mutex
	viewers             []Viewer
	sharedLinksDisabled bool
	modTime             time.Time
	checkedAt           time.Time
}

type viewerFile struct {
	Viewers             []Viewer `json:"viewers"`
	SharedLinksDisabled bool     `json:"shared_links_disabled,omitempty"`
}

func newViewerStore(path string) *viewerStore {
	return &viewerStore{path: path}
}

// list returns the viewers, re-reading the file at most every two seconds
// when it changed on disk.
func (store *viewerStore) list() []Viewer {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.reloadLocked()
	return append([]Viewer(nil), store.viewers...)
}

func (store *viewerStore) reloadLocked() {
	if time.Since(store.checkedAt) < 2*time.Second && !store.checkedAt.IsZero() {
		return
	}
	store.checkedAt = time.Now()
	info, err := os.Stat(store.path)
	if err != nil {
		if os.IsNotExist(err) {
			store.viewers, store.sharedLinksDisabled, store.modTime = nil, false, time.Time{}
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
	store.viewers, store.sharedLinksDisabled, store.modTime = file.Viewers, file.SharedLinksDisabled, info.ModTime()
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

// lookup finds the viewer a token belongs to.
func (store *viewerStore) lookup(token string) (Viewer, bool) {
	if token == "" {
		return Viewer{}, false
	}
	found, ok := Viewer{}, false
	for _, viewer := range store.list() {
		if subtle.ConstantTimeCompare([]byte(token), []byte(viewer.Token)) == 1 {
			found, ok = viewer, true
		}
	}
	return found, ok
}

func validViewerName(name string) bool {
	if name == "" || len([]rune(name)) > 40 || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "\n\r\t/\\")
}

func (store *viewerStore) add(name, profile string) (Viewer, error) {
	name = strings.TrimSpace(name)
	if !validViewerName(name) || (profile != "main" && profile != "kids") {
		return Viewer{}, ErrViewerInvalid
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
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return Viewer{}, err
	}
	viewer := Viewer{Name: name, Profile: profile, Token: hex.EncodeToString(random), CreatedAt: time.Now().UTC()}
	next := append(append([]Viewer(nil), store.viewers...), viewer)
	sort.SliceStable(next, func(i, j int) bool {
		return strings.ToLower(next[i].Name) < strings.ToLower(next[j].Name)
	})
	if err := store.saveListLocked(next); err != nil {
		return Viewer{}, fmt.Errorf("save viewers: %w", err)
	}
	store.viewers = next
	return viewer, nil
}

// rename gives a viewer a new name; the token, and so the address, stays.
func (store *viewerStore) rename(name, newName string) (Viewer, error) {
	newName = strings.TrimSpace(newName)
	if !validViewerName(newName) {
		return Viewer{}, ErrViewerInvalid
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	index := -1
	for i, existing := range store.viewers {
		if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
			index = i
		} else if strings.EqualFold(existing.Name, newName) {
			return Viewer{}, ErrViewerExists
		}
	}
	if index < 0 {
		return Viewer{}, ErrViewerNotFound
	}
	next := append([]Viewer(nil), store.viewers...)
	next[index].Name = newName
	renamed := next[index]
	sort.SliceStable(next, func(i, j int) bool {
		return strings.ToLower(next[i].Name) < strings.ToLower(next[j].Name)
	})
	if err := store.saveListLocked(next); err != nil {
		return Viewer{}, fmt.Errorf("save viewers: %w", err)
	}
	store.viewers = next
	return renamed, nil
}

func (store *viewerStore) remove(name string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	for i, existing := range store.viewers {
		if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
			next := make([]Viewer, 0, len(store.viewers)-1)
			next = append(next, store.viewers[:i]...)
			next = append(next, store.viewers[i+1:]...)
			if err := store.saveListLocked(next); err != nil {
				return err
			}
			store.viewers = next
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
	store.mu.Lock()
	defer store.mu.Unlock()
	store.reloadLocked()
	return !store.sharedLinksDisabled
}

// setSharedLinksEnabled turns the profile-wide shared links on or off while
// keeping every personal viewer token active.
func (store *viewerStore) setSharedLinksEnabled(enabled bool) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	disabled := !enabled
	if err := store.saveStateLocked(store.viewers, disabled); err != nil {
		return fmt.Errorf("save viewer settings: %w", err)
	}
	store.sharedLinksDisabled = disabled
	return nil
}

type viewerKey struct{}

// requestViewer is the person (or the shared profile link) a request came
// through.
type requestViewer struct {
	Name        string // "" for the profile's shared link
	Profile     string
	DolbyVision string
}

func withViewer(ctx context.Context, viewer requestViewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, viewer)
}

func viewerFrom(ctx context.Context) requestViewer {
	viewer, _ := ctx.Value(viewerKey{}).(requestViewer)
	return viewer
}
