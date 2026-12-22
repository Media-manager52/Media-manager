package stremio

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// preparedFixture is an addon with one readable file on the AltMount mount.
func preparedFixture(t *testing.T, raw string) config {
	t.Helper()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}
	file := filepath.Join(cfg.AltMountRoot, raw)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func playChoice(a *addon, byteRange string) (int, string) {
	request := httptest.NewRequest(http.MethodGet, "/usenet/"+choiceID, nil)
	request.SetPathValue("release", choiceID)
	request.Header.Set("Range", byteRange)
	response := httptest.NewRecorder()
	a.usenetPlay(response, request)
	body, _ := io.ReadAll(response.Body)
	return response.Code, string(body)
}

// The list was shown before another viewer's copy of the same release became
// ready. Playing it then reuses that file, and a restart in the middle of the
// film must not end the playback.
func TestReusedCopyKeepsPlayingAfterARestart(t *testing.T) {
	const raw = "/nuvio/Movie.2020/movie.mkv"
	for _, test := range []struct {
		name  string
		info  usenetRelease
		of    target
		ready func(u *usenetService, info choiceInfo)
	}{
		{"film", usenetRelease{ID: choiceID, Title: "Movie.2020"}, target{Kind: "movie", IMDb: "tt1234567"},
			func(u *usenetService, _ choiceInfo) { u.rememberPrepared(raw, "Movie.2020") }},
		{"season pack", usenetRelease{ID: choiceID, Title: "Show.S01.1080p"}, target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2},
			func(u *usenetService, info choiceInfo) { u.rememberPack(info, "/nuvio/Show.S01/Show.S01E02.mkv") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := raw
			if test.of.Kind == "series" {
				path = "/nuvio/Show.S01/Show.S01E02.mkv"
			}
			cfg := preparedFixture(t, path)
			a := newAddon(cfg, nil, cinemeta{})
			a.usenet.rememberChoice(test.info, test.of, "Title", 2020, false)
			if _, err := os.Stat(a.usenet.recordPath(choiceID)); err == nil {
				t.Fatal("a copy that is not ready must not have a file yet")
			}
			test.ready(a.usenet, a.usenet.choice(choiceID))
			if status, body := playChoice(a, "bytes=0-"); status != http.StatusPartialContent || body != "0123456789" {
				t.Fatalf("start: %d %q", status, body)
			}
			restarted := newAddon(cfg, nil, cinemeta{})
			if status, body := playChoice(restarted, "bytes=6-"); status != http.StatusPartialContent || body != "6789" {
				t.Fatalf("after a restart: %d %q", status, body)
			}
		})
	}
}

// AltMount reported a prepared file broken. A restart must not make that file
// a ready title again.
func TestBrokenReadyFileStaysBlockedAfterARestart(t *testing.T) {
	const raw = "/nuvio/Movie.2020/movie.mkv"
	cfg := preparedFixture(t, raw)
	a := newAddon(cfg, nil, cinemeta{})
	a.usenet.rememberPrepared(raw, "Movie.2020")
	a.usenet.rememberChoice(usenetRelease{ID: choiceID, Title: "Movie.2020"}, target{Kind: "movie", IMDb: "tt1234567"}, "Movie", 2020, false)
	if _, ready := newAddon(cfg, nil, cinemeta{}).usenet.preparedFor("Movie.2020"); !ready {
		t.Fatal("a healthy file must stay ready after a restart")
	}
	a.usenet.evictPreparedByPath(raw)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(cfg.UsenetStateDir, "release-health.json")); err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got, ready := newAddon(cfg, nil, cinemeta{}).usenet.preparedFor("Movie.2020"); ready {
		t.Fatalf("a broken file came back as ready: %s", got)
	}
}
