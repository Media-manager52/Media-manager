package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedPackURLSurvivesRestartBeforeFirstPlayAndSeeking(t *testing.T) {
	for _, kids := range []bool{false, true} {
		t.Run(map[bool]string{false: "owner", true: "kids"}[kids], func(t *testing.T) {
			root := t.TempDir()
			for _, episode := range []string{"01", "02"} {
				full := filepath.Join(root, "nuvio", "Show.S01", "Show.S01E"+episode+".mkv")
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				body := "0123456789"
				if episode == "02" {
					body = "ABCDEFGHIJ"
				}
				if err := os.WriteFile(full, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: testToken, KidsMode: kids}
			makeAddon := func() *addon {
				a := newAddon(cfg, nil, cinemeta{})
				a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt1234567": {ID: "tt1234567", Type: "series"}}})
				return a
			}
			a := makeAddon()
			first := "/nuvio/Show.S01/Show.S01E01.mkv"
			a.usenet.history.Packs = []savedPack{{Kind: "series", IMDb: "tt1234567", Title: "Show", Season: 1, Episode: 1, Release: "Show.S01", URL: first, Path: first, PreparedAt: time.Now()}}
			selected := target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2}
			streams, ok := a.usenet.savedPackStreams(selected)
			if !ok || len(streams) != 1 {
				t.Fatal("saved pack missing")
			}
			link := streams[0]["url"].(string)
			parsed, _ := url.Parse(link)
			id := filepath.Base(parsed.Path)
			if !releaseIDPattern.MatchString(id) {
				t.Fatal("ready link is not a supported release ID")
			}
			// Repeated listings reuse one durable record for this exact episode.
			again, _ := a.usenet.savedPackStreams(selected)
			if again[0]["url"] != link {
				t.Fatal("listing changed the ready link")
			}
			selected.Episode = 1
			other, _ := a.usenet.savedPackStreams(selected)
			if other[0]["url"] == link {
				t.Fatal("different episodes shared a ready link")
			}
			for byteRange, expected := range map[string]string{"bytes=2-4": "CDE", "bytes=7-9": "HIJ"} {
				// Neither choices nor watch history is needed in the fresh process.
				a = makeAddon()
				r := httptest.NewRequest("GET", parsed.Path, nil)
				r.Header.Set("Range", byteRange)
				w := httptest.NewRecorder()
				a.routes().ServeHTTP(w, r)
				if w.Code != http.StatusPartialContent || w.Body.String() != expected {
					t.Fatalf("restart playback failed: %d %q", w.Code, w.Body.String())
				}
			}
			if kids {
				a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{}})
				w := httptest.NewRecorder()
				a.routes().ServeHTTP(w, httptest.NewRequest("GET", parsed.Path, nil))
				if w.Code != http.StatusNotFound {
					t.Fatal("durable link bypassed the current kids allowlist")
				}
			}
		})
	}
}

func TestReusedReleaseChoiceSurvivesRestartWithoutPreparingAgain(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "Movie.2020"), 0700); err != nil {
		t.Fatal(err)
	}
	prepared := "/nuvio/Movie.2020/movie.mkv"
	if err := os.WriteFile(filepath.Join(root, strings.TrimPrefix(prepared, "/")), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root}
	a := newAddon(cfg, nil, cinemeta{})
	a.usenet.rememberPrepared(prepared, "Movie.2020")
	a.usenet.rememberChoice(usenetRelease{ID: choiceID, Title: "Movie.2020"}, target{Kind: "movie", IMDb: "tt1234567"}, "Movie", 2020, false)
	a = newAddon(cfg, nil, cinemeta{})
	if got, err := a.usenet.prepare(context.Background(), choiceID); err != nil || got != prepared {
		t.Fatalf("reused choice lost its durable path: %q %v", got, err)
	}
}
