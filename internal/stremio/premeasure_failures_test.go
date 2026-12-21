package stremio

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setNight(a *addon, days int) {
	a.clock = newFakePremeasureClock(time.Now().In(copenhagen).AddDate(0, 0, days))
}

func TestNightJobStopsRepeatingFailedUploads(t *testing.T) {
	const film = "tt0000001"
	movie := target{Kind: "movie", IMDb: film}
	info := choiceInfo{target: movie, title: "Film.2019.NORDiC.1080p-B", indexer: "One", healthKey: healthKey("One", "Film.2019.NORDiC.1080p-B", "", "")}
	for _, test := range []struct {
		name string
		err  error
		// skipped after each night
		want []bool
	}{
		{"dead", errDeadRelease, []bool{true}},
		{"the pack lacks the episode", &prepareFailure{safe: true, skipBlock: true, episodeMissing: true}, []bool{true}},
		{"could not be opened", &prepareFailure{safe: true, countable: true}, []bool{false, true}},
		{"not delivered by the indexer", &prepareFailure{safe: true}, []bool{false, false, true}},
		{"AltMount is down", &prepareFailure{skipBlock: true}, []bool{false, false, false, false}},
		{"cancelled", context.Canceled, []bool{false, false, false, false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := newPremeasureAddon(t, &premeasureMM{}, "en")
			for night, want := range test.want {
				setNight(a, night)
				// Two attempts in one night count once.
				a.usenet.noteNightError(movie, info, "x", test.err)
				a.usenet.noteNightError(movie, info, "x", test.err)
				if got := a.usenet.nightSkips(movie)[info.healthKey]; got != want {
					t.Fatalf("night %d: skipped=%v, want %v", night+1, got, want)
				}
			}
			if last := test.want[len(test.want)-1]; !last {
				return
			}
			// It survives a restart, and only counts for this title.
			restarted := newAddon(a.cfg, a.mm, cinemeta{})
			restarted.usenet.loadPremeasured()
			setNight(restarted, len(test.want))
			if !restarted.usenet.nightSkips(movie)[info.healthKey] {
				t.Fatal("forgotten after a restart")
			}
			if len(restarted.usenet.nightSkips(target{Kind: "movie", IMDb: "tt0000002"})) != 0 {
				t.Fatal("skipped for another title")
			}
			// After its week it is tried again, from the start.
			setNight(restarted, len(test.want)+8)
			if restarted.usenet.nightSkips(movie)[info.healthKey] {
				t.Fatal("still skipped after a week")
			}
		})
	}
}

func TestNightJobGivesTheSkippedUploadsTurnToTheNext(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{
			{ID: idEnglish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-B", Indexer: "One"},
			{ID: idDanish, Title: "Film.2019.NORDiC.ENG.2160p.WEB-DL-A", Indexer: "One"},
		},
		audio:   map[string][]string{idDanish: {"en", "da"}},
		failing: map[string]bool{idEnglish: true, idDanish: true}, // 422: the articles are gone
	}
	a := newPremeasureAddon(t, m, "en")
	film := a.premeasureFilms()[0]
	if result := a.premeasureOne(context.Background(), film); result.Outcome == premeasureCovered || len(m.prepares) != 2 || !strings.Contains(result.Reason, "2 kunne ikke klargøres") {
		t.Fatalf("first night: %+v after %v", result, m.prepares)
	}
	// Next night the viewers' hiding is over (simulated), the memory is not.
	a.usenet.mu.Lock()
	a.usenet.dead, a.usenet.blocked = map[string]time.Time{}, map[string]time.Time{}
	a.usenet.mu.Unlock()
	setNight(a, 1)
	result := a.premeasureOne(context.Background(), film)
	if len(m.prepares) != 2 {
		t.Fatalf("second night prepared them again: %v", m.prepares)
	}
	if !result.Limited {
		t.Fatal("the title rests for a week, so a new upload tomorrow is not seen")
	}
	if result.Outcome == premeasureCovered || !strings.Contains(result.Reason, "2 udgaver fejlede de seneste nætter") {
		t.Fatalf("second night: %+v", result)
	}
	// The same while the dead uploads are hidden from everybody, so that the
	// list is empty.
	a.usenet.mu.Lock()
	for _, release := range m.releases {
		a.usenet.dead[releaseHealthKey(release)] = time.Now()
	}
	a.usenet.mu.Unlock()
	setNight(a, 2)
	if result = a.premeasureOne(context.Background(), film); !result.Limited || !strings.Contains(result.Reason, "2 udgaver fejlede de seneste nætter") {
		t.Fatalf("with the dead uploads hidden: %+v", result)
	}
	// The owner's own retry tries everything again.
	a.usenet.mu.Lock()
	clear(a.usenet.dead)
	a.usenet.mu.Unlock()
	if result := a.premeasureOneWith(context.Background(), film, true); len(result.Attempts) != 2 {
		t.Fatalf("forced retry skipped them: %+v", result)
	}
}

func TestCorruptedUploadIsHiddenForAWeek(t *testing.T) {
	status := "corrupted"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/streaming/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"status":"`+status+`"}}`)
	}))
	defer server.Close()
	newService := func() *usenetService {
		cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), MMBaseURL: server.URL}
		return newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{}).usenet
	}
	isDead := func(u *usenetService, key string) bool {
		u.mu.Lock()
		defer u.mu.Unlock()
		_, dead := u.dead[key]
		return dead
	}
	single := choiceInfo{target: target{Kind: "movie", IMDb: "tt1"}, title: "Film.2019-A", indexer: "One", healthKey: "single"}
	pack := choiceInfo{target: target{Kind: "series", IMDb: "tt2", Season: 1, Episode: 1}, title: "Show.S01-A", indexer: "One", healthKey: "pack", seasonPack: true}
	const file = "/nuvio/Film/movie.mkv"

	u := newService()
	own := func(u *usenetService, id string, fromThisUpload bool) {
		done := make(chan struct{})
		close(done)
		u.mu.Lock()
		u.streams[id] = &preparedStream{URL: file, Own: fromThisUpload, done: done}
		u.mu.Unlock()
	}
	own(u, idPlain, false)
	if u.hideCorruptedUpload(idPlain, file, single) || isDead(u, "single") {
		t.Fatal("another indexer's copy was hidden for a file that is not its own")
	}
	own(u, idPlain, true)
	own(u, idTag, true)
	u.markUnhealthyChoice(idPlain, file, single)
	u.hideCorruptedUpload(idTag, file, pack)
	if !isDead(u, "single") {
		t.Fatal("a corrupted upload comes back after two hours")
	}
	if isDead(u, "pack") {
		t.Fatal("one bad episode hid the whole season pack for a week")
	}
	status = "degraded"
	u = newService()
	own(u, idPlain, true)
	u.markUnhealthyChoice(idPlain, file, single)
	if isDead(u, "single") {
		t.Fatal("a degraded file may heal, but was hidden for a week")
	}
}

func TestNightsBeforeSkipIgnoresUnknownErrors(t *testing.T) {
	if got := nightsBeforeSkip(nil); got != 0 {
		t.Fatalf("nil = %d", got)
	}
	if got := nightsBeforeSkip(errors.New("AltMount kunne ikke vælge én videofil")); got != nightsForFailed {
		t.Fatalf("ambiguous = %d", got)
	}
}

func TestPremeasureRefusesAFileAltMountCallsBroken(t *testing.T) {
	for _, test := range []struct {
		status string
		nights int
		dead   bool
	}{{"healthy", 0, false}, {"degraded", nightsForUncertain, false}, {"corrupted", nightsForFinal, true}} {
		t.Run(test.status, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "nuvio", "Film"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "nuvio", "Film", "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/streaming/health" {
					_, _ = io.WriteString(w, `{"data":{"status":"`+test.status+`"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"data":{"path":"/nuvio/Film/movie.mkv"}}`)
			}))
			defer server.Close()
			cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: server.URL}
			u := newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{}).usenet
			u.choices[idPlain] = choiceInfo{target: target{Kind: "movie", IMDb: "tt0000001"}, title: "Film.2019-A", indexer: "One", healthKey: "own"}
			_, err := u.premeasurePrepare(t.Context(), idPlain)
			if got := nightsBeforeSkip(err); got != test.nights || (err == nil) != (test.status == "healthy") {
				t.Fatalf("err=%v nights=%d, want %d", err, got, test.nights)
			}
			u.mu.Lock()
			_, dead := u.dead["own"]
			u.mu.Unlock()
			restarted := newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{}).usenet
			if test.status == "healthy" && (!restarted.ownFile(idPlain, "/nuvio/Film/movie.mkv", choiceInfo{}) || restarted.ownFile(idTag, "/nuvio/Film/movie.mkv", choiceInfo{})) {
				t.Fatal("after a restart it is not known whose file this is")
			}
			if dead != test.dead {
				t.Fatalf("hidden for a week = %v, want %v", dead, test.dead)
			}
		})
	}
}
