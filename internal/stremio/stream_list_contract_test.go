package stremio

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// decodeStreamList checks that the response is a Stremio stream list object
// and returns its streams.
func decodeStreamList(t *testing.T, body string) []map[string]any {
	t.Helper()
	var payload struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("stream list is not JSON: %v\n%s", err, body)
	}
	return payload.Streams
}

// assertStreamContract verifies the fields Stremio/Nuvio need to render a
// stream and to start playing it: some target (url or externalUrl), text for
// both the badge and the description, and behaviorHints as an object when
// present.
func assertStreamContract(t *testing.T, streams []map[string]any) {
	t.Helper()
	for i, stream := range streams {
		name, _ := stream["name"].(string)
		title, _ := stream["title"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(title) == "" {
			t.Errorf("stream %d has no name/title text: %v", i, stream)
		}
		url, _ := stream["url"].(string)
		external, _ := stream["externalUrl"].(string)
		if strings.TrimSpace(url) == "" && strings.TrimSpace(external) == "" {
			t.Errorf("stream %d has neither url nor externalUrl: %v", i, stream)
		}
		if hints, ok := stream["behaviorHints"]; ok {
			if _, isObject := hints.(map[string]any); !isObject {
				t.Errorf("stream %d behaviorHints is not an object: %v", i, hints)
			}
		}
	}
}

func TestStreamListsCarryStremioContractFields(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	for _, path := range []string{
		"/stream/movie/tt0133093.json",
		"/stream/series/tt0388595:5:13.json",
		"/stream/series/tt0388595:1:2.json",
		"/stream/movie/tt9999999.json",
	} {
		_, body := get(t, server.URL+"/"+testToken+path)
		streams := decodeStreamList(t, body)
		if len(streams) == 0 {
			t.Fatalf("%s returned no streams: %s", path, body)
		}
		assertStreamContract(t, streams)
	}

	_, body := get(t, server.URL+"/"+testToken+"/stream/movie/tt0133093.json")
	streams := decodeStreamList(t, body)
	var ready map[string]any
	for _, stream := range streams {
		if url, _ := stream["url"].(string); strings.Contains(url, "/play/file-matrix/") {
			ready = stream
			break
		}
	}
	if ready == nil {
		t.Fatalf("library movie stream missing: %s", body)
	}
	hints, _ := ready["behaviorHints"].(map[string]any)
	if hints == nil {
		t.Fatalf("library stream has no behaviorHints: %v", ready)
	}
	if hints["notWebReady"] != true {
		t.Errorf("notWebReady for an MKV should be true: %v", hints)
	}
	// fileStream names the file after its published, Plex-safe destination.
	if filename, _ := hints["filename"].(string); filename != "The Matrix (1999) [1080p].mkv" {
		t.Errorf("filename=%q", filename)
	}
	// The binge group matches how fileStream derives it from the measured facts.
	expectedGroup := releaseBingeGroup(usenetRelease{Facts: []releaseFact{
		{Name: measuredFactName, Values: []string{"library"}, State: "observed"},
		{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
	}})
	if expectedGroup == "" || hints["bingeGroup"] != expectedGroup {
		t.Errorf("bingeGroup=%v want %q", hints["bingeGroup"], expectedGroup)
	}
}

func contractMeasuredRelease(title string, languages ...string) usenetRelease {
	facts := []releaseFact{
		{Name: measuredFactName, Values: []string{"library"}, State: "observed"},
		{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
	}
	if len(languages) > 0 {
		facts = append(facts, releaseFact{Name: "audio_languages", Values: languages, State: "observed"})
	}
	return usenetRelease{Title: title, Facts: facts}
}

func TestMeasuredDanishAudioSortsFirst(t *testing.T) {
	danish := streamEntry{release: contractMeasuredRelease("Contract.Show.S01E01.1080p.WEB-DL-ALPHA", "da")}
	english := streamEntry{release: contractMeasuredRelease("Contract.Show.S01E01.1080p.WEB-DL-BETA", "en")}

	if !entryLessKind(danish, english, false, false, false) {
		t.Error("measured Danish audio should sort before English-only audio")
	}
	if entryLessKind(english, danish, false, false, false) {
		t.Error("English-only audio must not sort before measured Danish audio")
	}
	if !entryLessKind(danish, english, true, false, false) {
		t.Error("kids lists should sort measured Danish audio first")
	}

	entries := []streamEntry{english, danish}
	sort.SliceStable(entries, func(i, j int) bool {
		return entryLessKind(entries[i], entries[j], false, false, false)
	})
	if !hasDanishAudio(entries[0].release) || hasDanishAudio(entries[1].release) {
		t.Fatalf("measured Danish audio did not sort first: %q, %q", entries[0].release.Title, entries[1].release.Title)
	}
	if entries[0].release.Title != danish.release.Title || entries[1].release.Title != english.release.Title {
		t.Fatalf("unexpected order: %q, %q", entries[0].release.Title, entries[1].release.Title)
	}
}

func TestBannedReleasesAreHiddenFromStreamLists(t *testing.T) {
	t.Cleanup(func() { setReleaseBans(nil) })

	globalRelease := "The.Matrix.1999.1080p.BluRay.x264-WRONG"
	setReleaseBans([]ReleaseBan{{Key: releaseBanKey(globalRelease, nil), Release: globalRelease, Reason: "wrong language"}})
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	other := target{Kind: "movie", IMDb: "tt0000666"}
	if !releaseBanned(globalRelease) || !releaseBannedFor(movie, globalRelease) || !releaseBannedFor(other, globalRelease) {
		t.Fatal("a global ban should hide the release for every title")
	}
	if releaseBanned("The.Matrix.1999.1080p.BluRay.x264-OTHER") {
		t.Fatal("an unrelated release must stay visible")
	}

	scopedRelease := "Show.S01E01.1080p.WEB-DL-WRONG"
	scope := &ReleaseBanScope{Kind: "series", IMDb: "tt0388595", Title: "Extreme Makeover: Home Edition"}
	setReleaseBans([]ReleaseBan{{Key: releaseBanKey(scopedRelease, scope), Release: scopedRelease, Reason: "wrong audio", Scope: scope}})
	series := target{Kind: "series", IMDb: "tt0388595"}
	otherSeries := target{Kind: "series", IMDb: "tt9999998"}
	if releaseBanned(scopedRelease) {
		t.Fatal("a title-scoped ban must not be global")
	}
	if !releaseBannedFor(series, scopedRelease) {
		t.Fatal("a title-scoped ban should hide the release for its title")
	}
	if releaseBannedFor(otherSeries, scopedRelease) || releaseBannedFor(movie, scopedRelease) {
		t.Fatal("a title-scoped ban must not hide the release for other titles")
	}
	if releaseBannedFor(series, globalRelease) {
		t.Fatal("the replaced global ban should no longer hide anything")
	}
}

func TestKidsStreamListsNeverIncludeAdultTitles(t *testing.T) {
	server, mm := newKidsAddon(t)
	for _, path := range []string{
		"/stream/movie/tt0133093.json",      // in the library, but not a kids title
		"/stream/series/tt0133093:1:1.json", // same title requested as a series
		"/stream/movie/tt0000001.json",      // in the kids catalog, but not in the library
	} {
		_, body := get(t, server.URL+"/"+testToken+path)
		streams := decodeStreamList(t, body)
		assertStreamContract(t, streams)
		if len(streams) != 0 {
			t.Fatalf("%s must not offer streams to a kids profile: %s", path, body)
		}
		if strings.Contains(body, "/play/") {
			t.Fatalf("%s leaked a play URL: %s", path, body)
		}
	}
	if mm.detailReads != 0 {
		t.Fatal("Media Manager was asked about titles a kids profile may not see")
	}

	_, body := get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:5:13.json")
	streams := decodeStreamList(t, body)
	if len(streams) == 0 {
		t.Fatalf("kids catalog title has no streams: %s", body)
	}
	assertStreamContract(t, streams)
	for _, stream := range streams {
		url, _ := stream["url"].(string)
		if !strings.Contains(url, "https://kids.example.test/"+testToken+"/play/") {
			t.Fatalf("kids stream must play through the kids addon: %v", stream)
		}
		hints, _ := stream["behaviorHints"].(map[string]any)
		if hints == nil || hints["notWebReady"] != true {
			t.Fatalf("an MKV stream must be marked notWebReady: %v", stream)
		}
	}
}
