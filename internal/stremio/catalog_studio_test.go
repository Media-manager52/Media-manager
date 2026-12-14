package stremio

import (
	"context"
	"errors"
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
