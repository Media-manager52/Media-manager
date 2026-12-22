package stremio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func familyPopularConfig(t *testing.T, kids bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalogs.json")
	name := "catalogs.json"
	if kids {
		name = "catalogs-kids.json"
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "stremio", "config", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func familyPopularAddon(t *testing.T, kids bool) *addon {
	t.Helper()
	a := newAddon(config{AddonToken: testToken, KidsMode: kids, CatalogConfig: familyPopularConfig(t, kids)}, nil, cinemeta{})
	a.playback = newPlaybackTracker("")
	a.snapshot.Store(&catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{}, byID: map[string]catalogSnapshotItem{}})
	return a
}

type familyPopularResponse struct {
	Metas []map[string]any `json:"metas"`
}

func getFamilyPopular(t *testing.T, a *addon, kind, id string) []map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/"+kind+"/"+id+".json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("catalog %s/%s status=%d body=%s", kind, id, w.Code, w.Body.String())
	}
	var res familyPopularResponse
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res.Metas
}

// manifestHasFamilyPopular reports whether the manifest lists the family row.
// It must be there once, films and series together, on the front page.
func manifestHasFamilyPopular(t *testing.T, a *addon) bool {
	t.Helper()
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/manifest.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("manifest status=%d body=%s", w.Code, w.Body.String())
	}
	var res struct {
		Catalogs []map[string]any `json:"catalogs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	found := []map[string]any{}
	for _, entry := range res.Catalogs {
		if name, _ := entry["name"].(string); strings.HasPrefix(name, "Populært i familien") {
			found = append(found, entry)
		}
	}
	if len(found) > 1 {
		t.Fatalf("family row listed %d times: %v", len(found), found)
	}
	if len(found) == 1 && (found[0]["id"] != familyPopularRowID || found[0]["type"] != "Familien" || found[0]["showInHome"] != true) {
		t.Fatalf("family row = %v", found[0])
	}
	return len(found) == 1
}

func TestBuiltinFamilyPopularRowIsAvailableInKatalogstudie(t *testing.T) {
	for _, name := range []string{"catalogs.json", "catalogs-kids.json"} {
		set, err := loadCatalogSet(filepath.Join("..", "..", "deploy", "stremio", "config", name))
		if err != nil {
			t.Fatal(err)
		}
		def, ok := set.Lookup(familyPopularRowID)
		if !ok || def.Name != "Populært i familien" || def.Playback != playbackFamilyPopular || def.Limit != 40 {
			t.Fatalf("%s row = %+v, %v", name, def, ok)
		}
		if len(def.Name) == 0 || def.ShortName != "Populært i familien" {
			t.Fatalf("%s short name = %q", name, def.ShortName)
		}
	}
	// A dynamic row has no snapshot warnings and its preview uses playback data.
	a := familyPopularAddon(t, false)
	a.playback.history = []PlaybackSession{
		{Profile: "main", Kind: "movie", IMDb: "tt0000001", Title: "En film", Year: 2020, Viewer: "Far", StartedAt: time.Now()},
	}
	raw := []byte(`{"libraries":[{"id":"family","name":"Familien","type":"movie","prefix":false,"rows":[{"id":"family-popular","name":"Populært i familien","playback":"family_popular","limit":40}]}]}`)
	if report := lintCatalogReport(raw, a.currentSnapshot(), false); len(report.Errors) != 0 || len(report.Warnings) != 0 {
		t.Fatalf("lint = %+v", report)
	}
	preview, found, err := (&Server{profiles: []*addon{a}}).PreviewCatalogRow("main", raw, familyPopularRowID)
	if err != nil || !found || preview.TitleCount != 1 || len(preview.Titles) != 1 || preview.Titles[0].Name != "En film" {
		t.Fatalf("preview = %+v, %v, %v", preview, found, err)
	}
}

func TestPlaybackFamilyRowRanksDistinctViewersAndNewestTies(t *testing.T) {
	a := familyPopularAddon(t, false)
	now := time.Now()
	a.playback.history = []PlaybackSession{
		{Profile: "main", Kind: "movie", IMDb: "tt0000001", Title: "Gentaget", Viewer: "Far", StartedAt: now.Add(-4 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000001", Title: "Gentaget", Viewer: "Far", StartedAt: now.Add(-3 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000002", Title: "Ældre", Viewer: "Far", StartedAt: now.Add(-2 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000002", Title: "Ældre", Viewer: "Mor", StartedAt: now.Add(-2 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000003", Title: "Nyere", Viewer: "Far", StartedAt: now.Add(-time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000003", Title: "Nyere", Viewer: "Mor", StartedAt: now.Add(-time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000004", Title: "Gammel", Viewer: "Far", StartedAt: now.Add(-31 * 24 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000004", Title: "Gammel", Viewer: "Mor", StartedAt: now.Add(-31 * 24 * time.Hour)},
		{Profile: "kids", Kind: "movie", IMDb: "tt0000005", Title: "Børn", Viewer: "Barn", StartedAt: now},
	}
	metas := getFamilyPopular(t, a, "movie", familyPopularRowID)
	if len(metas) != 3 || metas[0]["id"] != "tt0000003" || metas[1]["id"] != "tt0000002" || metas[2]["id"] != "tt0000001" {
		t.Fatalf("main family row = %#v", metas)
	}

	// The kids profile shows its own viewers and keeps adult viewers out, and
	// also a title that has since left the children's catalogs.
	kids := familyPopularAddon(t, true)
	kids.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt0000005": {ID: "tt0000005", Type: "movie", Name: "Børn"}}})
	kids.playback.history = []PlaybackSession{
		{Profile: "teen", Kind: "movie", IMDb: "tt0000007", Title: "Fjernet", Viewer: "Barn", StartedAt: now},
		{Profile: "kids", Kind: "movie", IMDb: "tt0000007", Title: "Fjernet", Viewer: "Barn 2", StartedAt: now},
		{Profile: "kids", Kind: "movie", IMDb: "tt0000005", Title: "Børn", Viewer: "Barn", StartedAt: now},
		{Profile: "kids", Kind: "movie", IMDb: "tt0000005", Title: "Børn", Viewer: "Barn 2", StartedAt: now.Add(-time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0000006", Title: "Voksen", Viewer: "Far", StartedAt: now},
		{Profile: "main", Kind: "movie", IMDb: "tt0000006", Title: "Voksen", Viewer: "Mor", StartedAt: now},
	}
	kidsMetas := getFamilyPopular(t, kids, "movie", familyPopularRowID)
	if len(kidsMetas) != 1 || kidsMetas[0]["id"] != "tt0000005" {
		t.Fatalf("kids family row = %#v", kidsMetas)
	}
}

func TestPlaybackFamilyRowHiddenBelowFiveAndCappedAt40(t *testing.T) {
	a := familyPopularAddon(t, false)
	now := time.Now()
	for i := 1; i <= 4; i++ {
		a.playback.history = append(a.playback.history, PlaybackSession{
			Profile: "main", Kind: "movie", IMDb: "tt" + string(rune('0'+i)) + "00000", Title: "Film", Viewer: "Far", StartedAt: now.Add(-time.Duration(i) * time.Hour),
		})
	}
	if manifestHasFamilyPopular(t, a) {
		t.Fatal("row with four titles was not hidden from the manifest")
	}
	a.playback.history = append(a.playback.history, PlaybackSession{
		Profile: "main", Kind: "movie", IMDb: "tt500000", Title: "Film", Viewer: "Far", StartedAt: now,
	})
	if !manifestHasFamilyPopular(t, a) {
		t.Fatal("row with five titles was hidden from the manifest")
	}

	b := familyPopularAddon(t, false)
	for i := 1; i <= 45; i++ {
		imdb := fmt.Sprintf("tt8%04d", i)
		b.playback.history = append(b.playback.history, PlaybackSession{
			Profile: "main", Kind: "series", IMDb: imdb, Title: "Serie", Viewer: "Far", StartedAt: now.Add(-time.Duration(i) * time.Minute),
		})
	}
	if metas := getFamilyPopular(t, b, "series", familyPopularRowID); len(metas) != 40 {
		t.Fatalf("capped row length = %d, want 40", len(metas))
	}
}

func TestPlaybackFamilyRowServesFilmsAndSeriesTogether(t *testing.T) {
	a := familyPopularAddon(t, false)
	now := time.Now()
	a.playback.history = []PlaybackSession{
		{Profile: "main", Kind: "movie", IMDb: "tt0000001", Title: "Film", Viewer: "Far", StartedAt: now},
		{Profile: "main", Kind: "series", IMDb: "tt0000002", Title: "Serie", Viewer: "Far", StartedAt: now.Add(-time.Hour)},
	}
	metas := getFamilyPopular(t, a, "Familien", familyPopularRowID)
	if len(metas) != 2 || metas[0]["type"] != "movie" || metas[1]["type"] != "series" {
		t.Fatalf("family row = %#v", metas)
	}
}

// Films and series are listed in one row, not once per media type.
func TestManifestListsFamilyRowOnceWithUsenetEnabled(t *testing.T) {
	a := newAddon(config{AddonToken: testToken, UsenetEnabled: true, AltMountRoot: t.TempDir(), CatalogConfig: familyPopularConfig(t, false)}, nil, cinemeta{})
	a.playback = newPlaybackTracker("")
	a.snapshot.Store(&catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{}, byID: map[string]catalogSnapshotItem{}})
	for i := 1; i <= 6; i++ {
		kind := "movie"
		if i%2 == 0 {
			kind = "series"
		}
		a.playback.history = append(a.playback.history, PlaybackSession{
			Profile: "main", Kind: kind, IMDb: fmt.Sprintf("tt70000%02d", i), Title: "Titel", Viewer: "Far", StartedAt: time.Now(),
		})
	}
	if !manifestHasFamilyPopular(t, a) {
		t.Fatal("family row is missing")
	}
}
