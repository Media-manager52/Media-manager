package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// premeasureMM is Media Manager for pre-measuring: a search answer, a
// preparation that registers the upload with "AltMount" (a file under root)
// and the measurement that follows it.
type premeasureMM struct {
	mu       sync.Mutex
	root     string
	releases []usenetRelease
	audio    map[string][]string // release id -> audio of its file, once prepared
	failing  map[string]bool
	measured map[string]string // release id -> prepared path
	prepares []string
	files    []map[string]any // library files of the film
	budgets  []indexerBudget
}

func (m *premeasureMM) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		reply := func(status int, data any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/media":
			if len(m.files) == 0 || r.URL.Query().Get("offset") != "0" {
				reply(200, []any{})
				return
			}
			reply(200, []any{map[string]any{"id": "m-film", "kind": "movie", "title": "Film", "year": 2019,
				"identities": []map[string]any{{"namespace": "imdb", "value": "tt0000001", "state": "verified"}}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/streaming/budgets" && m.budgets != nil:
			reply(200, m.budgets)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/media/m-film/detail":
			reply(200, map[string]any{"media": map[string]any{"id": "m-film"}, "files": m.files, "workflows": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search":
			var out []usenetRelease
			for _, release := range m.releases {
				if path, ok := m.measured[release.ID]; ok {
					release.Facts = append(append([]releaseFact(nil), release.Facts...), measuredFacts(m.audio[release.ID]...)...)
					release.Facts = append(release.Facts, releaseFact{Name: "measured_path", Values: []string{path}, State: "observed"})
				}
				out = append(out, release)
			}
			reply(200, usenetResults{Releases: out, Providers: []sourceProvider{{Name: "Indexer", State: "complete"}}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/streaming/releases/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/streaming/releases/"), "/prepare")
			m.prepares = append(m.prepares, id)
			if m.failing[id] {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			path := "/nuvio/" + id + "/movie.mkv"
			if err := os.MkdirAll(filepath.Join(m.root, "nuvio", id), 0o755); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(filepath.Join(m.root, "nuvio", id, "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
				t.Error(err)
			}
			m.measured[id] = path
			reply(200, map[string]any{"path": path})
		default:
			http.NotFound(w, r)
		}
	})
}

func newPremeasureAddon(t *testing.T, m *premeasureMM, language string) *addon {
	t.Helper()
	return newPremeasureAddonKind(t, m, language, "movie")
}

func newPremeasureAddonKind(t *testing.T, m *premeasureMM, language, kind string) *addon {
	t.Helper()
	premeasurePoll, premeasureMeasureWait = 5*time.Millisecond, 2*time.Second
	t.Cleanup(func() { premeasurePoll, premeasureMeasureWait = 4*time.Second, 100*time.Second })
	t.Cleanup(setPremeasureSearchGap(0))
	if m.root == "" {
		m.root = t.TempDir()
	}
	if m.measured == nil {
		m.measured = map[string]string{}
	}
	server := httptest.NewServer(m.handler(t))
	t.Cleanup(server.Close)
	snapshot := filepath.Join(t.TempDir(), "snapshot.json")
	body, _ := json.Marshal(map[string]any{"catalogs": map[string]any{
		"kids-film": []map[string]any{{"id": "tt0000001", "type": kind, "name": "Film", "releaseInfo": "2019", "language": language}},
	}})
	if err := os.WriteFile(snapshot, body, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: m.root, MMBaseURL: server.URL,
		MMOwnerToken: "owner", AddonToken: testToken, CatalogSnapshot: snapshot, PremeasureRows: []string{"kids-film"}, PremeasureDepth: 8}
	return newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{})
}

const (
	idEnglish = "11111111-1111-4111-8111-000000000001"
	idDanish  = "11111111-1111-4111-8111-000000000002"
	idPlain   = "11111111-1111-4111-8111-000000000003"
	idTag     = "11111111-1111-4111-8111-000000000004"
	idTreas   = "11111111-1111-4111-8111-000000000005"
)

func TestPremeasureTriesTheNextPromisingUploadUntilDanish(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idDanish, Title: "Film.2019.NORDiC.ENG.2160p.WEB-DL-A", Indexer: "One"},
			{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "One"},
			{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-C", Indexer: "Two"},
			{ID: idTag, Title: "Film.2019.DANiSH.1080p.BluRay-D", Indexer: "Two"},
			{ID: idTreas, Title: "Film.2019.DKDUB.1080p.WEB-DL-E", Indexer: "treasure-maps {DK}"},
		},
		audio: map[string][]string{idEnglish: {"en"}, idDanish: {"en", "da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	films := a.premeasureFilms()
	if len(films) != 1 {
		t.Fatalf("films = %+v", films)
	}
	result := a.premeasureOne(context.Background(), films[0])
	if result.Outcome != premeasureCovered || result.Release != "Film.2019.NORDiC.ENG.2160p.WEB-DL-A" {
		t.Fatalf("result = %+v", result)
	}
	// 1080p first; its English-only file sends the job to the next
	// promising upload. Neither the plain upload, the Danish tag (only
	// tried after the likely ones) nor the treasure-maps copy is prepared.
	if strings.Join(m.prepares, ",") != idEnglish+","+idDanish {
		t.Fatalf("prepared %v", m.prepares)
	}
	if len(result.Attempts) != 2 || result.Attempts[0].Result != attemptNoDanish || result.Attempts[1].Result != attemptDanish {
		t.Fatalf("attempts = %+v", result.Attempts)
	}
	// The child's next list leads with the ready upload with Danish speech.
	streams, err := a.usenet.search(context.Background(), target{Kind: "movie", IMDb: "tt0000001"})
	if err != nil || len(streams) == 0 || !strings.HasSuffix(streams[0]["url"].(string), "/usenet/"+idDanish) {
		t.Fatalf("first card = %v (err %v)", streams, err)
	}
	// A second night finds the film covered and prepares nothing.
	again := a.premeasureOne(context.Background(), films[0])
	if again.Outcome != premeasureReady || len(m.prepares) != 2 {
		t.Fatalf("second night: %+v after %d preparations", again, len(m.prepares))
	}
	// After a restart (preparation records older than a day are dropped),
	// the covered film's card is still ready while its file is on the mount.
	restarted := newAddon(a.cfg, a.mm, cinemeta{})
	restarted.usenet.loadPremeasured()
	if !restarted.usenet.isPrepared("Film.2019.NORDiC.ENG.2160p.WEB-DL-A") || !restarted.usenet.isPremeasured("tt0000001") {
		t.Fatal("the covered film is not ready after a restart")
	}
	// The file leaves AltMount; last night's preparation record is gone
	// too (a restart drops records older than a day).
	if err := os.RemoveAll(filepath.Join(m.root, "nuvio", idDanish)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(a.cfg.UsenetStateDir, idDanish+".json")); err != nil {
		t.Fatal(err)
	}
	gone := newAddon(a.cfg, a.mm, cinemeta{})
	gone.usenet.loadPremeasured()
	if gone.usenet.isPrepared("Film.2019.NORDiC.ENG.2160p.WEB-DL-A") {
		t.Fatal("a file that left AltMount still counts as ready")
	}
	// The next night prepares the measured Danish upload again.
	gone.cfg.PremeasureRows, gone.cfg.PremeasureDepth = a.cfg.PremeasureRows, a.cfg.PremeasureDepth
	if result := gone.premeasureOne(context.Background(), films[0]); result.Outcome != premeasureCovered ||
		len(result.Attempts) != 1 || result.Attempts[0].Result != attemptPreparedAgain {
		t.Fatalf("after the file left the mount: %+v", result)
	}
}

func TestPremeasureSaysWhyAFilmIsStillMissing(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "One"},
			{ID: idDanish, Title: "Film.2019.DKDUB.1080p.WEB-DL-A", Indexer: "One"},
			{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-C", Indexer: "Two"},
		},
		audio:   map[string][]string{idEnglish: {"en"}},
		failing: map[string]bool{idDanish: true},
	}
	a := newPremeasureAddon(t, m, "en")
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureMissing || len(result.Attempts) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Reason, "1 uden dansk tale") || !strings.Contains(result.Reason, "1 kunne ikke klargøres") {
		t.Fatalf("reason = %q", result.Reason)
	}
	// A failed preparation says nothing about the film: tomorrow again.
	if !result.Limited {
		t.Fatal("a film with a failed preparation waits a week")
	}
	none := premeasureMissingReason([]streamEntry{{}, {}}, nil, 0)
	if !strings.Contains(none, "Ingen af de 2 udgaver") {
		t.Fatalf("reason without promising uploads = %q", none)
	}
	if premeasureMissingReason(nil, nil, 0) != "Ingen udgaver fundet hos indexerne" {
		t.Fatal("reason without uploads")
	}
}

func TestPremeasureTriesEveryUploadOfADanishFilm(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idPlain, Title: "Film.2019.1080p.WEB-DL-C", Indexer: "Two"}},
		audio:    map[string][]string{idPlain: {"da"}},
	}
	a := newPremeasureAddon(t, m, "da")
	if result := a.premeasureOne(context.Background(), a.premeasureFilms()[0]); result.Outcome != premeasureCovered {
		t.Fatalf("a Danish original's plain upload was not tried: %+v", result)
	}
}

func TestPremeasureCountsALibraryFileWithDanishSpeech(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.DKDUB.1080p.WEB-DL-A", Indexer: "One"}},
		files: []map[string]any{{"id": "f1", "media_id": "m-film", "media_kind": "movie", "state": "current", "origin": "altmount",
			"destination_relative": "Film (2019)/Film.mkv", "quality_evidence": map[string]any{"facts": map[string]any{"audio_languages": []string{"da", "en"}}}}},
	}
	a := newPremeasureAddon(t, m, "en")
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureLibrary || len(m.prepares) != 0 {
		t.Fatalf("result = %+v, prepared %v", result, m.prepares)
	}
}

func TestPremeasureReadyMeasuredDanishIsPreparedAgain(t *testing.T) {
	root := t.TempDir()
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: testToken}, nil, cinemeta{})
	u, film := a.usenet, target{Kind: "movie", IMDb: "tt0000001"}
	entries := []streamEntry{
		{release: usenetRelease{ID: idEnglish, Title: "Film.2019.DKDUB.1080p-B", Indexer: "One"}},
		{release: usenetRelease{ID: idDanish, Title: "Film.2019.2160p-A", Indexer: "One", Facts: measuredFacts("da")}},
	}
	next, ok := u.pickPremeasureCandidate(film, entries, map[string]bool{}, false)
	if !ok || !next.again || next.id != idDanish {
		t.Fatalf("picked %+v ok=%v", next, ok)
	}
	// A ready mark whose file left the mount does not hide the upload.
	u.rememberPrepared("/nuvio/gone/movie.mkv", "Film.2019.2160p-A")
	entries[1].ready = true
	if next, ok := u.pickPremeasureCandidate(film, entries, map[string]bool{}, false); !ok || !next.again || u.isPrepared("Film.2019.2160p-A") {
		t.Fatalf("stale ready mark: picked %+v ok=%v", next, ok)
	}
	dolbyVision := []streamEntry{{release: usenetRelease{ID: idDanish, Title: "Film.2019.2160p-A", Indexer: "One", Facts: append(measuredFacts("da"), releaseFact{Name: "dv_profile", Values: []string{"5"}, State: "observed"})}}}
	if _, ok := u.pickPremeasureCandidate(film, dolbyVision, map[string]bool{}, false); ok {
		t.Fatal("a Danish file that needs a Dolby Vision TV is prepared again as if it covered the film")
	}
}

func TestPremeasurePreparesAnotherIndexersCopyInsteadOfTreasureMaps(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u, film := a.usenet, target{Kind: "movie", IMDb: "tt0000001"}
	title := "Film.2019.NORDiC.ENG.1080p.WEB-DL-B"
	u.mu.Lock()
	u.choices[idTreas] = choiceInfo{title: title, indexer: "treasure-maps {DK}", target: film, seenAt: time.Now()}
	u.choices[idEnglish] = choiceInfo{title: title, indexer: "One", target: film, seenAt: time.Now()}
	// An older search's copy may have expired at Media Manager.
	u.choices["11111111-1111-4111-8111-000000000000"] = choiceInfo{title: title, indexer: "Two", target: film, seenAt: time.Now().Add(-choiceFreshFor)}
	u.mu.Unlock()
	entries := []streamEntry{{release: usenetRelease{ID: idTreas, Title: title, Indexer: "treasure-maps {DK}"}}}
	next, ok := u.pickPremeasureCandidate(film, entries, map[string]bool{}, false)
	if !ok || next.id != idEnglish {
		t.Fatalf("picked %+v ok=%v, want the other indexer's copy", next, ok)
	}
	u.mu.Lock()
	delete(u.choices, idEnglish)
	u.mu.Unlock()
	if _, ok := u.pickPremeasureCandidate(film, entries, map[string]bool{}, false); ok {
		t.Fatal("a treasure-maps copy was picked")
	}
}

func TestPremeasureKeepsCoveredFilmsWhileTheMountIsDown(t *testing.T) {
	state := t.TempDir()
	cfg := config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: t.TempDir(), AddonToken: testToken}
	a := newAddon(cfg, nil, cinemeta{})
	a.usenet.premeasured.films = map[string]premeasuredFilm{"tt0000001": {Release: "Film.2019.1080p-A", Path: "/nuvio/a/movie.mkv", CoveredAt: time.Now()}}
	a.usenet.saveCovered()
	restarted := newAddon(cfg, nil, cinemeta{})
	restarted.usenet.loadPremeasured()
	if restarted.usenet.isPrepared("Film.2019.1080p-A") {
		t.Fatal("a file that is not on the mount counts as ready")
	}
	restarted.usenet.rememberPrepared("/nuvio/b/movie.mkv", "Film.2019.1080p-B")
	restarted.usenet.rememberPremeasured(target{Kind: "movie", IMDb: "tt0000002"}, "Film.2019.1080p-B")
	again := newAddon(cfg, nil, cinemeta{})
	again.usenet.loadPremeasured()
	if !again.usenet.isPremeasured("tt0000001") || !again.usenet.isPremeasured("tt0000002") {
		t.Fatal("a covered film was lost while its file was not on the mount")
	}
}

func TestPremeasureGoesFromTheFirstScreenToTheWholeCatalog(t *testing.T) {
	snapshot := filepath.Join(t.TempDir(), "snapshot.json")
	item := func(id string) map[string]any {
		return map[string]any{"id": id, "type": "movie", "name": id, "releaseInfo": "2019"}
	}
	body, _ := json.Marshal(map[string]any{"catalogs": map[string]any{
		"jul":    []map[string]any{item("tt0000001"), item("tt0000002"), item("tt0000003")},
		"dansk":  []map[string]any{item("tt0000002"), item("tt0000004"), item("tt0000005")},
		"andet":  []map[string]any{item("tt0000006"), item("tt0000001")},
		"serier": []map[string]any{{"id": "tt0000009", "type": "series", "name": "serie"}},
	}})
	if err := os.WriteFile(snapshot, body, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{KidsMode: true, CatalogSnapshot: snapshot, PremeasureRows: []string{"jul", "dansk"}, PremeasureDepth: 2}
	order := func(cfg config) string {
		var got []string
		for _, film := range newAddon(cfg, nil, cinemeta{}).premeasureFilms() {
			got = append(got, fmt.Sprintf("%s/%d=%s", film.ID, film.Phase, strings.Join(film.Places, "+")))
		}
		return strings.Join(got, ",")
	}
	home := "tt0000001/0=jul #1,tt0000002/0=jul #2+dansk #1,tt0000004/0=dansk #2,tt0000003/1=jul #3,tt0000005/1=dansk #3"
	if got := order(cfg); got != home {
		t.Fatalf("home scope = %s, want %s", got, home)
	}
	cfg.PremeasureCatalog = true
	// The rest of the catalog after the home rows, series too.
	if got, want := order(cfg), home+",tt0000006/2=andet #1,tt0000009/2=serier #1"; got != want {
		t.Fatalf("catalog scope = %s, want %s", got, want)
	}
}

func TestPremeasureSkipsFilmsCheckedRecentlyOutsideTheFirstScreen(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u, now := a.usenet, time.Now()
	film := premeasureFilm{ID: "tt0000001", Name: "Film", Phase: phaseCatalog}
	if _, ok := u.premeasureShortcut(film, now); ok {
		t.Fatal("an unchecked film was skipped")
	}
	u.rememberChecked(premeasureResult{IMDb: "tt0000001", Outcome: premeasureMissing, Reason: "Ingen udgaver fundet hos indexerne"})
	if earlier, ok := u.premeasureShortcut(film, now.Add(6*24*time.Hour)); !ok || earlier.Outcome != premeasureMissing {
		t.Fatalf("a film checked six days ago was searched again: %+v", earlier)
	}
	if _, ok := u.premeasureShortcut(film, now.Add(8*24*time.Hour)); ok {
		t.Fatal("a film checked eight days ago was skipped")
	}
	u.rememberChecked(premeasureResult{IMDb: "tt0000001", Outcome: premeasureMissing, Limited: true})
	if _, ok := u.premeasureShortcut(film, now.Add(21*time.Hour)); ok {
		t.Fatal("a film missed because an indexer was at its limit waited a week")
	}
	// Kept across a restart.
	restarted := newAddon(a.cfg, nil, cinemeta{})
	restarted.usenet.loadPremeasured()
	if _, ok := restarted.usenet.premeasureShortcut(film, now.Add(time.Hour)); !ok {
		t.Fatal("the checked films were lost in a restart")
	}
}

func TestPremeasureParallelAtNightOnly(t *testing.T) {
	if premeasureParallelNow(time.Date(2026, 12, 10, 3, 0, 0, 0, copenhagen)) != 2 ||
		premeasureParallelNow(time.Date(2026, 12, 10, 15, 0, 0, 0, copenhagen)) != 1 {
		t.Fatal("two films at a time only at night")
	}
}

func TestPremeasureRunReportsTheMeasureSet(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"en", "da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	read := func() premeasureReport {
		var report premeasureReport
		raw, err := os.ReadFile(a.usenet.premeasurePath("report.json"))
		if err != nil || json.Unmarshal(raw, &report) != nil {
			t.Fatalf("report: %v", err)
		}
		return report
	}
	a.premeasurePass(context.Background(), time.Time{})
	report := read()
	if report.Running || report.Total != 1 || report.Covered != 1 || report.CoveredThisRun != 1 || report.FirstScreen != (premeasureCount{Films: 1, Covered: 1}) ||
		report.MeasureSet.Films != 1 || report.MeasureSet.CoveredBefore != 0 || report.MeasureSet.CoveredNow != 1 || report.Preparations != 1 {
		t.Fatalf("report = %+v", report)
	}
	// A later run keeps the first run's "before".
	a.premeasurePass(context.Background(), time.Time{})
	if report := read(); report.MeasureSet.CoveredBefore != 0 || report.MeasureSet.CoveredNow != 1 || report.CoveredThisRun != 0 || report.Preparations != 0 {
		t.Fatalf("second report = %+v", report)
	}
	if !a.usenet.inMeasureSet("tt0000001") {
		t.Fatal("the measure set was not kept")
	}
}

func TestPremeasureSettings(t *testing.T) {
	t.Setenv("STREMIO_KIDS_PREMEASURE_AT", "05:30")
	t.Setenv("STREMIO_KIDS_PREMEASURE_ROWS", " kids-jul-populaere, ,kids-film-nye ")
	t.Setenv("STREMIO_KIDS_PREMEASURE_DEPTH", "")
	t.Setenv("STREMIO_KIDS_PREMEASURE_SCOPE", "catalog")
	var cfg config
	if err := loadPremeasureSettings(&cfg); err != nil || cfg.PremeasureAt != "05:30" || cfg.PremeasureDepth != 8 ||
		strings.Join(cfg.PremeasureRows, ",") != "kids-jul-populaere,kids-film-nye" || !cfg.PremeasureCatalog {
		t.Fatalf("cfg = %+v err=%v", cfg, err)
	}
	for _, bad := range []string{"5:30", "24:00", "now"} {
		t.Setenv("STREMIO_KIDS_PREMEASURE_AT", bad)
		if loadPremeasureSettings(&cfg) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	t.Setenv("STREMIO_KIDS_PREMEASURE_AT", "")
	t.Setenv("STREMIO_KIDS_PREMEASURE_SCOPE", "everything")
	if loadPremeasureSettings(&cfg) == nil {
		t.Fatal("accepted an unknown scope")
	}
	t.Setenv("STREMIO_KIDS_PREMEASURE_SCOPE", "")
	t.Setenv("STREMIO_KIDS_PREMEASURE_DEPTH", "0")
	if loadPremeasureSettings(&cfg) == nil {
		t.Fatal("accepted depth 0")
	}
}

func TestNextPremeasureIsTheNextNightInCopenhagen(t *testing.T) {
	before := time.Date(2026, 12, 10, 4, 0, 0, 0, copenhagen)
	if next := nextPremeasure(before, "05:30"); !next.Equal(time.Date(2026, 12, 10, 5, 30, 0, 0, copenhagen)) {
		t.Fatalf("next = %v", next)
	}
	after := time.Date(2026, 12, 10, 5, 30, 0, 0, copenhagen)
	if next := nextPremeasure(after, "05:30"); !next.Equal(time.Date(2026, 12, 11, 5, 30, 0, 0, copenhagen)) {
		t.Fatalf("next = %v", next)
	}
}

func TestFirstListsRecordWhetherAReadyDanishUploadWasThere(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nuvio", "a", "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	film := target{Kind: "movie", IMDb: "tt0000001"}
	u.mu.Lock()
	u.choices[idDanish] = choiceInfo{title: "Film.2019.1080p-A", target: film, measured: true, danishAudio: true, measuredPath: "/nuvio/a/movie.mkv"}
	u.choices[idEnglish] = choiceInfo{title: "Film.2019.1080p-B", target: film, measured: true}
	u.mu.Unlock()
	ctx := withViewer(context.Background(), requestViewer{Name: "Liv", Profile: "kids"})
	english := []map[string]any{{"url": "https://x/" + testToken + "/usenet/" + idEnglish}}
	danish := []map[string]any{{"url": "https://x/" + testToken + "/usenet/" + idDanish}}
	u.noteList(ctx, film, english, false)() // first list: no ready Danish upload
	u.rememberPrepared("/nuvio/a/movie.mkv", "Film.2019.1080p-A")
	u.noteList(ctx, film, danish, false)() // same day again: not a first list
	u.noteList(withViewer(context.Background(), requestViewer{Name: "William", Profile: "kids"}), film, danish, false)()
	u.noteList(ctx, target{Kind: "movie", IMDb: "tt0000002"}, english, true)() // a library file with Danish speech
	got := u.firstListsSince(time.Now().Add(-time.Hour))
	want := firstListsSummary{Opened: 3, WithReadyDanish: 2}
	if got != want {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
}

func TestFinishedPreparationsNeverBlockANewOne(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	finished := make(chan struct{})
	close(finished)
	u.mu.Lock()
	for i := 0; i < 1024; i++ {
		u.streams[fmt.Sprintf("done-%d", i)] = &preparedStream{At: time.Now().Add(time.Duration(i) * time.Second), done: finished}
	}
	u.streams["running"] = &preparedStream{At: time.Now().Add(-time.Hour), done: make(chan struct{})}
	u.trimFinishedLocked(1024)
	_, oldest := u.streams["done-0"]
	_, running := u.streams["running"]
	size := len(u.streams)
	u.mu.Unlock()
	if size >= 1024 || oldest || !running {
		t.Fatalf("size=%d oldest kept=%v running kept=%v", size, oldest, running)
	}
}

func TestPremeasureRunTakesNoNewFilmAfterItsTime(t *testing.T) {
	m := &premeasureMM{releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}}, audio: map[string][]string{idDanish: {"da"}}}
	a := newPremeasureAddon(t, m, "en")
	films := []premeasureFilm{{ID: "tt0000001", Name: "Film", Phase: phaseCatalog}}
	called := 0
	a.premeasureRun(context.Background(), films, []int{0}, time.Now().Add(-time.Minute), func(int, premeasureResult) { called++ })
	if called != 0 || len(m.prepares) != 0 {
		t.Fatalf("a film was taken after the run's time: %d results, %v prepared", called, m.prepares)
	}
}

func TestMeasureSetKeepsTheFirstLookAtEachFilm(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	films := []premeasureFilm{{ID: "tt0000001"}, {ID: "tt0000002"}}
	u.startMeasureSet(films, []int{0, 1})
	u.startMeasureSet([]premeasureFilm{{ID: "tt0000003"}}, []int{0}) // a later run keeps the first set
	u.rememberMeasureBefore(premeasureResult{IMDb: "tt0000001", Outcome: premeasureLibrary})
	// A run cut short covered the second film; a later run must not
	// count it as covered before.
	u.rememberMeasureBefore(premeasureResult{IMDb: "tt0000002", Outcome: premeasureCovered})
	u.rememberMeasureBefore(premeasureResult{IMDb: "tt0000002", Outcome: premeasureReady})
	u.rememberMeasureBefore(premeasureResult{IMDb: "tt0000003", Outcome: premeasureReady})
	got := u.measureSetNow(map[string]string{"tt0000001": premeasureLibrary, "tt0000002": premeasureReady})
	if got.Films != 2 || got.CoveredBefore != 1 || got.CoveredNow != 2 {
		t.Fatalf("measure set = %+v", got)
	}
	restarted := newAddon(a.cfg, nil, cinemeta{})
	restarted.usenet.loadPremeasured()
	if got := restarted.usenet.measureSetNow(nil); got.Films != 2 || got.CoveredBefore != 1 {
		t.Fatalf("after a restart = %+v", got)
	}
}

func TestFirstScreenIsSearchedAgainUnlessCoveredRecently(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u, now := a.usenet, time.Now()
	film := premeasureFilm{ID: "tt0000001", Phase: phaseFirstScreen}
	u.rememberChecked(premeasureResult{IMDb: "tt0000001", Outcome: premeasureMissing})
	if _, ok := u.premeasureShortcut(film, now); ok {
		t.Fatal("a missing first-screen film was not searched again")
	}
	u.rememberChecked(premeasureResult{IMDb: "tt0000001", Outcome: premeasureLibrary})
	if _, ok := u.premeasureShortcut(film, now.Add(time.Hour)); !ok {
		t.Fatal("a first-screen film covered an hour ago was searched again")
	}
	if _, ok := u.premeasureShortcut(film, now.Add(13*time.Hour)); ok {
		t.Fatal("a first-screen film was not checked again the next run")
	}
}

func TestBackgroundChoicesAreForgottenBeforeAViewersList(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u, film := a.usenet, target{Kind: "movie", IMDb: "tt0000001"}
	// The oldest choice is the one a child's open list shows.
	u.rememberChoice(usenetRelease{ID: idEnglish, Title: "Film.2019.1080p-A"}, film, "Film", 2019, false)
	for i := 0; i < maxChoices; i++ {
		u.rememberChoice(usenetRelease{ID: fmt.Sprintf("bg-%d", i), Title: "Other.2019.1080p-B"}, film, "Other", 2019, true)
	}
	if u.choice(idEnglish).target != film {
		t.Fatal("pre-measuring pushed a viewer's choice out")
	}
	// A memory full of fresh viewer choices: a background choice never
	// pushes one out; old background choices go.
	u.mu.Lock()
	u.choices = map[string]choiceInfo{}
	for i := 0; i < maxChoices-1; i++ {
		u.choices[fmt.Sprintf("viewer-%d", i)] = choiceInfo{seenAt: time.Now().Add(-time.Hour)}
	}
	u.choices["bg-old"] = choiceInfo{seenAt: time.Now().Add(-time.Hour), background: true}
	u.capChoicesLocked(true)
	_, bg := u.choices["bg-old"]
	viewers := len(u.choices)
	u.choices[idEnglish] = choiceInfo{target: film, seenAt: time.Now()}
	u.mu.Unlock()
	if bg || viewers != maxChoices-1 {
		t.Fatalf("old background kept=%v, viewer choices left %d", bg, viewers)
	}
	// At twice the size only background choices go.
	u.mu.Lock()
	u.choices = map[string]choiceInfo{}
	for i := 0; i < 2*maxChoices-1; i++ {
		u.choices[fmt.Sprintf("viewer-%d", i)] = choiceInfo{seenAt: time.Now().Add(-time.Hour)}
	}
	u.choices["bg-new"] = choiceInfo{seenAt: time.Now(), background: true}
	u.capChoicesLocked(true)
	_, bg = u.choices["bg-new"]
	viewers = len(u.choices)
	u.choices[idEnglish] = choiceInfo{target: film, seenAt: time.Now()}
	u.mu.Unlock()
	if bg || viewers != 2*maxChoices-1 {
		t.Fatalf("at twice the size: background kept=%v, viewer choices left %d", bg, viewers)
	}
	// A background search does not turn a viewer's choice into a background one.
	u.rememberChoice(usenetRelease{ID: idEnglish, Title: "Film.2019.1080p-A"}, film, "Film", 2019, true)
	u.mu.Lock()
	background := u.choices[idEnglish].background
	u.mu.Unlock()
	if background {
		t.Fatal("a viewer's choice became a background choice")
	}
}

func TestReadyUnmeasuredUploadIsMeasuredAgainLast(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nuvio", "a", "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: testToken}, nil, cinemeta{})
	u, film := a.usenet, target{Kind: "movie", IMDb: "tt0000001"}
	u.rememberPrepared("/nuvio/a/movie.mkv", "Film.2019.NORDiC.ENG.1080p-A")
	ready := streamEntry{release: usenetRelease{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p-A", Indexer: "One"}, ready: true}
	other := streamEntry{release: usenetRelease{ID: idEnglish, Title: "Film.2019.DKDUB.720p-B", Indexer: "One"}}
	if next, ok := u.pickPremeasureCandidate(film, []streamEntry{ready, other}, map[string]bool{}, false); !ok || next.id != idEnglish || next.remeasure {
		t.Fatalf("picked %+v, want the unprepared upload first", next)
	}
	if next, ok := u.pickPremeasureCandidate(film, []streamEntry{ready}, map[string]bool{}, false); !ok || next.id != idDanish || !next.remeasure {
		t.Fatalf("picked %+v ok=%v, want the ready upload measured again", next, ok)
	}
}

func TestPremeasureLeavesEachIndexersReserveToViewers(t *testing.T) {
	plenty := budgetCount{Limit: 1000, Remaining: 900}
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "Busy"},
			{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "Free"},
		},
		audio: map[string][]string{idEnglish: {"da"}, idDanish: {"da"}},
		// Busy has 70 of 300 grabs left: under a quarter, kept for viewers.
		budgets: []indexerBudget{{Indexer: "Busy", Enabled: true, Grabs: budgetCount{Limit: 300, Remaining: 70}, Queries: plenty},
			{Indexer: "Free", Enabled: true, Grabs: plenty, Queries: plenty}},
	}
	a := newPremeasureAddon(t, m, "en")
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureCovered || strings.Join(m.prepares, ",") != idDanish {
		t.Fatalf("result %+v, prepared %v: want the other indexer's copy", result, m.prepares)
	}
	// With the release only on the busy indexer: no grab, back tomorrow.
	m2 := &premeasureMM{releases: m.releases[:1], audio: m.audio, budgets: m.budgets}
	b := newPremeasureAddon(t, m2, "en")
	result = b.premeasureOne(context.Background(), b.premeasureFilms()[0])
	if result.Outcome != premeasureMissing || !result.Limited || len(m2.prepares) != 0 || !strings.Contains(result.Reason, "gemt til seerne") {
		t.Fatalf("result %+v, prepared %v", result, m2.prepares)
	}
}

func TestPremeasurePausesWhileAnIndexersQueriesAreLow(t *testing.T) {
	premeasureReservePause = time.Millisecond
	t.Cleanup(func() { premeasureReservePause = 15 * time.Minute })
	m := &premeasureMM{budgets: []indexerBudget{{Indexer: "Low", Enabled: true, Grabs: budgetCount{Limit: 100, Remaining: 100}, Queries: budgetCount{Limit: 5000, Remaining: 1000}}}}
	a := newPremeasureAddon(t, m, "en")
	if a.usenet.waitForQueries(context.Background(), time.Now().Add(-time.Second)) {
		t.Fatal("pre-measuring went on with an indexer's queries down to the reserve")
	}
	m.mu.Lock()
	m.budgets[0].Queries.Remaining = 4000
	m.mu.Unlock()
	a.usenet.reserve.mu.Lock()
	a.usenet.reserve.at = time.Time{}
	a.usenet.reserve.mu.Unlock()
	if !a.usenet.waitForQueries(context.Background(), time.Now().Add(time.Hour)) {
		t.Fatal("pre-measuring did not go on once the queries were back")
	}
	// Claiming grabs stops at the reserve, also between two reads.
	a.usenet.reserve.mu.Lock()
	a.usenet.reserve.budgets["Low"] = indexerBudget{Indexer: "Low", Grabs: budgetCount{Limit: 300, Remaining: 76}}
	a.usenet.reserve.mu.Unlock()
	if !a.usenet.takeGrab("Low") || a.usenet.takeGrab("Low") {
		t.Fatal("a grab was taken from the viewers' reserve")
	}
	// Exactly a quarter left is the reserve.
	if !(budgetCount{Limit: 300, Remaining: 75}).reserved() || (budgetCount{Limit: 300, Remaining: 76}).reserved() {
		t.Fatal("the reserve is not a quarter")
	}
}

func TestPremeasureCoversASeriesWithASeasonPackMeasuredOnce(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idDanish, Title: "Show.S01.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One", Facts: []releaseFact{{Name: "release_scope", Values: []string{"season_pack"}, State: "observed"}}},
			{ID: idPlain, Title: "Show.S01E01.1080p.WEB-DL-C", Indexer: "Two"},
		},
		audio: map[string][]string{idDanish: {"en", "da"}},
	}
	a := newPremeasureAddonKind(t, m, "en", "series")
	films := a.premeasureFilms()
	if len(films) != 1 || films[0].target() != (target{Kind: "series", IMDb: "tt0000001", Season: 1, Episode: 1}) {
		t.Fatalf("films = %+v", films)
	}
	result := a.premeasureOne(context.Background(), films[0])
	if result.Outcome != premeasureCovered || strings.Join(m.prepares, ",") != idDanish {
		t.Fatalf("result %+v, prepared %v: want the season pack", result, m.prepares)
	}
	// One probe covers sibling episodes in the same season upload.
	if err := os.WriteFile(filepath.Join(m.root, "nuvio", idDanish, "Show.S01E02.1080p.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	cards, ok := a.usenet.savedPackStreams(target{Kind: "series", IMDb: "tt0000001", Season: 1, Episode: 2})
	if !ok || len(cards) != 1 || !strings.Contains(cards[0]["name"].(string), danishAudioBadge) || !strings.Contains(cards[0]["title"].(string), "Sprog fra sæsonpakken") {
		t.Fatalf("episode 2 card = %v", cards)
	}
	if again := a.premeasureOne(context.Background(), films[0]); again.Outcome != premeasureReady || len(m.prepares) != 1 {
		t.Fatalf("second run %+v after %d preparations", again, len(m.prepares))
	}
}

func TestMeasuredUploadIsTheWholePreparedFolder(t *testing.T) {
	if !measuredUpload("/nuvio/Show.S01.mm-1/Show.S01E01.mkv", "/nuvio/Show.S01.mm-1/Season 1/Show.S01E05.mkv", true) {
		t.Fatal("another episode of the same pack is not the measured upload")
	}
	if measuredUpload("/nuvio/Show.S01.mm-1/Show.S01E01.mkv", "/nuvio/Show.S01.mm-2/Show.S01E01.mkv", true) {
		t.Fatal("another copy of the same name counts as the measured upload")
	}
	// A film is only its measured file.
	if measuredUpload("/nuvio/Film.mm-1/Film.mkv", "/nuvio/Film.mm-1/Film.mp4", false) || !measuredUpload("/nuvio/Film.mm-1/Film.mkv", "/nuvio/Film.mm-1/Film.mkv", false) {
		t.Fatal("a film matched another file of its folder")
	}
}

// TestPremeasureSparesTheIndexerWithFewGrabs pins that the same release is
// prepared from the indexer with the most grabs left, even above every
// reserve, so a small daily allowance is kept for viewers.
func TestPremeasureSparesTheIndexerWithFewGrabs(t *testing.T) {
	plenty := budgetCount{Limit: 1000, Remaining: 900}
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "Small"},
			{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "Large"},
		},
		audio: map[string][]string{idEnglish: {"da"}, idDanish: {"da"}},
		// Small has 18 of 20 grabs left: far above its reserve, but fewer
		// than Large.
		budgets: []indexerBudget{{Indexer: "Small", Enabled: true, Grabs: budgetCount{Limit: 20, Remaining: 18}, Queries: plenty},
			{Indexer: "Large", Enabled: true, Grabs: budgetCount{Limit: 100, Remaining: 60}, Queries: plenty}},
	}
	a := newPremeasureAddon(t, m, "en")
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureCovered || strings.Join(m.prepares, ",") != idDanish {
		t.Fatalf("result %+v, prepared %v: want the copy of the indexer with more grabs", result, m.prepares)
	}
}

func TestMeasurableCopyKeepsTheCardsOwnCopyOnATie(t *testing.T) {
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u, film := a.usenet, target{Kind: "movie", IMDb: "tt0000001"}
	title := "Film.2019.NORDiC.ENG.1080p.WEB-DL-B"
	u.mu.Lock()
	u.choices[idEnglish] = choiceInfo{title: title, indexer: "One", target: film, seenAt: time.Now()}
	u.choices[idDanish] = choiceInfo{title: title, indexer: "Two", target: film, seenAt: time.Now()}
	u.mu.Unlock()
	card := usenetRelease{ID: idEnglish, Title: title, Indexer: "One"}
	// Without budgets (unknown) both tie: the card's own copy.
	if id, ok := u.measurableCopy(film, card, true); !ok || id != idEnglish {
		t.Fatalf("picked %s ok=%v, want the card's own copy", id, ok)
	}
	u.reserve.budgets = map[string]indexerBudget{"One": {Indexer: "One", Enabled: true, Grabs: budgetCount{Limit: 50, Remaining: 40}}, "Two": {Indexer: "Two", Enabled: true, Grabs: budgetCount{}}}
	// Two has no daily limit: it has the most grabs to spare.
	if id, ok := u.measurableCopy(film, card, true); !ok || id != idDanish {
		t.Fatalf("picked %s ok=%v, want the unlimited indexer's copy", id, ok)
	}
	// Not a copy from an indexer that was switched off since,
	u.reserve.budgets["Two"] = indexerBudget{Indexer: "Two", Grabs: budgetCount{}}
	if id, ok := u.measurableCopy(film, card, true); !ok || id != idEnglish {
		t.Fatalf("picked %s ok=%v, want the card's own copy, not a switched-off indexer's", id, ok)
	}
	// nor one listed by an earlier search than the card's.
	u.reserve.budgets["Two"] = indexerBudget{Indexer: "Two", Enabled: true, Grabs: budgetCount{}}
	u.mu.Lock()
	info := u.choices[idDanish]
	info.seenAt = time.Now().Add(-time.Hour)
	u.choices[idDanish] = info
	u.mu.Unlock()
	if id, ok := u.measurableCopy(film, card, true); !ok || id != idEnglish {
		t.Fatalf("picked %s ok=%v, want the card's own copy, not an older search's", id, ok)
	}
	u.mu.Lock()
	info.seenAt = time.Now()
	u.choices[idDanish] = info
	u.mu.Unlock()
	u.reserve.budgets["Two"] = indexerBudget{Indexer: "Two", Enabled: true, Grabs: budgetCount{Limit: 50, Remaining: 40}}
	if id, ok := u.measurableCopy(film, card, true); !ok || id != idEnglish {
		t.Fatalf("picked %s ok=%v, want the card's own copy on a tie", id, ok)
	}
}

func TestPremeasureSearchSpacingPreventsConcurrentCollisions(t *testing.T) {
	t.Cleanup(setPremeasureSearchGap(60 * time.Millisecond))
	var mu sync.Mutex
	var starts, ends []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/streaming/search" {
			start := time.Now()
			time.Sleep(70 * time.Millisecond) // longer than gap, like a two-step series search
			end := time.Now()
			mu.Lock()
			starts = append(starts, start)
			ends = append(ends, end)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"providers": []map[string]any{{"name": "NZBgeek", "state": "complete"}},
				"releases":  []any{},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	makeAddon := func(imdb string) *addon {
		snap := filepath.Join(t.TempDir(), "snapshot.json")
		body, _ := json.Marshal(map[string]any{"catalogs": map[string]any{
			"row": []map[string]any{{"id": imdb, "type": "movie", "name": "Film " + imdb, "releaseInfo": "2024"}},
		}})
		if err := os.WriteFile(snap, body, 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), MMBaseURL: server.URL, MMOwnerToken: "owner", AddonToken: testToken, CatalogSnapshot: snap}
		return newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{})
	}
	a1 := makeAddon("tt0000011")
	a2 := makeAddon("tt0000012")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := a1.usenet.premeasureSearch(t.Context(), target{Kind: "movie", IMDb: "tt0000011"}); err != nil {
			t.Errorf("search 1: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := a2.usenet.premeasureSearch(t.Context(), target{Kind: "movie", IMDb: "tt0000012"}); err != nil {
			t.Errorf("search 2: %v", err)
		}
	}()
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 2 {
		t.Fatalf("expected 2 searches, got %d", len(starts))
	}
	if gapAfterFinish := starts[1].Sub(ends[0]); gapAfterFinish < 45*time.Millisecond {
		t.Fatalf("second premeasure search did not wait after first finished: start2-end1=%v, want >= 45ms", gapAfterFinish)
	}

	// Incomplete searches (slow providers still running in the background) double
	// the post-search cooldown before the next worker starts.
	setPremeasureSearchGap(60 * time.Millisecond)
	_, err := runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		time.Sleep(premeasureCacheSkip + 5*time.Millisecond)
		return nil, true, nil
	})
	if err != nil {
		t.Fatalf("incomplete paced search: %v", err)
	}
	afterIncomplete := time.Now()
	_, err = runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		return nil, false, nil
	})
	if err != nil {
		t.Fatalf("follow-up paced search: %v", err)
	}
	if waited := time.Since(afterIncomplete); waited < 95*time.Millisecond {
		t.Fatalf("expected doubled cooldown after incomplete search, waited %v (want >= 95ms)", waited)
	}

	// Context cancellation stops waiting promptly instead of blocking for the gap.
	setPremeasureSearchGap(5 * time.Second)
	_, _ = runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		time.Sleep(premeasureCacheSkip + 5*time.Millisecond)
		return nil, false, nil
	})
	cancelCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runPacedPremeasureSearch(cancelCtx, func() ([]streamEntry, bool, error) {
		t.Fatal("cancelled premeasure search should not run")
		return nil, false, nil
	}); err == nil {
		t.Fatal("expected cancelled context to abort premeasure search wait")
	}
}

const (
	idUHD    = "5e1d8a64-0000-4000-8000-000000000101"
	idWeb    = "5e1d8a64-0000-4000-8000-000000000102"
	idBluRay = "5e1d8a64-0000-4000-8000-000000000103"
)

func TestPremeasureExploresOneLikelyUploadWithoutADanishHint(t *testing.T) {
	releases := []usenetRelease{
		{ID: idUHD, Title: "Film.2019.2160p.BluRay.REMUX-U", Indexer: "One"},
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	// Danish speech, although no name says so (like a Nordic Blu-ray).
	m := &premeasureMM{releases: releases, audio: map[string][]string{idBluRay: {"da", "en"}, idWeb: {"en"}, idUHD: {"en"}}}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(1)
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureCovered || len(result.Attempts) != 1 || !result.Attempts[0].Explored || result.Attempts[0].Release != releases[2].Title {
		t.Fatalf("Blu-ray 1080p not explored first: %+v", result)
	}
	if a.usenet.exploreLeft.Load() != 0 {
		t.Fatal("budget not used")
	}
}

func TestPremeasureExploresAtMostOneUploadPerFilmAndOnlyWithinBudget(t *testing.T) {
	releases := []usenetRelease{
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	m := &premeasureMM{releases: releases, audio: map[string][]string{idBluRay: {"en"}, idWeb: {"da"}}}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(5)
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureMissing || len(result.Attempts) != 1 || !strings.Contains(result.Reason, "den mest sandsynlige blev målt: 1 uden dansk tale") {
		t.Fatalf("result = %+v", result)
	}
	if a.usenet.exploreLeft.Load() != 4 {
		t.Fatalf("budget = %d", a.usenet.exploreLeft.Load())
	}
	// Without budget nothing is measured.
	b := newPremeasureAddon(t, &premeasureMM{releases: releases[:1], audio: map[string][]string{idWeb: {"da"}}}, "en")
	if result := b.premeasureOne(context.Background(), b.premeasureFilms()[0]); len(result.Attempts) != 0 || !strings.Contains(result.Reason, "tyder på dansk tale (hverken navn eller indexer)") {
		t.Fatalf("explored without budget: %+v", result)
	}
}

func TestExploreRankSkipsKindsThatRarelyHaveDanishSpeech(t *testing.T) {
	for title, want := range map[string]bool{
		"Film.2019.2160p.WEB-DL-U":        false,
		"Film.2019.1080p.DV.WEB-DL-D":     false,
		"Film.2019.1080p.Retail.WEB-DL-R": true,
		"Film.2019.720p.HDTV-H":           true,
	} {
		if _, ok := exploreRank(usenetRelease{Title: title}, nil); ok != want {
			t.Errorf("%s: %v", title, ok)
		}
	}
	retail, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.Retail.WEB-DL-R"}, nil)
	bluray, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.BluRay.x264-B"}, nil)
	if !lessKey(retail[:], bluray[:]) {
		t.Error("retail is not tried before Blu-ray")
	}
}

func TestExplorePrefersReleaseGroupsWithMeasuredDanishAudio(t *testing.T) {
	groups := map[string]bool{"good": true}
	good, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Good"}, groups)
	plain, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Plain"}, groups)
	retail, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.Retail.WEB-DL-Plain"}, groups)
	if !lessKey(good[:], plain[:]) {
		t.Error("a group with measured Danish audio is not tried before an equally ranked other")
	}
	if !lessKey(retail[:], good[:]) {
		t.Error("a good group jumped ahead of a better-ranked kind")
	}
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	entries := []streamEntry{
		{release: usenetRelease{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-Plain", Indexer: "One"}},
		{release: usenetRelease{ID: idBluRay, Title: "Film.2019.1080p.WEB-DL-Good", Indexer: "Two"}},
	}
	film := target{Kind: "movie", IMDb: "tt0000001"}
	if next, ok := a.usenet.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("without group stats picked %+v ok=%v, want the first upload", next, ok)
	}
	a.usenet.exploreGroups = groups
	if next, ok := a.usenet.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idBluRay {
		t.Fatalf("with group stats picked %+v ok=%v, want the measured group", next, ok)
	}
}
