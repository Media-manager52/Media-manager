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
	"testing"
	"time"
)

func TestStreamCardPresentation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, PublicBaseURL: "https://addon.example", AddonToken: strings.Repeat("t", 32)}, nil, cinemeta{})
	pack := a.usenet.releaseStream(usenetRelease{ID: "id", Indexer: "NinjaCentral{DK}", Title: "Show.S01.2160p.NF.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-HONE", Facts: []releaseFact{
		{Name: "release_scope", Values: []string{"season_pack"}, State: "observed"},
		{Name: "size", Values: []string{"67000000000"}, State: "observed"},
	}}, cardPlain)
	if name := pack["name"].(string); name != "4K Dolby Vision" {
		t.Fatalf("Dolby Vision + HDR should collapse to one label, got %q", name)
	}
	if title := pack["title"].(string); title != "Dolby Atmos 5.1 · Streamingtjeneste · Hele sæsonen i én pakke · 62 GB" {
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
	for role, want := range map[cardRole]string{cardRecommended: playLabel + " · 1080p", cardReady: "⚡ Starter med det samme · 1080p", cardSmaller: "1080p · Mindre fil"} {
		if name := a.usenet.releaseStream(usenetRelease{ID: "id", Title: "Movie.1080p"}, role)["name"]; name != want {
			t.Errorf("role %d: name=%q want %q", role, name, want)
		}
	}
	if text := a.usenet.releaseStream(usenetRelease{ID: "id", Title: "Movie.1080p.WEB-DL"}, cardSmaller)["title"]; text != "God hvis nettet driller\nStreamingtjeneste" {
		t.Errorf("smaller text=%q", text)
	}
}

func TestStreamCardSpeechAndSound(t *testing.T) {
	for title, want := range map[string]string{
		"Show.S01E01.2160p.NF.WEB-DL.DV.HDR.DDP.Atmos.5.1.English-HONE":                "Engelsk tale | Dolby Atmos 5.1",
		"Movie.2160p.BluRay.Remux.DV.HDR.HEVC.Atmos-SGF":                               " | Dolby Atmos",
		"The.Matrix.1999.Eng.Fre.Ger.Ita.2160p.BluRay.Remux.DV.HEVC.TrueHD.7.1-SGF":    "Engelsk tale (+3 sprog) | Dolby TrueHD 7.1",
		"Monster.The.Ed.Gein.Story.S01E01.MULTi.DV.2160p.WEB.H265-HiggsBoson":          "Flere sprog | ",
		"Movie.2020.1080p.BluRay.DUAL.DTS-HD.MA.5.1-X":                                 "To sprog | DTS-HD 5.1",
		"The.English.Patient.1996.1080p.BluRay.x264-GRP":                               " | ",
		"The.Italian.Job.2003.1080p.BluRay.English.MULTi.AC3.5.1-GRP":                  "Engelsk tale (+ flere sprog) | Dolby Digital 5.1",
		"Movie.2020.1080p.WEB-DL.English.German.EAC3-GRP":                              "Engelsk og tysk tale | Dolby Digital+",
		"The.Bastard.Son.and.The.Devil.Himself.S01.GERMAN.DL.2160p.DV.HDR.WEB.H265-FX": "Tysk tale + originalsprog | ",
		"Movie.2020.GERMAN.ML.1080p.BluRay.x264-GRP":                                   "Tysk tale (+ flere sprog) | ",
		"Movie.2020.German.1080p.WEB-DL.x264-GRP":                                      "Tysk tale | ",
	} {
		r := usenetRelease{Title: title}
		if got := speechLabel(r) + " | " + friendlySound(r); got != want {
			t.Errorf("%s:\n got %q\nwant %q", title, got, want)
		}
	}
	// The indexer's language attribute names only German; the title's DL still adds the original language.
	reported := usenetRelease{Title: "Show.S01.GERMAN.DL.2160p.WEB.H265-FX", Facts: []releaseFact{{Name: "language", Values: []string{"German"}, State: "observed"}}}
	if got := speechLabel(reported); got != "Tysk tale + originalsprog" {
		t.Errorf("reported German DL: %q", got)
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
			// Both modes recommend the 1080p Danish copy and keep one of
			// the look-alike 4K cards plus the 720p Danish copy.
			want := 3
			if err != nil || len(streams) != want {
				t.Fatalf("kids=%v: streams=%d err=%v", kids, len(streams), err)
			}
			first := streams[0]["behaviorHints"].(map[string]any)["filename"].(string)
			second := streams[1]["behaviorHints"].(map[string]any)["filename"].(string)
			if kids {
				if !strings.Contains(first, "1080p.WEB-DL.DKDUB") || !strings.Contains(second, "720p.WEB-DL.DKDUB") {
					t.Fatalf("Danish choices lost or not ordered by quality: %q, %q", first, second)
				}
			} else if !strings.Contains(first, "1080p.WEB-DL.DKDUB") || !strings.Contains(second, "2160p.REMUX") {
				t.Fatalf("Main order changed: %q, %q", first, second)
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
		{usenetRelease{ID: "a", Indexer: "X", Title: "Inside.Out.2.2024.DANiSH.HDR.2160p.WEB.H265-TOOSA", Facts: []releaseFact{{Name: "language", Values: []string{"da"}, State: "inferred"}}}, "4K HDR", "Dansk tale\nStreamingtjeneste", true},
		{usenetRelease{ID: "b", Indexer: "X", Title: "Movie.2024.1080p.WEB-DL.DKDUB.DDP5.1-GRP"}, "1080p", "Dansk tale\nDolby Digital+ 5.1 · Streamingtjeneste", true},
		{usenetRelease{ID: "c", Indexer: "X", Title: "Movie.2024.1080p.MULTi.Dansk.Tale.AC3-GRP"}, "1080p", "Dansk tale\nDolby Digital", true},
		{usenetRelease{ID: "d", Indexer: "X", Title: "Movie.2024.1080p.BluRay.AC3", Facts: []releaseFact{{Name: "audio_languages", Values: []string{"en", "de", "da", "fr"}, State: "observed"}}}, "1080p", "Dansk tale\nDolby Digital · Blu-ray", true},
		{usenetRelease{ID: "e", Indexer: "X", Title: "Frozen.2013.NORDiC.ENG.2160p.BluRay.TrueHD.7.1.Atmos.x265-NorTekst"}, "4K", "Engelsk og måske dansk tale · Sandsynligvis danske undertekster\nDolby Atmos 7.1 · Blu-ray", false},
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
	}{choiceID: {503, "kunne ikke levere"}, missingID: {502, "kan endnu ikke læses fra AltMount"}} {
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
	if len(out) != 1+max4KCards+max1080pCards+maxLookAlikes || count["4K"] != max4KCards || count["1080p"] != max1080pCards || count["720p"] != maxLookAlikes || out[0]["name"] != "★" {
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

func TestTrimCardsKeepsEachFightNightPart(t *testing.T) {
	entries, streams, roles := []streamEntry{}, []map[string]any{}, []cardRole{}
	add := func(title string) {
		entries = append(entries, streamEntry{release: usenetRelease{Title: title}})
		streams = append(streams, map[string]any{"name": title, "title": title})
		roles = append(roles, cardPlain)
	}
	for i := 0; i < 8; i++ {
		add(fmt.Sprintf("UFC.325.%d.1080p", i))
	}
	add("UFC.325.Prelims.1080p")
	add("UFC.325.Prelims.720p")
	add("UFC.325.Early.Prelims.1080p")
	out := trimCards(streams, entries, roles, 6)
	names := map[string]bool{}
	for _, s := range out {
		names[s["name"].(string)] = true
	}
	if !names["UFC.325.Prelims.1080p"] || !names["UFC.325.Early.Prelims.1080p"] || len(out) > 6+2 {
		t.Fatalf("fight-night parts lost: %d %v", len(out), names)
	}
}

func TestPreparedSizeMapIsClearedWithPreparedTitle(t *testing.T) {
	u := &usenetService{
		preparedTitles: map[string]string{},
		preparedSizes:  map[string]int64{},
		sizing:         map[string]uint64{},
	}
	oldRaw := "/nuvio/Old.Release.mm-11111111/movie.mkv"
	newRaw := "/nuvio/New.Release.mm-22222222/movie.mkv"
	u.rememberPreparedLocked("Old.Release", oldRaw)
	u.preparedSizes[oldRaw] = 100
	u.sizing[oldRaw] = 1
	u.rememberPreparedLocked("Old.Release", newRaw)
	if _, ok := u.preparedSizes[oldRaw]; ok {
		t.Fatal("old prepared path size survived title replacement")
	}
	if u.sizing[oldRaw] != 0 {
		t.Fatal("old prepared path sizing marker survived title replacement")
	}
	u.preparedSizes[newRaw] = 200
	u.evictPreparedLocked("Old.Release")
	if _, ok := u.preparedSizes[newRaw]; ok {
		t.Fatal("prepared path size survived eviction")
	}
	if _, ok := u.preparedTitles[normalizeReleaseTitle("Old.Release")]; ok {
		t.Fatal("prepared title survived eviction")
	}
}

func TestPreparedSizeMeasurementRequiresCurrentToken(t *testing.T) {
	u := &usenetService{
		preparedTitles: map[string]string{},
		preparedSizes:  map[string]int64{},
		sizing:         map[string]uint64{},
	}
	prepared := "/nuvio/Size.Release.mm-11111111/movie.mkv"
	u.sizing[prepared] = 2
	if u.storePreparedMeasurement(prepared, 1, 100) {
		t.Fatal("stale measurement published after eviction or replacement")
	}
	if _, ok := u.preparedSizes[prepared]; ok {
		t.Fatal("stale measurement recreated the evicted size entry")
	}
	u.finishPreparedMeasurement(prepared, 1)
	if u.sizing[prepared] != 2 {
		t.Fatal("stale measurement cleared the newer in-flight marker")
	}
	if !u.storePreparedMeasurement(prepared, 2, 200) {
		t.Fatal("current measurement was not published")
	}
	if u.preparedSizes[prepared] != 200 {
		t.Fatalf("stored size = %d, want 200", u.preparedSizes[prepared])
	}
	u.finishPreparedMeasurement(prepared, 2)
	if u.sizing[prepared] != 0 {
		t.Fatal("completed measurement left its in-flight marker")
	}
}
