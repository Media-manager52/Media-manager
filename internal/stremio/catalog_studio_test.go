package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const studioConfig = `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
  {"id":"film-a","name":"Populære"},{"id":"film-b","name":"Nye"},{"id":"film-off","name":"Slukket","enabled":false}]}]}`

func TestLintCatalogConfigFindsErrorsAndWarnings(t *testing.T) {
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"film-a": {}, "film-b": nil}}
	ids := make([]catalogSnapshotItem, 0, 12)
	for i := 0; i < 12; i++ {
		ids = append(ids, catalogSnapshotItem{ID: "tt" + strings.Repeat("1", i+1)})
	}
	snapshot.Catalogs["film-a"] = ids
	snapshot.Catalogs["film-b"] = ids[:11]
	lint := lintCatalogConfig([]byte(studioConfig), snapshot, false)
	if len(lint.Errors) != 0 || lint.Rows != 2 || len(lint.Warnings) != 1 || !strings.Contains(lint.Warnings[0], "næsten de samme titler") {
		t.Fatalf("lint = %+v", lint)
	}
	bad := `{"libraries":[{"id":"x","name":"X","type":"music","rows":[{"id":"r","name":"A"},{"id":"r","name":"B"},{"name":""}]}]}`
	lint = lintCatalogConfig([]byte(bad), nil, false)
	if len(lint.Errors) != 3 {
		t.Fatalf("errors = %v", lint.Errors)
	}
	if lint := lintCatalogConfig([]byte(`{`), nil, false); len(lint.Errors) != 1 {
		t.Fatalf("json errors = %v", lint.Errors)
	}
}

func TestPreviewCatalogRowShowsFirstTwelvePostersFromCurrentSnapshot(t *testing.T) {
	items := make([]catalogSnapshotItem, 0, 18)
	for i := 1; i <= 15; i++ {
		items = append(items, catalogSnapshotItem{
			ID: fmt.Sprintf("tt%d", i), Type: "movie", Name: fmt.Sprintf("Film %d", i),
			Poster: fmt.Sprintf("https://poster.example/%d.jpg", i), ReleaseInfo: "2025",
		})
	}
	items[1].Poster = ""
	items = append(items,
		catalogSnapshotItem{ID: "tt1", Type: "movie", Name: "Dublet"},
		catalogSnapshotItem{ID: "serie", Type: "series", Name: "Serie"},
	)
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"film-a":     items,
		"film-short": itemsWith("short", 8),
		"film-off":   itemsWith("off", 4),
	}}
	a := &addon{cfg: config{CatalogConfig: "catalogs.json"}}
	a.snapshot.Store(snapshot)
	server := &Server{profiles: []*addon{a}}
	raw := []byte(`{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"film-a","name":"Populære"},
		{"id":"film-short","name":"Kort","limit":3},
		{"id":"film-off","name":"Slukket","enabled":false},
		{"name":"Uden id"}]}]}`)

	preview, found, err := server.PreviewCatalogRow("main", raw, "film-a")
	if err != nil || !found {
		t.Fatalf("preview = %+v, %v, %v", preview, found, err)
	}
	if preview.TitleCount != 15 || len(preview.Titles) != 12 {
		t.Fatalf("preview = %+v", preview)
	}
	if got := preview.Titles[0]; got.Name != "Film 1" || got.Poster != "https://poster.example/1.jpg" || got.Year != "2025" {
		t.Fatalf("first = %+v", got)
	}
	if preview.Titles[1].Poster != "https://images.metahub.space/poster/medium/tt2/img" {
		t.Fatalf("fallback poster = %q", preview.Titles[1].Poster)
	}
	short, found, err := server.PreviewCatalogRow("main", raw, "film-short")
	if err != nil || !found || short.TitleCount != 3 || len(short.Titles) != 3 {
		t.Fatalf("short = %+v, %v, %v", short, found, err)
	}
	if off, found, err := server.PreviewCatalogRow("main", raw, "film-off"); err != nil || !found || len(off.Titles) != 4 {
		t.Fatalf("off = %+v, %v, %v", off, found, err)
	}
	generated, found, err := server.PreviewCatalogRow("main", raw, "film-uden-id")
	if err != nil || !found || generated.ID != "film-uden-id" || len(generated.Titles) != 0 || generated.Titles == nil {
		t.Fatalf("generated = %+v, %v, %v", generated, found, err)
	}
	if _, found, err := server.PreviewCatalogRow("main", raw, "unknown"); err != nil || found {
		t.Fatalf("unknown found=%v err=%v", found, err)
	}
	if _, _, err := server.PreviewCatalogRow("main", []byte(`{`), "film-a"); !errors.Is(err, ErrCatalogInvalid) {
		t.Fatalf("invalid err = %v", err)
	}
	if _, _, err := server.PreviewCatalogRow("kids", raw, "film-a"); !errors.Is(err, ErrCatalogMissing) {
		t.Fatalf("missing profile err = %v", err)
	}
}

func TestSaveCatalogConfigAppliesWithoutRestartAndKeepsBuiltinBytes(t *testing.T) {
	defaults := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	builtin := []byte("{\n\"libraries\": [{\"id\":\"film\",\"name\":\"Film\",\"type\":\"movie\",\"rows\":[{\"id\":\"film-a\",\"name\":\"Populære\"}]}]}\n")
	if err := os.MkdirAll(filepath.Join(defaults, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaults, "config", "catalogs.json"), builtin, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalogs.json")
	if err := os.WriteFile(path, builtin, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &addon{cfg: config{CatalogConfig: path}}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	a.catalogSet.Store(set)
	server := &Server{profiles: []*addon{a}, ctx: context.Background()}

	var kept []byte
	lint, err := server.SaveCatalogConfig("main", []byte(studioConfig), func(previous []byte) error { kept = previous; return nil })
	if err != nil || lint.Rows != 2 {
		t.Fatalf("save = %+v, %v", lint, err)
	}
	if string(kept) != string(builtin) {
		t.Fatal("previous settings not handed to audit")
	}
	if _, ok := a.cat().Lookup("film-b"); !ok {
		t.Fatal("new row not applied without restart")
	}
	// Settings with errors are refused and change nothing.
	if _, err := server.SaveCatalogConfig("main", []byte(`{"libraries":[]}`), func([]byte) error { t.Fatal("audit on invalid"); return nil }); !errors.Is(err, ErrCatalogInvalid) {
		t.Fatalf("invalid err = %v", err)
	}
	if _, ok := a.cat().Lookup("film-b"); !ok {
		t.Fatal("invalid save changed the settings")
	}
	// The built-in settings, even reformatted, are written byte for byte.
	if _, err := server.SaveCatalogConfig("main", []byte(`{"libraries":[{"rows":[{"name":"Populære","id":"film-a"}],"type":"movie","name":"Film","id":"film"}]}`), func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if written, _ := os.ReadFile(path); string(written) != string(builtin) {
		t.Fatalf("builtin not byte for byte: %s", written)
	}
}

func TestSaveCatalogConfigRefusesZeroRowsAndKeepsRowOrder(t *testing.T) {
	defaults := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	path := filepath.Join(t.TempDir(), "catalogs.json")
	previous := []byte(studioConfig)
	if err := os.WriteFile(path, previous, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &addon{cfg: config{CatalogConfig: path}}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	a.catalogSet.Store(set)
	server := &Server{profiles: []*addon{a}, ctx: context.Background()}

	audited := false
	zeroRows := []byte(`{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[]}]}`)
	lint, err := server.SaveCatalogConfig("main", zeroRows, func([]byte) error { audited = true; return nil })
	if !errors.Is(err, ErrCatalogInvalid) || len(lint.Errors) == 0 {
		t.Fatalf("zero rows save = %+v, %v", lint, err)
	}
	if audited {
		t.Fatal("zero rows save audited a previous version")
	}
	if written, _ := os.ReadFile(path); string(written) != string(previous) {
		t.Fatalf("zero rows save changed the file: %s", written)
	}

	reordered := []byte(`{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"film-b","name":"Nye"},{"id":"film-a","name":"Populære"}]}]}`)
	if _, err := server.SaveCatalogConfig("main", reordered, func(old []byte) error {
		if string(old) != string(previous) {
			t.Fatal("previous settings not handed to audit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved catalogConfigFile
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range saved.Libraries[0].Rows {
		got = append(got, row.ID)
	}
	if strings.Join(got, ",") != "film-b,film-a" {
		t.Fatalf("saved row order = %v", got)
	}
}

func TestCatalogConfigReportsRunningBuild(t *testing.T) {
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "catalogs.json")
	if err := os.WriteFile(path, []byte(studioConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &addon{cfg: config{CatalogConfig: path, CatalogSnapshot: filepath.Join(data, "main", "snapshot")}}
	server := &Server{profiles: []*addon{a}, ctx: context.Background()}
	cfg, err := server.CatalogConfig("main")
	if err != nil || cfg.Running {
		t.Fatalf("idle config = %+v, %v", cfg, err)
	}
	unlock, err := a.lockRefresh(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = server.CatalogConfig("main")
	if err != nil || !cfg.Running {
		t.Fatalf("running config = %+v, %v", cfg, err)
	}
	unlock()
	cfg, err = server.CatalogConfig("main")
	if err != nil || cfg.Running {
		t.Fatalf("finished config = %+v, %v", cfg, err)
	}
}
