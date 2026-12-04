package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const choiceID = "11111111-1111-4111-8111-111111111111"

func TestUsenetMediaInfoPresentation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	r := usenetRelease{ID: choiceID, Title: "Example.2020.2160p", Indexer: "Example indexer", Facts: []releaseFact{{Name: "resolution", Values: []string{"2160p"}, State: "observed"}, {Name: "audio_languages", Values: []string{"da"}, State: "observed"}}}
	if strings.Contains(r.subtitleLabel(), "🇩🇰") {
		t.Fatal("Danish audio became subtitle badge")
	}
	r.Facts = append(r.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"da", "en"}, State: "observed"})
	stream := a.usenet.releaseStream(r, cardPlain)
	title := stream["title"].(string)
	if title != "Dansk tale · Danske undertekster" {
		t.Fatal(title)
	}
	if name := stream["name"].(string); name != "4K" {
		t.Fatalf("name=%q, want a short quality label without the addon name", name)
	}
	if strings.Contains(stream["url"].(string), "api-key") {
		t.Fatal("key in URL")
	}
	r.Facts[len(r.Facts)-1].State = "conflicting"
	if strings.Contains(r.subtitleLabel(), "🇩🇰") {
		t.Fatal("conflicting subtitles badged")
	}
}
func TestUsenetExactPreparationRangeAndRestart(t *testing.T) {
	var prepares atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/streaming/releases/"+choiceID+"/prepare" || r.Header.Get("Authorization") != "Bearer owner" {
			t.Errorf("wrong MM request %s %s", r.Method, r.URL.Path)
			http.Error(w, "bad", 400)
			return
		}
		prepares.Add(1)
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/Example.2020/example.mkv","name":"example.mkv","queue_item_id":3}}`))
	}))
	defer mm.Close()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "Example.2020"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nuvio", "Example.2020", "example.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, e := a.usenet.prepare(context.Background(), choiceID); e != nil || got != "/nuvio/Example.2020/example.mkv" {
				t.Error(got, e)
			}
		}()
	}
	wg.Wait()
	if prepares.Load() != 1 {
		t.Fatalf("duplicate preparation: %d", prepares.Load())
	}
	// A fresh process uses the durable path; seeking does not prepare again.
	a = newAddon(cfg, nil, cinemeta{})
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "234" || w.Header().Get("Content-Range") == "" {
		t.Fatalf("range playback failed: %d %s", w.Code, w.Body)
	}
	if prepares.Load() != 1 {
		t.Fatal("restart caused another preparation")
	}
	for _, escape := range []string{"/../etc/passwd", "/nuvio/../../x", "http://evil.example/api/files/stream?path=/../x&download_key=x", "relative/path.mkv"} {
		if a.usenet.validPrepared(escape) {
			t.Fatalf("%q accepted as a prepared stream", escape)
		}
	}
}

// State written before Media Manager prepared streams holds AltMount's stream
// URL with its download key. It must keep playing, and loading it must remove
// the key from disk.
func TestUsenetLegacyPreparedURLKeepsPlayingWithoutItsKey(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "Old.Release"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nuvio", "Old.Release", "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	legacy, _ := json.Marshal(preparedStream{URL: "http://altmount:8080/api/files/stream?path=%2Fnuvio%2FOld.Release%2Fmovie.mkv&download_key=private-download-key", At: time.Now()})
	if err := os.WriteFile(filepath.Join(state, choiceID+".json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	history := `{"version":1,"packs":[{"kind":"series","imdb":"tt1","season":1,"release":"Old.S01","url":"http://altmount:8080/api/files/stream?path=%2Fnuvio%2FOld.Release%2Fmovie.mkv&download_key=private-download-key","path":"/nuvio/Old.Release/movie.mkv","episode":1,"prepared_at":"` + time.Now().UTC().Format(time.RFC3339) + `"}]}`
	if err := os.WriteFile(filepath.Join(state, "watch-history.json"), []byte(history), 0o600); err != nil {
		t.Fatal(err)
	}
	expired, _ := json.Marshal(preparedStream{URL: "http://altmount:8080/api/files/stream?path=%2Fnuvio%2FOld.Release%2Fmovie.mkv&download_key=private-download-key", At: time.Now().Add(-72 * time.Hour)})
	if err := os.WriteFile(filepath.Join(state, "expired-choice.json"), expired, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "234" {
		t.Fatalf("legacy prepared stream did not play: %d %q", w.Code, w.Body.String())
	}
	entries, _ := os.ReadDir(state)
	for _, entry := range entries {
		raw, _ := os.ReadFile(filepath.Join(state, entry.Name()))
		if strings.Contains(string(raw), "download_key") || strings.Contains(string(raw), "private-download-key") {
			t.Fatalf("%s still holds AltMount's download key: %s", entry.Name(), raw)
		}
	}
}
func TestUsenetInterruptedPreparationDoesNotRepeat(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, choiceID+".json"), []byte(`{"at":"2026-10-25T00:00:00Z"}`), 0600)
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: dir}, nil, cinemeta{})
	if _, err := a.usenet.prepare(context.Background(), choiceID); err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("unexpected error %v", err)
	}
}
func TestQualityEvidenceAcceptsBothAPISchemas(t *testing.T) {
	var f managedFile
	if err := json.Unmarshal([]byte(`{"quality_evidence_state":"release_evidence","quality_evidence":[{"name":"subtitle_languages","state":"observed","values":["da"]}]}`), &f); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{}, nil, cinemeta{})
	if !strings.Contains(a.fileStream(f)["title"].(string), "Danske undertekster") {
		t.Fatal("release evidence schema lost the Danish subtitles")
	}
	if err := json.Unmarshal([]byte(`{"quality_evidence_state":"media_info","quality_evidence":{"subtitle_tracks":[{}],"facts":{"subtitle_languages":["da"]}}}`), &f); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.fileStream(f)["title"].(string), "Danske undertekster") {
		t.Fatal("media info schema lost the Danish subtitles")
	}
}

func TestUsenetPlaybackUsesMountedPreparedFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nuvio", "example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "movie.mkv"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	raw := "http://altmount:8080/api/files/stream?path=%2Fnuvio%2Fexample%2Fmovie.mkv&download_key=private"
	if err := a.usenet.save(choiceID, &preparedStream{URL: raw, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "234" || !strings.Contains(w.Header().Get("Content-Range"), "/10") {
		t.Fatalf("mounted range playback failed: %d %q %s", w.Code, w.Body.String(), w.Header().Get("Content-Range"))
	}
}

func TestUsenetFallsBackToPreparedRelease(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nuvio", "Working.Release.mm-abcdef12")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	working := preparedStream{URL: "http://altmount:8080/api/files/stream?path=%2Fnuvio%2FWorking.Release.mm-abcdef12%2Fmovie.mkv&download_key=private", At: time.Now()}
	raw, _ := json.Marshal(working)
	if err := os.WriteFile(filepath.Join(state, "working-choice.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	deadKey := healthKey("NZBFinder", "Dead.Release", "", "")
	workingKey := healthKey("NZBFinder", "Working.Release", "", "")
	a.usenet.choices[choiceID] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, year: 2020, indexer: "NZBFinder", title: "Dead.Release", evidence: "🇩🇰 Danish subtitles · Indexer reported", size: 100, healthKey: deadKey}
	a.usenet.choices["working-choice"] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, year: 2020, indexer: "NZBFinder", title: "Working.Release", evidence: "🇩🇰 Danish subtitles · Indexer reported", size: 10, healthKey: workingKey}
	ready := a.usenet.releaseStream(usenetRelease{ID: "working-choice", Title: "Working.Release", Indexer: "NZBFinder", Facts: []releaseFact{{Name: "resolution", Values: []string{"1080p"}, State: "observed"}}}, cardPlain)
	if !strings.HasPrefix(ready["title"].(string), "Starter med det samme") || ready["name"] != "1080p" {
		t.Fatalf("prepared release was not marked ready: %v", ready["title"])
	}
	reuseID := "22222222-2222-4222-8222-222222222222"
	a.usenet.choices[reuseID] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, year: 2020, indexer: "NZBFinder", title: "Working.Release", evidence: "🇩🇰 Danish subtitles · Indexer reported", size: 10, healthKey: workingKey}
	reuse := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+reuseID, nil)
	reuse.Header.Set("Range", "bytes=2-4")
	reuseRecorder := httptest.NewRecorder()
	a.routes().ServeHTTP(reuseRecorder, reuse)
	if reuseRecorder.Code != http.StatusPartialContent || reuseRecorder.Body.String() != "234" {
		t.Fatalf("prepared title reuse failed: %d %q", reuseRecorder.Code, reuseRecorder.Body.String())
	}
	dead, _ := json.Marshal(preparedStream{Error: "The indexer could not deliver this release", At: time.Now()})
	if err := os.WriteFile(filepath.Join(state, choiceID+".json"), dead, 0o600); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "234" {
		t.Fatalf("fallback playback failed: %d %q", w.Code, w.Body.String())
	}
	if !a.usenet.isBlocked(deadKey) {
		t.Fatal("failed release was not marked unavailable")
	}
}

func TestUsenetPreflightPersistsUnavailableRelease(t *testing.T) {
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/bad/nzb") {
			http.Error(w, `{"error":{"code":"release_not_found"}}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("<nzb/>"))
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner"}
	a := newAddon(cfg, nil, cinemeta{})
	badKey := healthKey("NZBFinder", "Bad.Release", "", "")
	goodKey := healthKey("NZBFinder", "Good.Release", "", "")
	a.usenet.preflight(context.Background(), []probeCandidate{
		{id: "bad", indexer: "NZBFinder", title: "Bad.Release", key: badKey},
		{id: "good", indexer: "NZBFinder", title: "Good.Release", key: goodKey},
	})
	if !a.usenet.isBlocked(badKey) {
		t.Fatal("failed probe did not hide the release")
	}
	if a.usenet.isBlocked(goodKey) {
		t.Fatal("successful probe hid the release")
	}
	restarted := newAddon(cfg, nil, cinemeta{})
	if !restarted.usenet.isBlocked(badKey) {
		t.Fatal("release health did not survive restart")
	}
}

func TestUsenetDeadProbeBlocksOnlyItsCopy(t *testing.T) {
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"release_not_found"}}`, http.StatusNotFound)
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner"}
	a := newAddon(cfg, nil, cinemeta{})
	dead := healthKey("NZBFinder", "Dead.Release", "100", "group-a")
	live := healthKey("NZBFinder", "Dead.Release", "200", "group-b")
	a.usenet.preflight(context.Background(), []probeCandidate{
		{id: "dead", indexer: "NZBFinder", title: "Dead.Release", key: dead},
		{id: "live", indexer: "NZBFinder", title: "Dead.Release", key: live},
	})
	if !a.usenet.isBlocked(dead) || !a.usenet.isBlocked(live) {
		t.Fatal("dead 503 copies were not hidden")
	}
}

func TestUsenetTransientProbeKeepsRelease(t *testing.T) {
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"streaming_retrieval_unavailable"}}`, http.StatusServiceUnavailable)
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner"}
	a := newAddon(cfg, nil, cinemeta{})
	key := healthKey("NZBFinder", "Live.Release", "100", "group")
	a.usenet.preflight(context.Background(), []probeCandidate{{id: "live", indexer: "NZBFinder", title: "Live.Release", key: key}})
	if a.usenet.isBlocked(key) {
		t.Fatal("a transient 503 hid the release")
	}
}

func TestUsenetReleasePresentationIsCompact(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	r := usenetRelease{ID: choiceID, Title: "Example.2026.1080p", Indexer: "NZBFinder", Sources: 3, Facts: []releaseFact{
		{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
		{Name: "source", Values: []string{"bluray"}, State: "observed"},
		{Name: "video_codec", Values: []string{"hevc"}, State: "observed"},
		{Name: "audio_codec", Values: []string{"eac3_atmos"}, State: "observed"},
		{Name: "size", Values: []string{"5000000000"}, State: "observed"},
		{Name: "subtitle_languages", Values: []string{"da", "en", "de", "fr", "es", "it", "nl", "sv", "no", "fi"}, State: "observed"},
	}}
	stream := a.usenet.releaseStream(r, cardPlain)
	title := stream["title"].(string)
	want := "Danske undertekster · Dolby Atmos · Blu-ray"
	if title != want {
		t.Fatalf("stream title:\n%s\nwant:\n%s", title, want)
	}
	hints := stream["behaviorHints"].(map[string]any)
	if hints["filename"] != r.Title+".mkv" || hints["videoSize"] != int64(5000000000) || stream["url"] != a.baseURL()+"/usenet/"+choiceID || hints["bingeGroup"] != "media-manager-1080p" {
		t.Fatal("compact cards changed the original filename, size or playback target")
	}
	for _, noise := range []string{"Prepare on play", "sources", "Unknown", "Media Manager", "NZBFinder", "Indekser", "HEVC", "\n"} {
		if strings.Contains(title+stream["name"].(string), noise) {
			t.Fatalf("stream card still shows %q: %s", noise, title)
		}
	}
}

func TestUsenetLabelsNordicReleaseTag(t *testing.T) {
	r := usenetRelease{Title: "MobLand.S01E01.NORDiC.1080p.WEB-DL.H.264-TWASERiES"}
	if label := r.subtitleLabel(); label != "🇩🇰 Danish subtitles · Release tag" {
		t.Fatalf("label = %q", label)
	}
	plain := usenetRelease{Title: "MobLand.S01E01.1080p.WEB-DL.H.264"}
	if label := plain.subtitleLabel(); label != "Danish subtitles · Unknown" {
		t.Fatalf("plain label = %q", label)
	}
	notTag := usenetRelease{Title: "The.Danish.Girl.2025.1080p.WEB-DL"}
	if label := notTag.subtitleLabel(); label != "Danish subtitles · Unknown" {
		t.Fatalf("ordinary title label = %q", label)
	}
	oldBoys := usenetRelease{Title: "Seal.Team.S01E01.NORDiC.720p.WEB-DL.H.265.DD5.1-CiNEMiX.DANiSH"}
	if label := oldBoys.subtitleLabel(); label != "🇩🇰 Danish subtitles · Release tag" {
		t.Fatalf("OldBoys DANiSH label = %q", label)
	}
}

func TestUsenetHealthKeyDistinguishesCopies(t *testing.T) {
	a := healthKey("NZBFinder", "MobLand.S01E01.NORDiC", "100", "group-a")
	b := healthKey("NZBFinder", "MobLand.S01E01.NORDiC", "200", "group-b")
	if a == b {
		t.Fatal("health key collapsed distinct release copies")
	}
}

func TestQualityOrderPrefersResolutionThenSourceThenSize(t *testing.T) {
	withFacts := func(title string, facts ...releaseFact) usenetRelease {
		return usenetRelease{Title: title, Facts: facts}
	}
	res := func(value string) releaseFact {
		return releaseFact{Name: "resolution", Values: []string{value}, State: "inferred"}
	}
	source := func(value string) releaseFact {
		return releaseFact{Name: "source", Values: []string{value}, State: "inferred"}
	}
	size := func(value string) releaseFact {
		return releaseFact{Name: "size", Values: []string{value}, State: "observed"}
	}
	uhd := withFacts("Film.2160p.WEB-DL", res("2160p"), source("webdl"), size("10000000000"))
	hd := withFacts("Film.1080p.BluRay", res("1080p"), source("bluray"), size("20000000000"))
	if compareQuality(qualityOrder(uhd), qualityOrder(hd)) <= 0 {
		t.Fatal("2160p WEB-DL should rank above 1080p BluRay")
	}
	remux := withFacts("Film.2160p.REMUX", res("2160p"), source("bluray"), size("50000000000"))
	web := withFacts("Film.2160p.WEB-DL", res("2160p"), source("webdl"), size("50000000000"))
	if compareQuality(qualityOrder(remux), qualityOrder(web)) <= 0 {
		t.Fatal("REMUX should rank above WEB-DL at the same resolution")
	}
	big := withFacts("Film.2160p.WEB-DL.Large", res("2160p"), source("webdl"), size("90000000000"))
	if compareQuality(qualityOrder(big), qualityOrder(web)) <= 0 {
		t.Fatal("larger copy should rank higher at the same quality tier")
	}
	cam := withFacts("Film.2160p.HDCAM", res("2160p"), source("bluray"), size("90000000000"))
	if compareQuality(qualityOrder(cam), qualityOrder(hd)) >= 0 {
		t.Fatal("CAM should not outrank a real 1080p BluRay")
	}
	hdrip := withFacts("Film.1080p.HDRip", res("1080p"), source("webrip"), size("2000000000"))
	if qualityOrder(hdrip).dynamic != 0 {
		t.Fatal("HDRip must not be treated as HDR")
	}
	dv := withFacts("Film.2160p.REMUX.Dolby.Vision", res("2160p"), source("bluray"), size("50000000000"))
	sdr := withFacts("Film.2160p.REMUX.HDR", res("2160p"), source("bluray"), size("70000000000"))
	if compareQuality(qualityOrder(dv), qualityOrder(sdr)) <= 0 {
		t.Fatal("Dolby Vision should outrank HDR")
	}
	if !hasDolbyVision(usenetRelease{Title: "Film.2160p.REMUX.HDR10.DV.P7"}) {
		t.Fatal("DV tag in the release name was not recognised")
	}
	if hasDolbyVision(usenetRelease{Title: "Film.2160p.REMUX.HDR10"}) {
		t.Fatal("HDR10-only release was mislabeled as Dolby Vision")
	}
}

func TestReleaseNameDetection(t *testing.T) {
	type want struct {
		resolution int
		source     int
		dynamic    int
		audio      int
		codec      string
	}
	cases := []struct {
		title string
		want  want
	}{
		{"Movie.2024.2160p.UHD.BluRay.REMUX.DV.HDR10.DTS-HD.MA.7.1.Atmos", want{6, 6, 3, 9, ""}},
		{"Movie.2024.1080p.WEB-DL.DDP5.1.H.264", want{4, 4, 0, 5, "AVC"}},
		{"Movie.2024.720p.HDTV.x264.AAC", want{3, 2, 0, 2, "AVC"}},
		{"Movie.2024.2160p.WEBRip.HDR10Plus.EAC3.Atmos", want{6, 3, 2, 6, ""}},
		{"Movie.2024.1080p.BluRay.x264.DD5.1", want{4, 5, 0, 4, "AVC"}},
		{"Movie.2024.1080p.WEB-DL.HDRip", want{4, 4, 0, 0, ""}},
		{"Movie.2024.2160p.UHD.REMUX.HEVC.TrueHD.Atmos.7.1", want{6, 6, 0, 10, "HEVC"}},
		{"Movie.2024.1080p.WEB-DL.DTS-HD.MA.5.1", want{4, 4, 0, 8, ""}},
		{"Movie.2024.720p.HDCAM", want{0, 0, 0, 0, ""}},
	}
	for _, tc := range cases {
		q := qualityOrder(usenetRelease{Title: tc.title})
		if q.resolution != tc.want.resolution || q.source != tc.want.source || q.dynamic != tc.want.dynamic || q.audio != tc.want.audio {
			t.Errorf("%s: got res=%d source=%d dynamic=%d audio=%d, want %+v", tc.title, q.resolution, q.source, q.dynamic, q.audio, tc.want)
		}
		if codec := titleVideoCodec(tc.title); codec != tc.want.codec {
			t.Errorf("%s: codec=%q, want %q", tc.title, codec, tc.want.codec)
		}
	}
}

func TestReleaseDetailsFallBackToName(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	stream := a.usenet.releaseStream(usenetRelease{
		ID: "id", Indexer: "NZBFinder", Title: "Movie.2024.2160p.WEB-DL.HDR10Plus.DDP5.1.HEVC",
		Facts: []releaseFact{{Name: "size", Values: []string{"1000000000"}, State: "observed"}},
	}, cardPlain)
	title, _ := stream["title"].(string)
	if name := stream["name"].(string); name != "4K HDR10+" {
		t.Errorf("name=%q, want 4K HDR10+", name)
	}
	for _, want := range []string{"Dolby Digital+ 5.1 · Streamingtjeneste"} {
		if !strings.Contains(title, want) {
			t.Errorf("stream details %q missing %q", title, want)
		}
	}
}

func TestReleaseNameDTSX(t *testing.T) {
	q := qualityOrder(usenetRelease{Title: "Movie.2024.1080p.BluRay.DTS.X.7.1"})
	if q.audio < 10 {
		t.Fatalf("DTS:X audio rank = %d", q.audio)
	}
}

func TestReleaseNameSourceEdgeCases(t *testing.T) {
	cases := map[string]int{
		"Movie.2024.1080p.REMUX":    6,
		"Movie.2024.1080p.BluRay":   5,
		"Movie.2024.1080p.WEB-DL":   4,
		"Movie.2024.1080p.WEBRip":   3,
		"Movie.2024.1080p.HDRip":    3,
		"Movie.2024.1080p.HDTV":     2,
		"Movie.2024.1080p.DVDRip":   1,
		"Movie.2024.1080p.HDCAM":    0,
		"Movie.2024.1080p.CAMRip":   0,
		"Movie.2024.1080p.TELESYNC": 0,
	}
	for title, want := range cases {
		if got := titleSourceRank(title); got != want {
			t.Errorf("%s: source=%d, want %d", title, got, want)
		}
	}
}

func TestReleaseNameHDRAndAudioTags(t *testing.T) {
	if !hasHDR10Plus(usenetRelease{Title: "Movie.2160p.HDR10Plus"}) {
		t.Error("HDR10Plus not detected")
	}
	if !hasHDR(usenetRelease{Title: "Movie.2160p.HDR10"}) {
		t.Error("HDR10 not detected")
	}
	if !hasHLG(usenetRelease{Title: "Movie.2160p.HLG"}) {
		t.Error("HLG not detected")
	}
	if hasDolbyVision(usenetRelease{Title: "Movie.2160p.HDR10"}) {
		t.Error("HDR10 misdetected as Dolby Vision")
	}
	if rank := titleAudioRank("Movie.1080p.TrueHD.Atmos.7.1"); rank < 8 {
		t.Errorf("TrueHD Atmos audio rank = %d", rank)
	}
	if rank := titleAudioRank("Movie.1080p.DTS.X.7.1"); rank < 8 {
		t.Errorf("DTS:X audio rank = %d", rank)
	}
	if label := titleAudioLabel("Movie.1080p.DDP5.1"); label != "EAC3" {
		t.Errorf("DDP label = %q", label)
	}
	if label := titleVideoCodec("Movie.1080p.H.265"); label != "HEVC" {
		t.Errorf("H.265 codec = %q", label)
	}
}

func TestMultiSeasonPackIsRejected(t *testing.T) {
	for _, title := range []string{
		"The Simpsons (1989) S01-S37 + Specials (1080p WEB-DL x265 EAC3 5.1 NUKE)",
		"The.Simpsons.S01-S37.1080p.WEB-DL",
		"Show.S01-10.COMPLETE.1080p",
	} {
		if !multiSeasonTag.MatchString(title) {
			t.Fatalf("multi-season title not matched: %q", title)
		}
	}
	for _, title := range []string{"The.Simpsons.S01.1080p", "The.Simpsons.S01E01.1080p", "Show.S10.1080p"} {
		if multiSeasonTag.MatchString(title) {
			t.Fatalf("single-season title matched: %q", title)
		}
	}
}

// Reproduces the Frank og Kastaniegården failure: the player gave up before
// AltMount (through Media Manager) reported missing articles, so the dead release was never hidden
// and was offered again the next day.
func TestUsenetDeadReleaseHiddenAfterPlayerGivesUp(t *testing.T) {
	release := make(chan struct{})
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"code":"streaming_release_dead","message":"The release's articles are missing from Usenet; choose another release"}}`))
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	key := healthKey("msgnews", "Dead.S01", "4520933422", "group")
	a.usenet.choices[choiceID] = choiceInfo{indexer: "msgnews", title: "Dead.S01", healthKey: key}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the player already disconnected
	if _, err := a.usenet.prepare(ctx, choiceID); err == nil {
		t.Fatal("cancelled prepare reported success")
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for !a.usenet.isBlocked(key) {
		if time.Now().After(deadline) {
			t.Fatal("dead release was not hidden after the player gave up")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Still hidden after the short transient window and after a restart.
	a.usenet.mu.Lock()
	a.usenet.blocked = map[string]time.Time{}
	a.usenet.dead[key] = time.Now().Add(-3 * time.Hour)
	a.usenet.saveHealthLocked()
	a.usenet.mu.Unlock()
	restarted := newAddon(cfg, nil, cinemeta{})
	if !restarted.usenet.isBlocked(key) {
		t.Fatal("dead release reappeared after a few hours or a restart")
	}
	// A successful NZB probe proves only that the indexer serves the NZB.
	restarted.usenet.markReleaseHealthy(key)
	if !restarted.usenet.isBlocked(key) {
		t.Fatal("NZB probe un-hid a release with missing articles")
	}
}

// A missing configuration in Media Manager says nothing about the release, so
// it must never hide it; a deferred NZB request is retried.
func TestUsenetPreparationErrorsDoNotHideHealthyReleases(t *testing.T) {
	var calls atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"streaming_preparation_unavailable"}}`))
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	_, err := a.usenet.prepareUpstream(context.Background(), choiceID)
	if err == nil || blockablePrepareError(err) || calls.Load() != 1 {
		t.Fatalf("unconfigured preparation: err=%v blockable=%v calls=%d", err, blockablePrepareError(err), calls.Load())
	}
}

// New Danish series often have no IMDb link on TMDB; Media Manager searches
// those by TMDB id with the title and year TMDB reports.
func TestUsenetSearchSendsTMDBIDWithoutIMDb(t *testing.T) {
	var sent map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/streaming/search" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"data":{"releases":[]}}`))
	}))
	defer mm.Close()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/241554" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"name":"Ny dansk serie","first_air_date":"2026-09-01","external_ids":{"imdb_id":null}}`))
	}))
	defer tmdb.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	id, err := a.tmdb.streamID(context.Background(), "series", "tmdb:241554:1:3")
	if err != nil || id != "tmdb:241554:1:3" {
		t.Fatalf("streamID=%q err=%v", id, err)
	}
	target, ok := parseStreamTarget("series", id)
	if !ok {
		t.Fatal("TMDB-only target rejected")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if _, has := sent["imdb_id"]; has || sent["tmdb_id"] != float64(241554) || sent["title"] != "Ny dansk serie" || sent["year"] != float64(2026) || sent["season"] != float64(1) || sent["episode"] != float64(3) {
		t.Fatalf("search payload=%v", sent)
	}
}

// The catalog snapshot holds TMDB's English display name; uploads of Danish
// titles use the original name, so the search must take TMDB's pick.
func TestUsenetSearchUsesNordicOriginalNameOverSnapshot(t *testing.T) {
	var sent map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"data":{"releases":[]}}`))
	}))
	defer mm.Close()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[{"name":"Seaside Hotel","original_name":"Badehotellet","original_language":"da","first_air_date":"2013-01-06"}]}`))
	}))
	defer tmdb.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{
		"tt2960144": {ID: "tt2960144", Type: "series", Name: "Seaside Hotel", ReleaseInfo: "2013"},
	}})
	target, ok := parseStreamTarget("series", "tt2960144:7:1")
	if !ok {
		t.Fatal("target rejected")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if sent["title"] != "Badehotellet" || sent["year"] != float64(2013) {
		t.Fatalf("search payload=%v", sent)
	}
}

func TestStreamCardPresentation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	pack := a.usenet.releaseStream(usenetRelease{ID: "id", Indexer: "NinjaCentral{DK}", Title: "Show.S01.2160p.NF.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-HONE", Facts: []releaseFact{
		{Name: "release_scope", Values: []string{"season_pack"}, State: "observed"},
		{Name: "size", Values: []string{"67000000000"}, State: "observed"},
	}}, cardPlain)
	if name := pack["name"].(string); name != "4K Dolby Vision" {
		t.Fatalf("Dolby Vision + HDR should collapse to one label, got %q", name)
	}
	if title := pack["title"].(string); title != "Dolby Atmos 5.1 · Streamingtjeneste · Hele sæsonen i én pakke" {
		t.Fatalf("pack card: %s", title)
	}
	langs := a.usenet.releaseStream(usenetRelease{ID: "id", Indexer: "X", Title: "Movie.1080p", Facts: []releaseFact{
		{Name: "audio_languages", Values: []string{"en", "de", "fr", "es"}, State: "observed"},
		{Name: "subtitle_languages", Values: []string{"en", "de"}, State: "observed"},
	}}, cardPlain)
	// Subtitles without Danish are left out: the card only speaks about Danish.
	if lt := langs["title"].(string); lt != "Engelsk tale (+3 sprog)" {
		t.Fatalf("language text: %s", lt)
	}
	for role, want := range map[cardRole]string{cardRecommended: "★ Anbefalet · 1080p", cardReady: "⚡ Starter med det samme · 1080p", cardSmaller: "1080p · Mindre fil"} {
		if name := a.usenet.releaseStream(usenetRelease{ID: "id", Title: "Movie.1080p"}, role)["name"]; name != want {
			t.Errorf("role %d: name=%q want %q", role, name, want)
		}
	}
	if text := a.usenet.releaseStream(usenetRelease{ID: "id", Title: "Movie.1080p.WEB-DL"}, cardSmaller)["title"]; text != "God hvis nettet driller · Streamingtjeneste" {
		t.Errorf("smaller text=%q", text)
	}
}

func TestStreamCardSpeechAndSound(t *testing.T) {
	for title, want := range map[string]string{
		"Show.S01E01.2160p.NF.WEB-DL.DV.HDR.DDP.Atmos.5.1.English-HONE":             "Engelsk tale | Dolby Atmos 5.1",
		"Movie.2160p.BluRay.Remux.DV.HDR.HEVC.Atmos-SGF":                            " | Dolby Atmos",
		"The.Matrix.1999.Eng.Fre.Ger.Ita.2160p.BluRay.Remux.DV.HEVC.TrueHD.7.1-SGF": "Engelsk tale (+3 sprog) | Dolby TrueHD 7.1",
		"Monster.The.Ed.Gein.Story.S01E01.MULTi.DV.2160p.WEB.H265-HiggsBoson":       "Flere sprog | ",
		"Movie.2020.1080p.BluRay.DUAL.DTS-HD.MA.5.1-X":                              "To sprog | DTS-HD 5.1",
		"The.English.Patient.1996.1080p.BluRay.x264-GRP":                            " | ",
		"The.Italian.Job.2003.1080p.BluRay.English.MULTi.AC3.5.1-GRP":               "Engelsk tale (+ flere sprog) | Dolby Digital 5.1",
		"Movie.2020.1080p.WEB-DL.English.German.EAC3-GRP":                           "Engelsk og tysk tale | Dolby Digital+",
	} {
		r := usenetRelease{Title: title}
		if got := speechLabel(r) + " | " + friendlySound(r); got != want {
			t.Errorf("%s:\n got %q\nwant %q", title, got, want)
		}
	}
	stereo := usenetRelease{Title: "Movie", Facts: []releaseFact{{Name: "audio_codec", Values: []string{"aac"}, State: "observed"}, {Name: "audio_channels", Values: []string{"2 channels"}, State: "observed"}}}
	if got := friendlySound(stereo); got != "AAC stereo" {
		t.Errorf("stereo: %q", got)
	}
}

func TestSubtitleCardsDistinguishEvidenceFromAbsence(t *testing.T) {
	for _, tc := range []struct {
		name, title, state string
		languages          []string
		want               string
	}{
		{"reported", "Movie.2020.1080p", "observed", []string{"da", "en"}, "Danske undertekster"},
		{"inferred", "Movie.2020.1080p", "inferred", []string{"da"}, "Sandsynligvis danske undertekster"},
		{"tag", "Movie.2020.NORDiC.1080p", "", nil, "Sandsynligvis danske undertekster"},
		{"unlisted", "Movie.2020.1080p", "observed", []string{"en", "de"}, ""},
		{"conflict", "Movie.2020.NORDiC.1080p", "conflicting", []string{"da"}, "Måske danske undertekster"},
		{"unknown", "Movie.2020.1080p", "", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := usenetRelease{Title: tc.title, Facts: []releaseFact{{Name: "subtitle_languages", State: tc.state, Values: tc.languages}}}
			if got := friendlySubtitles(r); got != tc.want {
				t.Fatalf("subtitle evidence: %q, want %q", got, tc.want)
			}
		})
	}
}

func TestKidsDanishSpeechBeforeQualityAndResultLimit(t *testing.T) {
	releases := []usenetRelease{}
	for i := 0; i < maxUsenetStreams+2; i++ {
		releases = append(releases, usenetRelease{ID: fmt.Sprintf("foreign-%d", i), Title: fmt.Sprintf("Movie.2020.2160p.REMUX.HEVC.TrueHD.7.1-GRP%d", i), Indexer: "Indexer"})
	}
	for _, resolution := range []string{"720p", "1080p"} {
		releases = append(releases, usenetRelease{ID: "danish-" + resolution, Title: "Movie.2020." + resolution + ".WEB-DL.DKDUB-GRP", Indexer: "Indexer"})
	}
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/streaming/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: releases}})
		case "/api/v1/media":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer mm.Close()
	for _, kids := range []bool{false, true} {
		a := newAddon(config{KidsMode: kids, UsenetEnabled: true, UsenetStateDir: t.TempDir()}, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
		a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt0000001": {ID: "tt0000001", Type: "movie", Name: "Movie", ReleaseInfo: "2020"}}})
		for attempt := 0; attempt < 2; attempt++ { // Include the cached response.
			streams, err := a.streamsFor(context.Background(), target{Kind: "movie", IMDb: "tt0000001"})
			// The foreign files look alike on screen: two plain cards are
			// enough (main also names one of them recommended).
			want := 5
			if kids {
				want = 4
			}
			if err != nil || len(streams) != want {
				t.Fatalf("kids=%v: streams=%d err=%v", kids, len(streams), err)
			}
			first := streams[0]["behaviorHints"].(map[string]any)["filename"].(string)
			if kids {
				second := streams[1]["behaviorHints"].(map[string]any)["filename"].(string)
				if !strings.Contains(first, "1080p.WEB-DL.DKDUB") || !strings.Contains(second, "720p.WEB-DL.DKDUB") {
					t.Fatalf("Danish choices lost or not ordered by quality: %q, %q", first, second)
				}
			} else if !strings.Contains(first, "2160p.REMUX") {
				t.Fatalf("Main quality order changed: %q", first)
			}
		}
	}
}

func TestProfileOrderingKeepsAllSourcesAndTheirRelativeOrder(t *testing.T) {
	sources := []map[string]any{
		{"name": "▶ 4K", "url": "/play/foreign"},
		{"name": "▶ " + danishAudioBadge + " · 1080p", "url": "/play/danish"},
		{"name": danishAudioBadge + " · 4K", "url": "/usenet/danish"},
		{"name": "4K", "url": "/usenet/foreign"},
	}
	for _, kids := range []bool{false, true} {
		streams := append([]map[string]any(nil), sources...)
		a := &addon{cfg: config{KidsMode: kids}}
		a.orderProfileStreams(streams)
		want := []int{0, 1, 2, 3}
		if kids {
			want = []int{1, 2, 0, 3}
		}
		for i, original := range want {
			if streams[i]["url"] != sources[original]["url"] {
				t.Fatalf("kids=%v: source %d changed or moved within its language group", kids, i)
			}
		}
	}
}

func TestDanishAudioStandsOut(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	cases := []struct {
		r      usenetRelease
		name   string
		audio  string
		danish bool
	}{
		{usenetRelease{ID: "a", Indexer: "X", Title: "Inside.Out.2.2024.DANiSH.HDR.2160p.WEB.H265-TOOSA", Facts: []releaseFact{{Name: "language", Values: []string{"da"}, State: "inferred"}}}, "4K HDR", "Dansk tale · Streamingtjeneste", true},
		{usenetRelease{ID: "b", Indexer: "X", Title: "Movie.2024.1080p.WEB-DL.DKDUB.DDP5.1-GRP"}, "1080p", "Dansk tale · Dolby Digital+ 5.1 · Streamingtjeneste", true},
		{usenetRelease{ID: "c", Indexer: "X", Title: "Movie.2024.1080p.MULTi.Dansk.Tale.AC3-GRP"}, "1080p", "Dansk tale · Dolby Digital", true},
		{usenetRelease{ID: "d", Indexer: "X", Title: "Movie.2024.1080p.BluRay.AC3", Facts: []releaseFact{{Name: "audio_languages", Values: []string{"en", "de", "da", "fr"}, State: "observed"}}}, "1080p", "Dansk tale · Dolby Digital · Blu-ray", true},
		{usenetRelease{ID: "e", Indexer: "X", Title: "Frozen.2013.NORDiC.ENG.2160p.BluRay.TrueHD.7.1.Atmos.x265-NorTekst"}, "4K", "Engelsk tale · Sandsynligvis danske undertekster · Dolby Atmos 7.1 · Blu-ray", false},
		{usenetRelease{ID: "f", Indexer: "X", Title: "The.Danish.Girl.2015.1080p.BluRay.DTS-GRP"}, "1080p", "DTS · Blu-ray", false},
	}
	for _, tc := range cases {
		if got := hasDanishAudio(tc.r); got != tc.danish {
			t.Errorf("%s: danish=%v", tc.r.Title, got)
		}
		stream := a.usenet.releaseStream(tc.r, cardPlain)
		if name := stream["name"].(string); name != tc.name {
			t.Errorf("%s: name=%q want %q", tc.r.Title, name, tc.name)
		}
		if title := stream["title"].(string); title != tc.audio {
			t.Errorf("%s: text %q want %q", tc.r.Title, title, tc.audio)
		}
	}
	// Kids lists sort Danish speech first by the name.
	kids := newAddon(config{KidsMode: true, UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	stream := kids.usenet.releaseStream(cases[1].r, cardPlain)
	if stream["name"] != "🇩🇰 Dansk tale · 1080p" || stream["title"] != "Dolby Digital+ 5.1 · Streamingtjeneste" {
		t.Fatalf("kids card: %v / %v", stream["name"], stream["title"])
	}
}

func TestChannelsIgnoreYearBeforeResolution(t *testing.T) {
	for title, want := range map[string]string{
		"The.Danish.Girl.2015.1080p.BluRay.DTS-GRP":        "",
		"Movie.2024.1080p.WEB-DL.DDP5.1.H.264":             "5.1",
		"Inside Out 2 2024 2160p WEB-DL DDP5 1 Atmos H265": "5.1",
		"Movie.2019.2160p.TrueHD7.1.Atmos":                 "7.1",
		"Movie.2021.2160p.TrueHD.Atmos.7.1.4":              "7.1.4",
		"Movie.2017.1080p.BluRay.x264":                     "",
	} {
		if got := titleChannelsLabel(title); got != want {
			t.Errorf("%s: %q want %q", title, got, want)
		}
	}
}

// The Kodi add-on prepares a release before its player starts. That call must
// not count as a playback; the player's own GET does.
func TestUsenetPrepareOnlyRecordsNoPlayback(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nuvio", "example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	a.usenet.choices[choiceID] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, displayTitle: "Example", year: 2020, indexer: "NZBFinder", title: "Example.Release"}
	raw := "http://altmount:8080/api/files/stream?path=%2Fnuvio%2Fexample%2Fmovie.mkv&download_key=private"
	if err := a.usenet.save(choiceID, &preparedStream{URL: raw, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	played := func() int {
		a.usenet.mu.Lock()
		defer a.usenet.mu.Unlock()
		return len(a.usenet.history.Entries)
	}
	get := func(prepareOnly bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
		r.Header.Set("Range", "bytes=2-4")
		if prepareOnly {
			r.Header.Set("X-MM-Prepare", "1")
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w
	}

	w := get(true)
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Content-Range") != "" {
		t.Fatalf("prepare-only: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	if n := played(); n != 0 {
		t.Fatalf("prepare-only recorded %d playbacks", n)
	}
	w = get(false)
	if w.Code != http.StatusPartialContent || w.Body.String() != "234" {
		t.Fatalf("playback after prepare: %d %q", w.Code, w.Body.String())
	}
	if n := played(); n != 1 {
		t.Fatalf("prepare-only plus playback recorded %d playbacks, want 1", n)
	}
	if w = get(true); w.Code != http.StatusNoContent || played() != 1 {
		t.Fatalf("second prepare-only: %d, %d playbacks", w.Code, played())
	}
}

func TestUsenetPrepareOnlyKeepsReadableErrors(t *testing.T) {
	old := preparedVisibleWait
	preparedVisibleWait = 0
	t.Cleanup(func() { preparedVisibleWait = old })
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "gone", "movie.mkv"), 0o755); err != nil {
		t.Fatal(err) // the path exists on the mount but is not a readable file
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	missingID := "33333333-3333-4333-8333-333333333333"
	for id, title := range map[string]string{choiceID: "Dead.Release", missingID: "Missing.Release"} {
		a.usenet.choices[id] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, displayTitle: "Example", year: 2020, indexer: "NZBFinder", title: title}
	}
	if err := a.usenet.save(choiceID, &preparedStream{Error: "The indexer could not deliver this release. Try another source.", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := a.usenet.save(missingID, &preparedStream{URL: "http://altmount:8080/api/files/stream?path=%2Fnuvio%2Fgone%2Fmovie.mkv&download_key=private", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]struct {
		code int
		text string
	}{choiceID: {503, "could not deliver"}, missingID: {502, "not readable on the AltMount mount"}} {
		r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+id, nil)
		r.Header.Set("X-MM-Prepare", "1")
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.text) {
			t.Fatalf("%s: %d %q", id, w.Code, w.Body.String())
		}
	}
	if len(a.usenet.history.Entries) != 0 {
		t.Fatalf("failed preparations recorded playbacks: %+v", a.usenet.history.Entries)
	}
}

// The indexer's size is the whole NZB with par2; a prepared release shows its
// real file size instead, also after an addon restart.
func TestUsenetPreparedReleaseShowsRealFileSize(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nuvio", "Sized.Release.mm-abcdef12")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	prepared := preparedStream{URL: "/nuvio/Sized.Release.mm-abcdef12/movie.mkv", At: time.Now()}
	raw, _ := json.Marshal(prepared)
	if err := os.WriteFile(filepath.Join(state, choiceID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: root, AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{}) // a restart: only the state file knows the release
	sizeFact := []releaseFact{{Name: "size", Values: []string{"5000000000"}, State: "observed"}}
	videoSize := func(title string) any {
		stream := a.usenet.releaseStream(usenetRelease{ID: choiceID, Title: title, Indexer: "NZBFinder", Facts: sizeFact}, cardPlain)
		return stream["behaviorHints"].(map[string]any)["videoSize"]
	}
	if got := videoSize("Other.Release"); got != int64(5000000000) {
		t.Fatalf("unprepared release size = %v, want the indexer's", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for videoSize("Sized.Release") != int64(10) {
		if time.Now().After(deadline) {
			t.Fatalf("prepared release size = %v, want the file's 10 bytes", videoSize("Sized.Release"))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Opening the file for playback records its size at once.
	b := newAddon(cfg, nil, cinemeta{})
	b.usenet.choices[choiceID] = choiceInfo{media: "movie:tt1234567", target: target{Kind: "movie", IMDb: "tt1234567"}, title: "Sized.Release"}
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("X-MM-Prepare", "1")
	w := httptest.NewRecorder()
	b.routes().ServeHTTP(w, r)
	b.usenet.mu.Lock()
	size := b.usenet.preparedSizes["/nuvio/Sized.Release.mm-abcdef12/movie.mkv"]
	b.usenet.mu.Unlock()
	if w.Code != http.StatusNoContent || size != 10 {
		t.Fatalf("prepare-only: %d, recorded size %d", w.Code, size)
	}
}

// Wrestling shows are uploaded by air date; the search carries the episode's
// broadcast time from the title page so Media Manager can ask for that date.
func TestUsenetSearchSendsAirDateForWrestling(t *testing.T) {
	var sent []map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body)
		_, _ = w.Write([]byte(`{"data":{"releases":[]}}`))
	}))
	defer mm.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt0227972.json":
			_, _ = w.Write([]byte(`{"meta":{"name":"WWE Smackdown!","year":"1999–","videos":[{"id":"tt0227972:28:48","season":28,"episode":48,"released":"2026-11-28T04:00:00.000Z"}]}}`))
		case "/meta/series/tt0000002.json":
			_, _ = w.Write([]byte(`{"meta":{"name":"Drama","year":"2020–","videos":[{"id":"tt0000002:1:1","season":1,"episode":1,"released":"2020-01-01T04:00:00.000Z"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{base: provider.URL, client: provider.Client()})
	for _, id := range []string{"tt0227972:28:48", "tt0000002:1:1"} {
		target, ok := parseStreamTarget("series", id)
		if !ok {
			t.Fatal("target rejected")
		}
		if _, err := a.usenet.search(context.Background(), target); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 || sent[0]["aired_at"] != "2026-11-28T04:00:00.000Z" || sent[1]["aired_at"] != nil {
		t.Fatalf("payloads=%v", sent)
	}
}

// TMDB names Raw just "Raw"; the cached title page's IMDb name identifies it
// as a wrestling show. Without a cached page nothing extra is fetched.
func TestUsenetSearchUsesCachedTitlePageNameForRaw(t *testing.T) {
	var sent []map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body)
		_, _ = w.Write([]byte(`{"data":{"releases":[]}}`))
	}))
	defer mm.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt0185103.json":
			_, _ = w.Write([]byte(`{"meta":{"name":"WWE Monday Night RAW","videos":[{"id":"tt0185103:34:47","season":34,"episode":47,"released":"2026-11-24T04:00:00.000Z"}]}}`))
		case "/find/tt0185103":
			_, _ = w.Write([]byte(`{"tv_results":[{"name":"Raw","original_name":"Raw","original_language":"en","first_air_date":"1993-01-11"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{base: provider.URL, client: provider.Client()})
	a.tmdb = newTMDBResolver(provider.URL, "token")
	target, _ := parseStreamTarget("series", "tt0185103:34:47")
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if _, err := a.contentMeta(context.Background(), "series", "tt0185103"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0]["title"] != "Raw" || sent[0]["aired_at"] != nil || sent[1]["title"] != "WWE Monday Night RAW" || sent[1]["aired_at"] != "2026-11-24T04:00:00.000Z" {
		t.Fatalf("payloads=%v", sent)
	}
}

func TestFightCardPartsAreLabelledAndMainCardComesFirst(t *testing.T) {
	for title, want := range map[string]int{
		"UFC.322.PPV.Jack.Della.Maddalena.vs.Islam.Makhachev.1080p.WEB.h264-Star": 0,
		"UFC.322.Prelims.1080p.WEB.H264-RBB":                                      1,
		"UFC.Fight.Night.293.Preliminary.HDTV.H264-RBB":                           1,
		"UFC.322.Early.Prelims.720p.WEB.H264-RBB":                                 2,
		"The.Preliminaries.2026.1080p.WEB-DL":                                     0,
	} {
		if got := fightPart(title); got != want {
			t.Errorf("%s: part=%d want=%d", title, got, want)
		}
	}
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	card := a.usenet.releaseStream(usenetRelease{ID: "id", Indexer: "NZBgeek", Title: "UFC.322.Early.Prelims.720p.WEB.H264-RBB"}, cardPlain)
	if name, _ := card["name"].(string); !strings.HasPrefix(name, "🥊 Early Prelims · ") {
		t.Fatalf("name=%q", name)
	}
}

func TestHighlightPicksRecommendedReadyAndSmallerCopies(t *testing.T) {
	danish := []releaseFact{{Name: "subtitle_languages", Values: []string{"da", "en"}, State: "observed"}}
	entry := func(title string, size int64, facts []releaseFact, ready bool) streamEntry {
		return streamEntry{release: usenetRelease{ID: title, Title: title, Facts: facts}, size: size, ready: ready}
	}
	const gb = 1 << 30
	entries := []streamEntry{
		entry("Movie.2020.2160p.BluRay.REMUX.HEVC-A", 60*gb, nil, false),
		entry("Movie.2020.2160p.WEB-DL.HEVC-B", 20*gb, danish, false),
		entry("Movie.2020.1080p.BluRay.x264-C", 15*gb, danish, false),
		entry("Movie.2020.1080p.WEB-DL.H264-D", 6*gb, danish, false),
		entry("Movie.2020.1080p.WEB-DL.H264-E", 3*gb, nil, false),
		entry("Movie.2020.720p.WEB-DL.H264-F", 2*gb, nil, true),
	}
	for _, tc := range []struct {
		readyFirst bool
		want       string
	}{
		{false, "B★ F⚡ D↓ A C E"},
		{true, "F⚡ B★ D↓ A C E"},
	} {
		out, roles := highlight(append([]streamEntry(nil), entries...), false, tc.readyFirst, "movie")
		got := []string{}
		for i, e := range out {
			label := e.release.Title[len(e.release.Title)-1:]
			got = append(got, label+map[cardRole]string{cardRecommended: "★", cardReady: "⚡", cardSmaller: "↓"}[roles[i]])
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("readyFirst=%v: %s want %s", tc.readyFirst, strings.Join(got, " "), tc.want)
		}
	}
	// Without Danish text anywhere the best file leads, and the lighter copy
	// must be clearly smaller.
	plain := []streamEntry{entry("X.2160p.REMUX-A", 60*gb, nil, false), entry("X.1080p.WEB-DL-B", 50*gb, nil, false), entry("X.1080p.WEB-DL-C", 40*gb, nil, false), entry("X.720p.WEB-DL-D", 1*gb, nil, false)}
	if out, roles := highlight(plain, false, false, "movie"); out[0].release.ID != "X.2160p.REMUX-A" || roles[0] != cardRecommended || roles[1] != cardPlain || roles[2] != cardPlain {
		t.Fatalf("plain list: %v %v", out[0].release.ID, roles)
	}
	// Kids keep their order.
	if out, roles := highlight(append([]streamEntry(nil), entries...), true, false, "movie"); out[0].release.ID != entries[0].release.ID || roles[0] != cardRecommended || roles[5] != cardReady {
		t.Fatalf("kids: %v", roles)
	}
}

func TestTrimCardsKeepsEveryResolutionAndFewLookAlikes(t *testing.T) {
	entries, streams, roles := []streamEntry{}, []map[string]any{}, []cardRole{}
	add := func(title, name string, role cardRole) {
		entries = append(entries, streamEntry{release: usenetRelease{Title: title}})
		streams = append(streams, map[string]any{"name": name, "title": title})
		roles = append(roles, role)
	}
	add("Best.2160p", "★", cardRecommended)
	for i := 0; i < 15; i++ {
		add(fmt.Sprintf("M.2160p.%d", i), "4K", cardPlain)
	}
	for i := 0; i < 15; i++ {
		add(fmt.Sprintf("M.1080p.%d", i), "1080p", cardPlain)
	}
	add("Same.720p", "720p", cardPlain)
	add("Same.720p", "720p", cardPlain)
	add("Same.720p", "720p", cardPlain)
	out := trimCards(streams, entries, roles, 24)
	count := map[string]int{}
	for _, s := range out {
		count[s["name"].(string)]++
	}
	if len(out) != 23 || count["4K"] != max4KCards || count["1080p"] != max1080pCards || count["720p"] != maxLookAlikes || out[0]["name"] != "★" {
		t.Fatalf("trimmed: %d %v", len(out), count)
	}
}

func TestMergeSameFilesPostedUnderTwoNames(t *testing.T) {
	danish := []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}
	e := func(title string, size int64, facts []releaseFact, ready bool) streamEntry {
		return streamEntry{release: usenetRelease{Title: title, Facts: facts}, size: size, ready: ready}
	}
	out := mergeSameFiles([]streamEntry{
		e("B.2023.BluRay.1080p.REMUX-Aisha", 37551405274, nil, false),
		e("B.2023.BluRay.1080p.REMUX-Aisha@RFX", 37551060719, danish, false),
		e("B.2023.1080p.BluRay.DD+7.1.x264.HiDt", 17542566552, nil, true),
		e("B.2023.1080p.BluRay.DD+7.1.x264", 17542566552, danish, false),
		e("B.2023.2160p.BluRay.REMUX", 37551405274, nil, false), // another resolution
		e("B.2023.1080p.WEB-DL", 37400000000, nil, false),       // 0.4 % smaller: another file
	})
	titles := []string{}
	for _, entry := range out {
		titles = append(titles, entry.release.Title)
	}
	if strings.Join(titles, ",") != "B.2023.BluRay.1080p.REMUX-Aisha@RFX,B.2023.1080p.BluRay.DD+7.1.x264.HiDt,B.2023.2160p.BluRay.REMUX,B.2023.1080p.WEB-DL" {
		t.Fatalf("merged: %v", titles)
	}
}

type recordingTransport struct{ paths []string }

func (transport *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.paths = append(transport.paths, request.Method+" "+request.URL.Path)
	return &http.Response{StatusCode: http.StatusUnprocessableEntity, Body: io.NopCloser(strings.NewReader(`{}`)), Header: http.Header{}, Request: request}, nil
}

// Inside Media Manager every request to Media Manager, preparation included,
// goes through the in-process transport rather than the network.
func TestPreparationUsesTheMediaManagerTransport(t *testing.T) {
	transport := &recordingTransport{}
	mm := newMediaManager("http://media-manager.internal", "token", &http.Client{Transport: transport})
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: "http://media-manager.internal"}, mm, cinemeta{})
	if _, err := a.usenet.prepareUpstream(context.Background(), "11111111-1111-1111-1111-111111111111"); err == nil || !errors.Is(err, errDeadRelease) {
		t.Fatalf("prepare = %v, want the dead-release answer from the transport", err)
	}
	if len(transport.paths) != 1 || transport.paths[0] != "POST /api/v1/streaming/releases/11111111-1111-1111-1111-111111111111/prepare" {
		t.Fatalf("transport saw %v", transport.paths)
	}
}
