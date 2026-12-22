package stremio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnEditThatChangedNoTitlesDoesNotExcuseALaterOutage(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	full := snapshotJSON(map[string]int{"a": 30})
	os.WriteFile(next, []byte(full), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	hourAgo := time.Now().Add(-time.Hour)
	os.Chtimes(a.cfg.CatalogSnapshot, hourAgo, hourAgo)
	// The owner renames a row; the build after it finds the same titles.
	os.MkdirAll(filepath.Dir(a.cfg.CatalogConfig), 0o700)
	os.WriteFile(a.cfg.CatalogConfig, []byte(`{"renamed":true}`), 0o644)
	if !a.settingsNewerThan(a.cfg.CatalogSnapshot) {
		t.Fatal("the edit does not count as newer")
	}
	time.Sleep(10 * time.Millisecond)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if a.settingsNewerThan(a.cfg.CatalogSnapshot) {
		t.Fatal("the edit still counts as unanswered")
	}
	// Next night TMDB answers for 3 of 30 titles.
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 3})), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if raw, _ := os.ReadFile(a.cfg.CatalogSnapshot); string(raw) != full {
		t.Fatal("an outage replaced the catalogs")
	}
}

func TestCatalogsAreBuiltAtOnceWhenTheTMDBKeyIsSaved(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	for _, name := range []string{"TMDB_ACCESS_TOKEN", "TMDB_ACCESS_TOKEN_FILE", "STREMIO_TMDB_ACCESS_TOKEN", "STREMIO_TMDB_ACCESS_TOKEN_FILE"} {
		t.Setenv(name, "")
	}
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 3})), 0o644)
	var saved atomic.Value
	saved.Store("")
	secrets := Secrets{TMDBToken: func(context.Context) (string, error) { return saved.Load().(string), nil }}
	a := newAddon(config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json")}, nil, cinemeta{})
	server := &Server{profiles: []*addon{a}, secrets: secrets}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.runCatalogRefresh(ctx, secrets) }()
	defer func() { stop(); <-done }()

	wait := func(what string, ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ready(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	attempts := func() int {
		log, _ := os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
		return strings.Count(string(log), "== ")
	}
	missing := func() bool {
		profiles, err := server.CatalogProfiles(t.Context(), true)
		if err != nil || len(profiles) != 1 {
			t.Fatalf("%+v %v", profiles, err)
		}
		return profiles[0].MissingTMDB
	}
	outcome := func() string {
		profiles, err := server.CatalogProfiles(t.Context(), true)
		if err != nil || len(profiles) != 1 {
			t.Fatalf("%+v %v", profiles, err)
		}
		return profiles[0].Outcome
	}
	if !server.CatalogsMissTMDB(t.Context()) || !missing() {
		t.Fatal("the missing key is not reported")
	}
	// The first try has no key, and the next one is an hour away.
	a.wakeCatalog()
	wait("the first build never ran", func() bool { return attempts() == 1 })
	if _, err := os.Stat(a.cfg.CatalogSnapshot); err == nil {
		t.Fatal("built without a key")
	}
	if got := outcome(); got != "failed" {
		t.Fatalf("outcome without a key = %q", got)
	}
	saved.Store("website-key")
	if server.CatalogsMissTMDB(t.Context()) || missing() {
		t.Fatal("the saved key is still reported missing")
	}
	if got := outcome(); got == "failed" {
		t.Fatal("the try without a key still counts as a failed build")
	}
	server.TMDBChanged()
	wait("the catalogs waited after the key was saved", func() bool {
		_, err := os.Stat(a.cfg.CatalogSnapshot)
		return err == nil
	})
}

func TestSettingsSavedDuringABuildAreBuiltAfterIt(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"film-a": 3})), 0o644)
	a := newAddon(config{CatalogConfig: filepath.Join(data, "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}, nil, cinemeta{})
	server := &Server{profiles: []*addon{a}, ctx: t.Context()}
	unlock, err := a.lockRefresh(t.Context(), 0) // a build is running
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.SaveCatalogConfig("main", []byte(studioConfig), func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	unlock()
	select {
	case <-a.catalogWake:
	default:
		t.Fatal("the saved settings wait for the next night")
	}
	// An owner's own build also makes the schedule look again when it ends.
	if err := server.StartCatalog("main", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.catalogWake:
	case <-time.After(10 * time.Second):
		t.Fatal("no look after the owner's build")
	}
}

// A wake that came while the first catalog was being built (a key saved twice,
// an owner's own build) is answered right after it. The new catalog must be in
// use by then, or the same long build runs once more.
func TestFirstCatalogIsInUseWhenItsBuildEnds(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"film-a": 3})), 0o644)
	a := newAddon(config{CatalogConfig: filepath.Join(data, "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}, nil, cinemeta{})
	os.WriteFile(a.cfg.CatalogConfig, []byte(studioConfig), 0o644)
	if a.currentSnapshot() != nil {
		t.Fatal("a catalog before the first build")
	}
	a.refreshCatalog(t.Context(), catalogScript(), Secrets{})
	if a.currentSnapshot() == nil || len(a.currentSnapshot().Catalogs["film-a"]) != 3 {
		t.Fatal("the new catalog is not in use when its build ends")
	}
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"film-a": 4})), 0o644)
	a.refreshCatalog(t.Context(), catalogScript(), Secrets{})
	if got := len(a.currentSnapshot().Catalogs["film-a"]); got != 4 {
		t.Fatalf("titles in use after the second build = %d, want 4", got)
	}
}

func TestTheOwnersFirstBuildIsNotRepeated(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"film-a": 3})), 0o644)
	a := newAddon(config{CatalogConfig: filepath.Join(data, "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}, nil, cinemeta{})
	os.WriteFile(a.cfg.CatalogConfig, []byte(studioConfig), 0o644)
	server := &Server{profiles: []*addon{a}, ctx: t.Context()}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.runCatalogRefresh(ctx, Secrets{}) }()
	builds := func() int {
		raw, _ := os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
		return strings.Count(string(raw), " refresh main")
	}
	if err := server.StartCatalog("main", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); a.currentSnapshot() == nil && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // long enough for the schedule to look and build again
	stop()
	<-done
	if got := builds(); got != 1 {
		t.Fatalf("builds = %d, want 1", got)
	}
}
