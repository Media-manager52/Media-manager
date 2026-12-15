package stremio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultCatalogConfigIsInstalledOnlyWhenMissing(t *testing.T) {
	defaults := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	os.MkdirAll(filepath.Join(defaults, "config"), 0o755)
	os.WriteFile(filepath.Join(defaults, "config", "catalogs.json"), []byte(`{"main":true}`), 0o644)
	os.WriteFile(filepath.Join(defaults, "config", "catalogs-kids.json"), []byte(`{"kids":true}`), 0o644)
	data := t.TempDir()
	main := config{CatalogConfig: filepath.Join(data, "config", "catalogs.json")}
	kids := config{KidsMode: true, CatalogConfig: filepath.Join(data, "config", "catalogs-kids.json")}
	installDefaultCatalogConfig(main)
	installDefaultCatalogConfig(kids)
	if raw, _ := os.ReadFile(main.CatalogConfig); string(raw) != `{"main":true}` {
		t.Fatalf("main config = %q", raw)
	}
	if raw, _ := os.ReadFile(kids.CatalogConfig); string(raw) != `{"kids":true}` {
		t.Fatalf("kids config = %q", raw)
	}
	// The owner's own settings are never replaced.
	os.WriteFile(main.CatalogConfig, []byte(`{"own":true}`), 0o644)
	installDefaultCatalogConfig(main)
	if raw, _ := os.ReadFile(main.CatalogConfig); string(raw) != `{"own":true}` {
		t.Fatalf("own config was replaced: %q", raw)
	}
}

func snapshotJSON(rows map[string]int) string {
	catalogs := map[string][]map[string]string{}
	for row, n := range rows {
		for i := 0; i < n; i++ {
			catalogs[row] = append(catalogs[row], map[string]string{"id": fmt.Sprintf("tt%s%d", row, i)})
		}
	}
	raw, _ := json.Marshal(map[string]any{"generated_at": "now", "catalogs": catalogs})
	return string(raw)
}

func TestCompareSnapshotsKeepsTheOldOneWhenTooMuchIsLost(t *testing.T) {
	old := snapshotJSON(map[string]int{"a": 30, "b": 30, "c": 30})
	for _, test := range []struct {
		name string
		new  string
		want snapshotVerdict
	}{
		{"same rows, new timestamp", strings.Replace(old, `"now"`, `"later"`, 1), snapshotUnchanged},
		{"one row grew", snapshotJSON(map[string]int{"a": 40, "b": 30, "c": 30}), snapshotChanged},
		{"a row is gone", snapshotJSON(map[string]int{"a": 30, "b": 30}), snapshotSuspicious},
		{"titles fell by half", snapshotJSON(map[string]int{"a": 15, "b": 15, "c": 15}), snapshotSuspicious},
	} {
		var lines []string
		got, err := compareSnapshots([]byte(old), []byte(test.new), func(line string) { lines = append(lines, line) })
		if err != nil || got != test.want {
			t.Errorf("%s: verdict %v err %v, want %v (%v)", test.name, got, err, test.want, lines)
		}
	}
	if _, err := compareSnapshots([]byte(old), []byte("{broken"), func(string) {}); err == nil {
		t.Error("an unreadable new snapshot was accepted")
	}
}

// fakeGenerator writes a generator that copies NEXT_SNAPSHOT to --out (or
// fails when it is missing) and records the TMDB token it was given.
func fakeGenerator(t *testing.T) (defaults, next string) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	defaults = t.TempDir()
	next = filepath.Join(t.TempDir(), "next.json")
	script := `import argparse, os, shutil, sys
p = argparse.ArgumentParser()
for flag in ("--config", "--out", "--availability-state", "--availability-state-out"):
    p.add_argument(flag)
a = p.parse_args()
open(os.path.join(os.path.dirname(a.out), "token-seen"), "w").write(os.environ.get("TMDB_ACCESS_TOKEN", ""))
open(os.path.join(os.path.dirname(a.out), "mdblist-seen"), "w").write(os.environ.get("MDBLIST_API_KEY", ""))
if os.environ.get("MDBLIST_API_KEY") == "refused-mdblist-key":
    print("HTTP 403 for https://api.mdblist.com/x?apikey=refused-mdblist-key", file=sys.stderr); sys.exit(1)
if not os.path.exists(` + fmt.Sprintf("%q", next) + `):
    print("generator failed", file=sys.stderr); sys.exit(1)
shutil.copy(` + fmt.Sprintf("%q", next) + `, a.out)
open(a.availability_state_out, "w").write('{"seen": 1}')
print("generator ran")
`
	if err := os.WriteFile(filepath.Join(defaults, "gen_catalog_snapshot.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	return defaults, next
}

func TestRefreshCatalogInstallsOnlySaneSnapshots(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	cfg := config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "own-token"}
	a := &addon{cfg: cfg}
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	live := cfg.CatalogSnapshot
	read := func() string { raw, _ := os.ReadFile(live); return string(raw) }
	token := func(context.Context) (string, error) { return "media-manager-token", nil }

	first := snapshotJSON(map[string]int{"a": 30, "b": 30})
	os.WriteFile(next, []byte(first), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{TMDBToken: token})
	if read() != first {
		t.Fatalf("first snapshot not installed: %q", read())
	}
	if seen, _ := os.ReadFile(filepath.Join(data, "catalog", "token-seen")); string(seen) != "media-manager-token" {
		t.Fatalf("generator got token %q, want Media Manager's", seen)
	}
	if state, _ := os.ReadFile(filepath.Join(data, "availability.json")); string(state) != `{"seen": 1}` {
		t.Fatalf("availability state = %q", state)
	}

	// A snapshot that lost a row keeps the current one.
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 30})), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{TMDBToken: token})
	if read() != first {
		t.Fatal("a suspicious snapshot replaced the live one")
	}

	// A failed run keeps it too.
	os.Remove(next)
	a.refreshCatalog(context.Background(), script, Secrets{TMDBToken: token})
	if read() != first {
		t.Fatal("a failed run changed the live snapshot")
	}

	// A sane change is installed; without Media Manager's token the
	// addon's own is used.
	grown := snapshotJSON(map[string]int{"a": 40, "b": 30})
	os.WriteFile(next, []byte(grown), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if read() != grown {
		t.Fatal("a sane snapshot was not installed")
	}
	if seen, _ := os.ReadFile(filepath.Join(data, "catalog", "token-seen")); string(seen) != "own-token" {
		t.Fatalf("generator got token %q, want the addon's own", seen)
	}
	log, _ := os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
	for _, want := range []string{"installerede den første udgave", "mistede for meget", "generatoren fejlede", "installerede en ny udgave"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("refresh.log lacks %q:\n%s", want, log)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(data, "catalog", ".snapshot.*")); len(leftovers) != 0 {
		t.Errorf("temporary snapshots left behind: %v", leftovers)
	}
}

func TestRefreshCatalogWaitsForATMDBToken(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json")}}
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 1})), 0o644)
	a.refreshCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{TMDBToken: func(context.Context) (string, error) { return "", nil }})
	if _, err := os.Stat(a.cfg.CatalogSnapshot); err == nil {
		t.Fatal("the generator ran without a TMDB token")
	}
}

func TestTheAddonsOwnTMDBTokenWinsForTheCatalogs(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	t.Setenv("STREMIO_TMDB_ACCESS_TOKEN", "addon-token")
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json")}}
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 1})), 0o644)
	a.refreshCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{TMDBToken: func(context.Context) (string, error) { return "media-manager-token", nil }})
	if seen, _ := os.ReadFile(filepath.Join(data, "catalog", "token-seen")); string(seen) != "addon-token" {
		t.Fatalf("generator got token %q, want the addon's own", seen)
	}
}

func TestAnEmptyFirstSnapshotIsNotInstalled(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	os.WriteFile(next, []byte(`{"catalogs":{}}`), 0o644)
	a.refreshCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{})
	if _, err := os.Stat(a.cfg.CatalogSnapshot); err == nil {
		t.Fatal("an empty snapshot was installed")
	}
}

// A new kids profile starts before Media Manager has built its snapshot:
// its catalogs are empty and nothing can be played until then.
func TestAKidsProfileWithoutItsSnapshotYetStartsAndPlaysNothing(t *testing.T) {
	defaults, _ := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs-kids.json")
	os.WriteFile(configPath, []byte(`{"libraries":[{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]}]}`), 0o600)
	fake, root := fixture(t)
	mmServer := httptest.NewServer(fake.handler(t))
	t.Cleanup(mmServer.Close)
	mm := newMediaManager(mmServer.URL, "owner-token", mmServer.Client())
	cfg := config{KidsMode: true, AddonToken: testToken, PublicBaseURL: "https://kids.example.test", AltMountRoot: root, CatalogConfig: configPath, CatalogSnapshot: filepath.Join(dir, "missing.json")}
	a := newAddon(cfg, mm, cinemeta{})
	handler, err := newProfileHandler(nil, nil, a)
	if err != nil {
		t.Fatalf("kids profile without a snapshot yet: %v", err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	resp, err := http.Get(server.URL + "/" + testToken + "/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Catalogs []struct {
			ID string `json:"id"`
		} `json:"catalogs"`
	}
	json.NewDecoder(resp.Body).Decode(&manifest)
	resp.Body.Close()
	for _, catalog := range manifest.Catalogs {
		if catalog.ID == "mm-movies" || catalog.ID == "mm-series" || catalog.ID == "kids-movies-popular" {
			t.Fatalf("kids manifest without a snapshot lists %s", catalog.ID)
		}
	}
	for _, path := range []string{"/manifest.json", "/catalog/movie/kids-movies-popular.json", "/stream/movie/tt0000001.json"} {
		resp, err := http.Get(server.URL + "/" + testToken + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 500 {
			t.Fatalf("%s answered %d", path, resp.StatusCode)
		}
	}
	if a.kidsAllowed(target{Kind: "movie", IMDb: "tt0000001"}) {
		t.Fatal("a kids profile without its snapshot allowed playback")
	}
	// Without the bundled generator the snapshot stays required.
	t.Setenv("STREMIO_CATALOG_REFRESH", "off")
	if _, err := newProfileHandler(nil, nil, newAddon(cfg, mm, cinemeta{})); err == nil {
		t.Fatal("a kids profile without a snapshot started although nothing builds it")
	}
}

func TestAnUnusableLiveSnapshotIsRepaired(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	os.MkdirAll(filepath.Dir(a.cfg.CatalogSnapshot), 0o755)
	os.WriteFile(a.cfg.CatalogSnapshot, []byte(`{"catalogs":{}}`), 0o644)
	good := snapshotJSON(map[string]int{"a": 2})
	os.WriteFile(next, []byte(good), 0o644)
	a.refreshCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{})
	if raw, _ := os.ReadFile(a.cfg.CatalogSnapshot); string(raw) != good {
		t.Fatalf("unusable live snapshot was not replaced: %q", raw)
	}
}

func TestBuiltInCatalogSettingsFollowNewVersionsUnlessChangedLocally(t *testing.T) {
	defaults := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	os.MkdirAll(filepath.Join(defaults, "config"), 0o755)
	var history []string
	builtin := func(body string) {
		os.WriteFile(filepath.Join(defaults, "config", "catalogs.json"), []byte(body), 0o644)
		history = append(history, fmt.Sprintf("%x  catalogs.json", sha256.Sum256([]byte(body))))
		os.WriteFile(filepath.Join(defaults, "config", "builtin-history.sha256"), []byte("# shipped\n"+strings.Join(history, "\n")+"\n"), 0o644)
	}
	data := t.TempDir()
	cfg := config{CatalogConfig: filepath.Join(data, "config", "catalogs.json")}
	read := func() string { raw, _ := os.ReadFile(cfg.CatalogConfig); return string(raw) }

	// An installation still on an older built-in version follows the
	// current one, also when it skipped a version.
	builtin(`{"v":1}`)
	installDefaultCatalogConfig(cfg)
	if read() != `{"v":1}` {
		t.Fatalf("not installed: %q", read())
	}
	builtin(`{"v":2}`)
	builtin(`{"v":3}`)
	installDefaultCatalogConfig(cfg)
	if read() != `{"v":3}` {
		t.Fatalf("unchanged settings did not follow the new version: %q", read())
	}
	// A local edit is kept, also through later versions.
	os.WriteFile(cfg.CatalogConfig, []byte(`{"own":true}`), 0o644)
	builtin(`{"v":4}`)
	installDefaultCatalogConfig(cfg)
	if read() != `{"own":true}` {
		t.Fatalf("a local edit was replaced: %q", read())
	}
}

func TestTheMDBListKeySavedOnTheWebsiteReachesTheGenerator(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	t.Setenv("STREMIO_MDBLIST_API_KEY", "")
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 1})), 0o644)
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	a.refreshCatalog(context.Background(), script, Secrets{MDBListKey: func(context.Context) (string, error) { return "website-key", nil }})
	if seen, _ := os.ReadFile(filepath.Join(data, "catalog", "mdblist-seen")); string(seen) != "website-key" {
		t.Fatalf("generator got MDBList key %q, want the website's", seen)
	}
	// The addon's own setting wins.
	t.Setenv("STREMIO_MDBLIST_API_KEY", "addon-key")
	a.refreshCatalog(context.Background(), script, Secrets{MDBListKey: func(context.Context) (string, error) { return "website-key", nil }})
	if seen, _ := os.ReadFile(filepath.Join(data, "catalog", "mdblist-seen")); string(seen) != "addon-key" {
		t.Fatalf("generator got MDBList key %q, want the addon's own", seen)
	}
}

func TestARefusedMDBListKeyStillBuildsTheTMDBCatalogsAndNeverReachesTheLog(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	t.Setenv("STREMIO_MDBLIST_API_KEY", "")
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "tmdb-token-123"}}
	good := snapshotJSON(map[string]int{"a": 3})
	os.WriteFile(next, []byte(good), 0o644)
	a.refreshCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{MDBListKey: func(context.Context) (string, error) { return "refused-mdblist-key", nil }})
	if raw, _ := os.ReadFile(a.cfg.CatalogSnapshot); string(raw) != good {
		t.Fatal("no snapshot without MDBList after a refused key")
	}
	log, _ := os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
	if strings.Contains(string(log), "refused-mdblist-key") || !strings.Contains(string(log), "[redacted]") {
		t.Fatalf("the key reached refresh.log or was not redacted:\n%s", log)
	}
}

func TestCatalogRefreshHoldsThePreviousSnapshotAndRecordsWhy(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	read := func() string { raw, _ := os.ReadFile(a.cfg.CatalogSnapshot); return string(raw) }
	profile := func() CatalogProfile {
		t.Helper()
		profiles, err := (&Server{profiles: []*addon{a}}).CatalogProfiles(context.Background(), true)
		if err != nil || len(profiles) != 1 {
			t.Fatalf("catalog profiles = %+v, err = %v", profiles, err)
		}
		return profiles[0]
	}

	first := snapshotJSON(map[string]int{"a": 100, "b": 5})
	os.WriteFile(next, []byte(first), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if read() != first || profile().Outcome != "installed" {
		t.Fatalf("first refresh: snapshot %q outcome %q", read(), profile().Outcome)
	}

	// A failed run keeps the previous snapshot and records the failure.
	os.Remove(next)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if read() != first {
		t.Fatal("a failed refresh replaced the live snapshot")
	}
	if got := profile(); got.Outcome != "failed" {
		t.Fatalf("failed refresh outcome = %q", got.Outcome)
	}
	log, _ := os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
	for _, want := range []string{"kataloggeneratoren fejlede", "beholder den nuværende udgave"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("failure reason %q not recorded:\n%s", want, log)
		}
	}

	// A row that shrinks drastically holds the previous snapshot and is recorded.
	shrunk := snapshotJSON(map[string]int{"a": 10, "b": 5})
	os.WriteFile(next, []byte(shrunk), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if read() != first {
		t.Fatal("a drastically shrunk snapshot replaced the live one")
	}
	got := profile()
	if got.Outcome != "held" || got.Shrunk["a"] != "100 → 10" {
		t.Fatalf("shrunk refresh: outcome %q, shrunk %v", got.Outcome, got.Shrunk)
	}
	log, _ = os.ReadFile(filepath.Join(data, "catalog", "refresh.log"))
	if !strings.Contains(string(log), "ADVARSEL: rækken a skrumpede 100 -> 10") || !strings.Contains(string(log), "mistede for meget") {
		t.Fatalf("shrink reason not recorded:\n%s", log)
	}

	// A sane refresh replaces the held snapshot.
	grown := snapshotJSON(map[string]int{"a": 110, "b": 5})
	os.WriteFile(next, []byte(grown), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if read() != grown || profile().Outcome != "installed" {
		t.Fatalf("successful refresh did not replace the snapshot: %q (%q)", read(), profile().Outcome)
	}
}

func TestTwoCatalogRefreshesNeverRunAtTheSameTime(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	defaults := t.TempDir()
	data := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	t.Setenv("STREMIO_DATA_DIR", data)
	next := filepath.Join(t.TempDir(), "next.json")
	good := snapshotJSON(map[string]int{"a": 30})
	if err := os.WriteFile(next, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	liveDir := filepath.Join(data, "catalog")
	started := filepath.Join(liveDir, "started")
	release := filepath.Join(liveDir, "release")
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	body := fmt.Sprintf(`import argparse, os, shutil, sys, time
p = argparse.ArgumentParser()
for flag in ("--config", "--out", "--availability-state", "--availability-state-out"):
    p.add_argument(flag)
a = p.parse_args()
open(%q, "a").write("x\n")
for _ in range(1000):
    if os.path.exists(%q):
        break
    time.sleep(0.01)
else:
    sys.exit(2)
shutil.copy(%q, a.out)
`, started, release, next)
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(release, []byte("1"), 0o644)

	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(liveDir, "catalog-snapshot.json"), TMDBToken: "t"}}
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		a.refreshCatalog(context.Background(), script, Secrets{})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if raw, err := os.ReadFile(started); err == nil && len(raw) > 0 {
			break
		}
		if time.Now().After(deadline) {
			os.WriteFile(release, []byte("1"), 0o644)
			t.Fatal("the first refresh never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		a.refreshCatalog(context.Background(), script, Secrets{})
	}()
	select {
	case <-secondDone:
	case <-time.After(3 * time.Second):
		os.WriteFile(release, []byte("1"), 0o644)
		t.Fatal("a second refresh ran while the first was still running")
	}
	os.WriteFile(release, []byte("1"), 0o644)
	select {
	case <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the first refresh did not finish")
	}
	raw, _ := os.ReadFile(started)
	if runs := strings.Count(string(raw), "\n"); runs != 1 {
		t.Fatalf("generator ran %d times, want once", runs)
	}
	if got, _ := os.ReadFile(a.cfg.CatalogSnapshot); string(got) != good {
		t.Fatalf("installed snapshot = %q", got)
	}
}

func TestCatalogNextNightAcrossDaylightSaving(t *testing.T) {
	for _, test := range []struct {
		name   string
		now    time.Time
		kids   bool
		want   time.Time
		offset time.Duration
	}{
		{
			"spring forward overnight", time.Date(2026, 3, 28, 23, 0, 0, 0, copenhagen), false,
			time.Date(2026, 3, 29, 3, 45, 0, 0, copenhagen), 3*time.Hour + 45*time.Minute,
		},
		{
			"after spring refresh", time.Date(2026, 3, 29, 4, 20, 0, 0, copenhagen), true,
			time.Date(2026, 3, 30, 4, 15, 0, 0, copenhagen), 23*time.Hour + 55*time.Minute,
		},
		{
			"fall back overnight", time.Date(2026, 10, 24, 23, 0, 0, 0, copenhagen), false,
			time.Date(2026, 10, 25, 3, 45, 0, 0, copenhagen), 5*time.Hour + 45*time.Minute,
		},
		{
			"after fall refresh", time.Date(2026, 10, 25, 4, 20, 0, 0, copenhagen), true,
			time.Date(2026, 10, 26, 4, 15, 0, 0, copenhagen), 23*time.Hour + 55*time.Minute,
		},
	} {
		got := nextPremeasure(test.now, catalogRefreshAt(test.kids))
		if !got.Equal(test.want) || got.Sub(test.now) != test.offset {
			t.Errorf("%s: got %s (%s), want %s (%s)", test.name, got, got.Sub(test.now), test.want, test.offset)
		}
	}
}

func TestChangedSettingsMayShrinkTheCatalogs(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	a := &addon{cfg: config{CatalogConfig: filepath.Join(data, "config", "catalogs.json"), CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"), TMDBToken: "t"}}
	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 30, "b": 30, "jul": 30})), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	// The settings drop the Christmas row after the snapshot was built.
	os.MkdirAll(filepath.Dir(a.cfg.CatalogConfig), 0o700)
	os.WriteFile(a.cfg.CatalogConfig, []byte(`{}`), 0o644)
	later := time.Now().Add(time.Minute)
	os.Chtimes(a.cfg.CatalogConfig, later, later)
	smaller := snapshotJSON(map[string]int{"a": 30, "b": 30})
	os.WriteFile(next, []byte(smaller), 0o644)
	a.refreshCatalog(context.Background(), script, Secrets{})
	if raw, _ := os.ReadFile(a.cfg.CatalogSnapshot); string(raw) != smaller {
		t.Fatal("the snapshot of the changed settings was not installed")
	}
}
