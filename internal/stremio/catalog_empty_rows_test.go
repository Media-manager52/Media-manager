package stremio

import (
	"os"
	"path/filepath"
	"testing"
)

func snapshotCatalogSet(t *testing.T, raw string) *catalogSet {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalogs.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatalf("loadCatalogSet: %v", err)
	}
	return set
}

func TestSnapshotManifestHidesRowsWithoutTitlesUntilTheyReturn(t *testing.T) {
	set := snapshotCatalogSet(t, `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"film-popular","name":"Populære"},
		{"id":"film-empty","name":"Tom"},
		{"id":"film-wrong-type","name":"Forkert"}]}]}`)
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"film-popular":    {{ID: "tt1", Type: "movie", Name: "One"}},
		"film-empty":      {},
		"film-wrong-type": {{ID: "tt2", Type: "series", Name: "Serie"}},
	}}
	a := &addon{}
	a.catalogSet.Store(set)
	a.snapshot.Store(snapshot)

	if !a.snapshotCatalogHasTitles("film-popular") {
		t.Fatal("a row with titles was hidden")
	}
	if a.snapshotCatalogHasTitles("film-empty") {
		t.Fatal("an empty row was visible in the manifest")
	}
	if a.snapshotCatalogHasTitles("film-wrong-type") {
		t.Fatal("a row without titles of its own type was visible in the manifest")
	}
	if !a.snapshotCatalogServed("film-empty") {
		t.Fatal("an empty configured row should be served from the snapshot, not the library")
	}

	snapshot.Catalogs["film-empty"] = []catalogSnapshotItem{{ID: "tt3", Type: "movie", Name: "Three"}}
	if !a.snapshotCatalogHasTitles("film-empty") {
		t.Fatal("a row did not return to the manifest when it got titles again")
	}
}

func TestCatalogLinterReportsRowsHiddenAsEmpty(t *testing.T) {
	raw := []byte(`{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"film-empty","name":"Tom"},
		{"id":"film-wrong-type","name":"Forkert"}]}]}`)
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"film-empty":      {},
		"film-wrong-type": {{ID: "tt1", Type: "series", Name: "Serie"}},
	}}
	report := lintCatalogReport(raw, snapshot, false)
	hidden := map[string]bool{}
	for _, warning := range report.Warnings {
		if warning.Code == lintCodeRowEmpty && len(warning.Rows) == 1 {
			hidden[warning.Rows[0].ID] = true
		}
	}
	for _, id := range []string{"film-empty", "film-wrong-type"} {
		if !hidden[id] {
			t.Fatalf("%s was not reported as hidden-empty: %+v", id, report.Warnings)
		}
	}
}
