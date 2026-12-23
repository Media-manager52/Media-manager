package stremio

import (
	"context"
	"encoding/json"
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
	if _, err := a.usenet.prepare(context.Background(), choiceID); err == nil || !strings.Contains(err.Error(), "afbrudt") {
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
	want := "Danske undertekster\nDolby Atmos · Blu-ray · 4,7 GB"
	if title != want {
		t.Fatalf("stream title:\n%s\nwant:\n%s", title, want)
	}
	hints := stream["behaviorHints"].(map[string]any)
	if hints["filename"] != r.Title+".mkv" || hints["videoSize"] != int64(5000000000) || stream["url"] != a.baseURL()+"/usenet/"+choiceID || hints["bingeGroup"] != "media-manager-1080p" {
		t.Fatal("compact cards changed the original filename, size or playback target")
	}
	for _, noise := range []string{"Prepare on play", "sources", "Unknown", "Media Manager", "NZBFinder", "Indekser", "HEVC"} {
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
	}
	cases := []struct {
		title string
		want  want
	}{
		{"Movie.2024.2160p.UHD.BluRay.REMUX.DV.HDR10.DTS-HD.MA.7.1.Atmos", want{6, 6, 3, 9}},
		{"Movie.2024.1080p.WEB-DL.DDP5.1.H.264", want{4, 4, 0, 5}},
		{"Movie.2024.720p.HDTV.x264.AAC", want{3, 2, 0, 2}},
		{"Movie.2024.2160p.WEBRip.HDR10Plus.EAC3.Atmos", want{6, 3, 2, 6}},
		{"Movie.2024.1080p.BluRay.x264.DD5.1", want{4, 5, 0, 4}},
		{"Movie.2024.1080p.WEB-DL.HDRip", want{4, 4, 0, 0}},
		{"Movie.2024.2160p.UHD.REMUX.HEVC.TrueHD.Atmos.7.1", want{6, 6, 0, 10}},
		{"Movie.2024.1080p.WEB-DL.DTS-HD.MA.5.1", want{4, 4, 0, 8}},
		{"Movie.2024.720p.HDCAM", want{0, 0, 0, 0}},
	}
	for _, tc := range cases {
		q := qualityOrder(usenetRelease{Title: tc.title})
		if q.resolution != tc.want.resolution || q.source != tc.want.source || q.dynamic != tc.want.dynamic || q.audio != tc.want.audio {
			t.Errorf("%s: got res=%d source=%d dynamic=%d audio=%d, want %+v", tc.title, q.resolution, q.source, q.dynamic, q.audio, tc.want)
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
	version, health := a.usenet.queueHealthLocked()
	a.usenet.mu.Unlock()
	a.usenet.writeHealth(version, health)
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
	// Uploads under the English name are found too; the same name is not sent twice.
	if sent["english_title"] != "Seaside Hotel" || sent["danish_title"] != nil {
		t.Fatalf("other names=%v", sent)
	}
}
