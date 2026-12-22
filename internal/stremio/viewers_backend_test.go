package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryViewerBackend struct {
	mu                  sync.Mutex
	viewers             []Viewer
	sharedLinksDisabled bool
	imported            bool
	loadCalls           int
}

func (m *memoryViewerBackend) Load(context.Context) (ViewerState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadCalls++
	return ViewerState{
		Viewers:             append([]Viewer(nil), m.viewers...),
		SharedLinksDisabled: m.sharedLinksDisabled,
	}, nil
}

func (m *memoryViewerBackend) ImportLegacy(_ context.Context, state ViewerState) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.imported || len(m.viewers) > 0 {
		return 0, false, nil
	}
	m.imported = true
	m.viewers = append([]Viewer(nil), state.Viewers...)
	m.sharedLinksDisabled = state.SharedLinksDisabled
	return len(state.Viewers), true, nil
}

func (m *memoryViewerBackend) Add(_ context.Context, viewer Viewer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.viewers {
		if strings.EqualFold(existing.Name, viewer.Name) {
			return ErrViewerExists
		}
	}
	m.viewers = append(m.viewers, viewer)
	return nil
}

func (m *memoryViewerBackend) Update(_ context.Context, currentName string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (Viewer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i, existing := range m.viewers {
		if strings.EqualFold(existing.Name, currentName) {
			idx = i
		} else if newName != nil && strings.EqualFold(existing.Name, *newName) {
			return Viewer{}, ErrViewerExists
		}
	}
	if idx < 0 {
		return Viewer{}, ErrViewerNotFound
	}
	if newName != nil {
		m.viewers[idx].Name = *newName
	}
	if dolbyVision != nil {
		m.viewers[idx].DolbyVision = *dolbyVision
	}
	if device != nil {
		m.viewers[idx].Device = *device
	}
	if maxStreams != nil {
		m.viewers[idx].MaxConcurrentStreams = *maxStreams
	}
	if profile != nil {
		if addonProfile(m.viewers[idx].Profile) != addonProfile(*profile) {
			return Viewer{}, ErrViewerInvalid
		}
		m.viewers[idx].Profile = *profile
	}
	if expiresAt != nil {
		m.viewers[idx].ExpiresAt = nil
		if !expiresAt.IsZero() {
			at := *expiresAt
			m.viewers[idx].ExpiresAt = &at
		}
	}
	return m.viewers[idx], nil
}

func (m *memoryViewerBackend) UpdateLanguage(_ context.Context, currentName, language string) (Viewer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.viewers {
		if strings.EqualFold(m.viewers[i].Name, currentName) {
			m.viewers[i].Language = language
			return m.viewers[i], nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}

func (m *memoryViewerBackend) Rotate(_ context.Context, viewer Viewer) (Viewer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.viewers {
		if m.viewers[i].ID == viewer.ID {
			m.viewers[i].Token = viewer.Token
			return m.viewers[i], nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}

func (m *memoryViewerBackend) Remove(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, existing := range m.viewers {
		if strings.EqualFold(existing.Name, name) {
			m.viewers = append(m.viewers[:i], m.viewers[i+1:]...)
			return nil
		}
	}
	return ErrViewerNotFound
}

func (m *memoryViewerBackend) SetSharedLinksDisabled(_ context.Context, disabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sharedLinksDisabled = disabled
	return nil
}

// TestViewerBackendImportsLegacyJSONAndPreservesExactTokens proves a legacy
// viewers.json file is imported once with every viewer's exact token, profile,
// preferences and shared-link setting preserved, renamed to *.migrated.bak,
// and served via O(1) hash lookup without touching disk afterwards.
func TestViewerBackendImportsLegacyJSONAndPreservesExactTokens(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "viewers.json")
	createdAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	legacy := viewerFile{
		SharedLinksDisabled: true,
		Viewers: []Viewer{
			{Name: "Mor", Profile: "main", Token: strings.Repeat("a1", 24), CreatedAt: createdAt, DolbyVision: "yes", Device: "4k"},
			{Name: "Liv", Profile: "kids", Token: strings.Repeat("b2", 24), CreatedAt: createdAt, DolbyVision: "no", Device: "hd"},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	backend := &memoryViewerBackend{}
	store, err := newViewerStoreWithBackend(context.Background(), legacyPath, backend)
	if err != nil {
		t.Fatal(err)
	}

	// Legacy file is preserved as *.migrated.bak and original path is gone.
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy viewers.json should be renamed after import, stat err=%v", err)
	}
	if _, err := os.Stat(legacyPath + ".migrated.bak"); err != nil {
		t.Fatalf("backup viewers.json.migrated.bak missing: %v", err)
	}

	if store.sharedLinksEnabled() {
		t.Fatal("shared_links_disabled=true must be preserved from legacy file")
	}
	mor, ok := store.lookup(strings.Repeat("a1", 24))
	if !ok || mor.Name != "Mor" || mor.Profile != "main" || mor.DolbyVision != "yes" || mor.Device != "4k" {
		t.Fatalf("lookup(Mor) = %+v, %v", mor, ok)
	}
	// A kids address from before Børn and Unge were told apart included Unge.
	liv, ok := store.lookup(strings.Repeat("b2", 24))
	if !ok || liv.Name != "Liv" || liv.Profile != "teen" || liv.DolbyVision != "no" || liv.Device != "hd" {
		t.Fatalf("lookup(Liv) = %+v, %v", liv, ok)
	}
	if _, ok := store.lookup(strings.Repeat("c3", 24)); ok {
		t.Fatal("unknown token matched")
	}

	// End-to-end profile routing uses the backend-backed store cleanly.
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	handler, err := newProfileHandler(store, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	// Shared profile link is blocked because shared_links_disabled=true.
	if resp, _ := get(t, srv.URL+"/"+testToken+"/manifest.json"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled shared link returned %d, want 404", resp.StatusCode)
	}
	// Personal tokens continue working seamlessly.
	if resp, body := get(t, srv.URL+"/"+mor.Token+"/manifest.json"); resp.StatusCode != http.StatusOK || strings.Contains(body, testToken) {
		t.Fatalf("personal adult token manifest: %d", resp.StatusCode)
	}

	// Mutations update both backend and in-memory O(1) index immediately.
	far, err := store.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := store.lookup(far.Token); !ok || got.Name != "Far" {
		t.Fatalf("lookup(Far) after add = %+v, %v", got, ok)
	}
	updated, err := store.update("Far", ptr("Papa"), ptr("yes"), ptr("mobile"), nil, nil, nil)
	if err != nil || updated.Name != "Papa" || updated.Token != far.Token || updated.Device != "mobile" {
		t.Fatalf("update(Far) = %+v, %v", updated, err)
	}
	if got, ok := store.lookup(far.Token); !ok || got.Name != "Papa" || got.Device != "mobile" {
		t.Fatalf("lookup after rename = %+v, %v", got, ok)
	}
	if err := store.remove("Papa"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.lookup(far.Token); ok {
		t.Fatal("removed viewer token still resolved")
	}
	if err := store.setSharedLinksEnabled(true); err != nil {
		t.Fatal(err)
	}
	if resp, _ := get(t, srv.URL+"/"+testToken+"/manifest.json"); resp.StatusCode != http.StatusOK {
		t.Fatalf("re-enabled shared link returned %d, want 200", resp.StatusCode)
	}

	// Simulated restart with a stale viewers.json re-appearing must NOT duplicate or overwrite DB state.
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	restarted, err := newViewerStoreWithBackend(context.Background(), legacyPath, backend)
	if err != nil {
		t.Fatal(err)
	}
	if !restarted.sharedLinksEnabled() {
		t.Fatal("re-enabled shared_links_enabled was overwritten by stale legacy file")
	}
	if len(restarted.list()) != 2 {
		t.Fatalf("restarted viewers = %d, want 2", len(restarted.list()))
	}
}

func TestNewerViewerFileKeepsBoernAndEndedGuestPasses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "viewers.json")
	files := newViewerStore(path)
	child, err := files.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now().Add(-time.Hour)
	guest, err := files.add("Gæst", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.update("Gæst", nil, nil, nil, nil, nil, &ended); err != nil {
		t.Fatal(err)
	}
	store, err := newViewerStoreWithBackend(context.Background(), path, &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	if viewer, ok := store.lookup(child.Token); !ok || viewer.Profile != "kids" {
		t.Fatalf("a child without Unge got it when the viewers moved to the database: %+v %v", viewer, ok)
	}
	if viewer, ok := store.lookup(guest.Token); ok {
		t.Fatalf("an ended guest pass works again: %+v", viewer)
	}
	// Written before the version was: a teen in the file tells them apart too.
	older := viewerFile{Viewers: []Viewer{{Name: "A", Profile: "kids"}, {Name: "B", Profile: "teen"}}}
	if got := older.state().Viewers; got[0].Profile != "kids" || got[1].Profile != "teen" {
		t.Fatalf("%+v", got)
	}
}

// Without an encryption key the viewers stay in viewers.json, where Børn is
// without the teen section. An older file in use must keep it so when a key is
// added later and the viewers move to the database.
func TestOlderViewerFileInUseKeepsBoern(t *testing.T) {
	path := filepath.Join(t.TempDir(), "viewers.json")
	const file = `{"viewers":[{"name":"Barn","profile":"kids","token":"0123456789abcdef0123456789abcdef"}],"shared_links_disabled":true}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	const token = "0123456789abcdef0123456789abcdef"
	files, err := newViewerStoreWithBackend(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if viewer, ok := files.lookup(token); !ok || !viewer.noTeen() || files.sharedLinksEnabled() {
		t.Fatalf("the file in use: %+v %v shared=%v", viewer, ok, files.sharedLinksEnabled())
	}
	database, err := newViewerStoreWithBackend(t.Context(), path, &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	if viewer, ok := database.lookup(token); !ok || viewer.Profile != "kids" {
		t.Fatalf("Børn became %q when the viewers moved to the database (%v)", viewer.Profile, ok)
	}
	// Straight from a version without Unge, where every child had the section.
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	upgraded, err := newViewerStoreWithBackend(t.Context(), path, &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	if viewer, ok := upgraded.lookup(token); !ok || viewer.Profile != "teen" {
		t.Fatalf("an older child became %q on upgrade (%v)", viewer.Profile, ok)
	}
	// Nothing to mark, and nothing made up.
	empty := filepath.Join(t.TempDir(), "viewers.json")
	if _, err := newViewerStoreWithBackend(t.Context(), empty, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatalf("a viewer file appeared: %v", err)
	}
}
