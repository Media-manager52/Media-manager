package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestRecommendedPrefersDanishOverHigherResolution(t *testing.T) {
	danishObserved := []releaseFact{{Name: "subtitle_languages", Values: []string{"da", "en"}, State: "observed"}}
	entry := func(id, title string, facts []releaseFact) streamEntry {
		return streamEntry{release: usenetRelease{ID: id, Title: title, Facts: facts}}
	}

	// 1080p with Danish subtitles beats 4K without Danish.
	entries := []streamEntry{
		entry("4k-plain", "Movie.2024.2160p.BluRay.REMUX", nil),
		entry("1080p-tag", "Movie.2024.1080p.BluRay.NORDiC", nil),
		entry("1080p-da", "Movie.2024.1080p.WEB-DL", danishObserved),
		entry("720p-da", "Movie.2024.720p.WEB-DL", danishObserved),
	}
	if got := recommendedKind(entries, false); entries[got].release.ID != "1080p-da" {
		t.Fatalf("recommended = %s, want 1080p-da", entries[got].release.ID)
	}

	// Among equal danishScore, highest resolution wins.
	bothDanish := []streamEntry{
		entry("1080p-da", "Movie.2024.1080p.BluRay", danishObserved),
		entry("4k-da", "Movie.2024.2160p.WEB-DL", danishObserved),
	}
	if got := recommendedKind(bothDanish, false); bothDanish[got].release.ID != "4k-da" {
		t.Fatalf("recommended = %s, want 4k-da", bothDanish[got].release.ID)
	}

	// Release tag (score 1) beats higher-resolution unknown (score 0).
	tagVs4K := []streamEntry{
		entry("4k-plain", "Movie.2024.2160p.BluRay.REMUX", nil),
		entry("1080p-tag", "Movie.2024.1080p.WEB-DL.NORDiC", nil),
	}
	if got := recommendedKind(tagVs4K, false); tagVs4K[got].release.ID != "1080p-tag" {
		t.Fatalf("recommended = %s, want 1080p-tag", tagVs4K[got].release.ID)
	}

	// Equal danishScore and resolution preserves existing order.
	tied := []streamEntry{
		entry("first", "Movie.2024.1080p.BluRay", danishObserved),
		entry("second", "Movie.2024.1080p.WEB-DL", danishObserved),
	}
	if got := recommendedKind(tied, false); tied[got].release.ID != "first" {
		t.Fatalf("recommended = %s, want first", tied[got].release.ID)
	}
}

func TestEntryLessOrdersDanishAheadOfSourceAndDemotesObservedWithoutDanish(t *testing.T) {
	daSubs := []releaseFact{{Name: "subtitle_languages", Values: []string{"da", "en"}, State: "observed"}}
	enOnly := []releaseFact{{Name: "subtitle_languages", Values: []string{"en", "de"}, State: "observed"}}

	// Rank observed-without-Danish below unknown without adding card text.
	notListed := usenetRelease{Title: "Movie.2024.2160p.REMUX", Facts: enOnly}
	unknown := usenetRelease{Title: "Movie.2024.2160p.WEB-DL"}
	if subtitleEvidenceRank(notListed.subtitleLabel()) >= subtitleEvidenceRank(unknown.subtitleLabel()) {
		t.Fatalf("notListed rank %d should be below unknown rank %d", subtitleEvidenceRank(notListed.subtitleLabel()), subtitleEvidenceRank(unknown.subtitleLabel()))
	}
	if got := friendlySubtitles(notListed); got != "" {
		t.Fatalf("observed without Danish must not add label text, got %q", got)
	}

	// Within the same resolution: Danish observed > Danish tag > unknown > observed without Danish (ahead of REMUX).
	entries := []streamEntry{
		{release: usenetRelease{ID: "4k-remux-en", Title: "Movie.2024.2160p.BluRay.REMUX", Facts: enOnly}},
		{release: usenetRelease{ID: "4k-web-unknown", Title: "Movie.2024.2160p.WEB-DL"}},
		{release: usenetRelease{ID: "4k-web-tag", Title: "Movie.2024.2160p.WEB-DL.NORDiC"}},
		{release: usenetRelease{ID: "4k-web-da", Title: "Movie.2024.2160p.WEB-DL", Facts: daSubs}},
		{release: usenetRelease{ID: "1080p-da", Title: "Movie.2024.1080p.BluRay", Facts: daSubs}},
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entryLessKind(entries[i], entries[j], false, false, false)
	})
	got := make([]string, len(entries))
	for i, e := range entries {
		got[i] = e.release.ID
	}
	want := "4k-web-da,4k-web-tag,4k-web-unknown,4k-remux-en,1080p-da"
	if strings.Join(got, ",") != want {
		t.Fatalf("order = %s, want %s", strings.Join(got, ","), want)
	}

	// Kids mode still places Danish audio ahead of higher resolution.
	kidsEntries := []streamEntry{
		{release: usenetRelease{ID: "4k-da-sub", Title: "Movie.2024.2160p.WEB-DL", Facts: daSubs}},
		{release: usenetRelease{ID: "720p-dkdub", Title: "Movie.2024.720p.WEB-DL.DKDUB"}},
	}
	sort.SliceStable(kidsEntries, func(i, j int) bool {
		return entryLessKind(kidsEntries[i], kidsEntries[j], true, false, false)
	})
	if kidsEntries[0].release.ID != "720p-dkdub" {
		t.Fatalf("kids mode did not keep Danish dub first: %s", kidsEntries[0].release.ID)
	}
}

func TestFriendlySizeAndLibraryCardDisplay(t *testing.T) {
	const (
		kb int64 = 1 << 10
		mb int64 = 1 << 20
		gb int64 = 1 << 30
	)
	for _, tc := range []struct {
		bytes int64
		want  string
	}{
		{0, ""},
		{10, ""},
		{mb - 1, ""},
		{mb, "1 MB"},
		{850 * mb, "850 MB"},
		{1023*mb + 615*kb, "1,0 GB"},
		{gb, "1,0 GB"},
		{42 * gb / 10, "4,2 GB"},
		{994 * gb / 100, "9,9 GB"},
		{996 * gb / 100, "10 GB"},
		{10 * gb, "10 GB"},
		{14 * gb, "14 GB"},
		{67000000000, "62 GB"},
	} {
		if got := friendlySize(tc.bytes); got != tc.want {
			t.Errorf("friendlySize(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}

	a := newAddon(config{PublicBaseURL: "https://addon.example", AddonToken: testToken}, nil, cinemeta{})
	stream := a.fileStream(managedFile{
		ID:                  "f1",
		DestinationRelative: "Movie (2024)/Movie (2024) [1080p].mkv",
		SourceSizeBytes:     42 * gb / 10,
		QualityEvidence: &fileQualityEvidence{Facts: qualityFacts{
			Resolution:        "1080p",
			AudioCodecs:       []string{"ac3"},
			AudioLanguages:    []string{"en"},
			SubtitleLanguages: []string{"da"},
		}},
	})
	title := stream["title"].(string)
	if !strings.HasSuffix(title, " · 4,2 GB") {
		t.Fatalf("library card title = %q, want suffix %q", title, " · 4,2 GB")
	}
}

func TestBadgesJSONPatternsUnchangedWithFileSizes(t *testing.T) {
	raw, err := assetFiles.ReadFile("assets/badges.json")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Filters []struct {
			ID      string `json:"id"`
			Pattern string `json:"pattern"`
		} `json:"filters"`
	}
	if err := json.Unmarshal(raw, &rules); err != nil || len(rules.Filters) == 0 {
		t.Fatalf("badges.json: %v", err)
	}

	hdrBase := regexp.MustCompile(`(?:4K|1440p|1080p|720p) HDR`)
	hdr10 := regexp.MustCompile(`(?:4K|1440p|1080p|720p) HDR10`)
	compiled := make(map[string]*regexp.Regexp, len(rules.Filters))
	for _, f := range rules.Filters {
		if f.ID == "mm-hdr" {
			// Uses PCRE negative lookahead (?!10) for Nuvio; matched below.
			continue
		}
		re, err := regexp.Compile(f.Pattern)
		if err != nil {
			t.Fatalf("badge %s pattern %q: %v", f.ID, f.Pattern, err)
		}
		compiled[f.ID] = re
	}

	matchBadges := func(card streamCard) string {
		text := card.name() + "\n" + card.text()
		var matched []string
		for _, f := range rules.Filters {
			var ok bool
			if f.ID == "mm-hdr" {
				ok = hdrBase.MatchString(text) && !hdr10.MatchString(text)
			} else {
				ok = compiled[f.ID].MatchString(text)
			}
			if ok {
				matched = append(matched, f.ID)
			}
		}
		return strings.Join(matched, ",")
	}

	cases := []streamCard{
		{
			release: usenetRelease{
				Title: "Movie.2024.2160p.BluRay.REMUX.DV.HDR.TrueHD.7.1.Atmos",
				Facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}},
			},
			role:  cardReady,
			ready: true,
		},
		{
			release: usenetRelease{
				Title: "Movie.2024.1080p.WEB-DL.HDR.DKDUB",
			},
			role: cardRecommended,
		},
		{
			release: usenetRelease{
				Title: "Movie.2024.1080p.WEB-DL.HDR10Plus.NORDiC",
			},
			role: cardPlain,
		},
		{
			release: usenetRelease{
				Title: "Movie.2024.720p.WEB-DL",
			},
			role:  cardReady,
			ready: true,
			place: "I dit bibliotek",
		},
	}

	const (
		mb int64 = 1 << 20
		gb int64 = 1 << 30
	)
	for i, base := range cases {
		withoutSize := matchBadges(base)
		for _, sz := range []int64{850 * mb, 42 * gb / 10, 14 * gb} {
			withSize := base
			withSize.size = sz
			if got := matchBadges(withSize); got != withoutSize {
				t.Errorf("case %d (size=%d): badges=%q, want %q (text=%q)", i, sz, got, withoutSize, withSize.text())
			}
		}
	}

	// Verify season pack, DD+, WEB-DL, WEBRip, Blu-ray vs Remux, and language badges trigger cleanly.
	packCard := streamCard{
		release: usenetRelease{
			Title: "Blue.Skies.S01.1080p.AMZN.WEB-DL.DDP5.1.H.264-GRP",
			Facts: []releaseFact{{Name: "audio_languages", Values: []string{"en"}, State: "observed"}},
		},
		role: cardRecommended,
	}
	gotPack := matchBadges(packCard)
	for _, want := range []string{"mm-anbefalet", "mm-1080p", "mm-ddplus", "mm-webdl", "mm-engelsk-tale", "mm-saesonpakke"} {
		if !strings.Contains(gotPack, want) {
			t.Errorf("season pack card badges=%q missing %q (name=%q text=%q)", gotPack, want, packCard.name(), packCard.text())
		}
	}
	remuxCard := streamCard{
		release: usenetRelease{Title: "Movie.2024.2160p.BluRay.REMUX.TrueHD.7.1"},
		role:    cardPlain,
	}
	gotRemux := matchBadges(remuxCard)
	if !strings.Contains(gotRemux, "mm-remux") || strings.Contains(gotRemux, "mm-bluray") {
		t.Errorf("remux card should match mm-remux and not mm-bluray: %q (text=%q)", gotRemux, remuxCard.text())
	}
	blurayCard := streamCard{
		release: usenetRelease{Title: "Movie.2024.1080p.BluRay.DTS-HD.MA.5.1"},
		role:    cardPlain,
	}
	gotBluray := matchBadges(blurayCard)
	if !strings.Contains(gotBluray, "mm-bluray") || !strings.Contains(gotBluray, "mm-dts") || strings.Contains(gotBluray, "mm-remux") {
		t.Errorf("bluray card badges=%q (text=%q)", gotBluray, blurayCard.text())
	}
}

func TestLoadStreamsDeduplicatesSavedPackFromUsenetResults(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	const packSize = int64(14 << 30)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: []usenetRelease{
				{
					ID:      choiceID,
					Title:   "Show S05 1080p WEB-DL-GRP", // same release title as saved pack (spaces vs dots)
					Indexer: "NZBFinder",
					Facts: []releaseFact{
						{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"},
						{Name: "size", Values: []string{"15032385536"}, State: "observed"},
					},
				},
				{
					ID:      "22222222-2222-4222-8222-222222222222",
					Title:   "Show.S05.2160p.WEB-DL-OTHER",
					Indexer: "NZBFinder",
				},
			}}})
			return
		}
		mm.handler(t).ServeHTTP(w, r)
	}))
	defer upstream.Close()

	a.mm.base = upstream.URL
	a.cfg.ReadyFirst, a.cfg.UsenetEnabled = true, true
	a.cfg.UsenetStateDir = t.TempDir()
	a.usenet = newUsenet(a)

	packPath := "/nuvio/Show.S05.1080p.WEB-DL-GRP/Show.S05E13.mkv"
	full := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(packPath, "/")))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pack"), 0600); err != nil {
		t.Fatal(err)
	}
	a.usenet.history.Packs = []savedPack{{
		Kind:       "series",
		IMDb:       "tt0388595",
		Season:     5,
		Episode:    13,
		Release:    "Show.S05.1080p.WEB-DL-GRP",
		URL:        packPath,
		Path:       packPath,
		PreparedAt: time.Now(),
		Evidence:   "🇩🇰 Danish subtitles · Indexer reported",
		Size:       packSize,
	}}

	streams, err := a.streamsFor(context.Background(), target{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13})
	if err != nil {
		t.Fatal(err)
	}
	// Expect: saved pack card + library file + other 2160p release (duplicate search result dropped).
	if len(streams) != 3 {
		t.Fatalf("streams = %d (%v), want 3", len(streams), streams)
	}
	if !strings.Contains(streams[0]["title"].(string), "Danske undertekster") || !strings.Contains(streams[0]["title"].(string), "14 GB") {
		t.Fatalf("saved pack card missing persisted facts: %q", streams[0]["title"])
	}
	for _, s := range streams {
		if strings.HasSuffix(s["url"].(string), "/usenet/"+choiceID) {
			t.Fatalf("duplicate Usenet search result for saved pack was not removed: %v", streams)
		}
	}
	if !strings.HasSuffix(streams[2]["url"].(string), "/usenet/22222222-2222-4222-8222-222222222222") {
		t.Fatalf("other Usenet release missing: %v", streams)
	}
}

// Danish evidence does not make a low-quality copy the recommended one while
// a 720p or better copy exists.
func TestRecommendedDanishNeedsAtLeast720p(t *testing.T) {
	danishSD := streamEntry{release: usenetRelease{Title: "Film.2020.480p.WEB.DANISH-X", Facts: []releaseFact{{Name: "resolution", Values: []string{"480p"}, State: "observed"}, {Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}}}
	english1080 := streamEntry{release: usenetRelease{Title: "Film.2020.1080p.WEB-DL-Y", Facts: []releaseFact{{Name: "resolution", Values: []string{"1080p"}, State: "observed"}}}}
	danish720 := streamEntry{release: usenetRelease{Title: "Film.2020.720p.WEB-DL-Z", Facts: []releaseFact{{Name: "resolution", Values: []string{"720p"}, State: "observed"}, {Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}}}
	if got := recommendedKind([]streamEntry{english1080, danishSD}, false); got != 0 {
		t.Fatalf("480p Danish beat 1080p: %d", got)
	}
	if got := recommendedKind([]streamEntry{english1080, danishSD, danish720}, false); got != 2 {
		t.Fatalf("720p Danish not preferred: %d", got)
	}
	if got := recommendedKind([]streamEntry{danishSD}, false); got != 0 {
		t.Fatalf("only copy not picked: %d", got)
	}
}

func TestSeasonPacksComeBeforeSingleEpisodes(t *testing.T) {
	danish := []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}
	entry := func(id, title string, facts []releaseFact) streamEntry {
		return streamEntry{release: usenetRelease{ID: id, Title: title, Facts: facts}}
	}
	series := func(entries []streamEntry, kids bool) {
		sort.SliceStable(entries, func(i, j int) bool { return entryLessKind(entries[i], entries[j], kids, false, true) })
	}
	// At equal Danish evidence a 1080p season pack beats a 4K single episode.
	entries := []streamEntry{
		entry("4k-episode", "Show.S01E01.2160p.WEB-DL", danish),
		entry("pack", "Show.S01.1080p.WEB-DL", danish),
		entry("sd-pack", "Show.S01.480p.WEB-DL", danish),
		entry("two-episodes", "Show.S01E01-E02.1080p.WEB-DL", danish),
		entry("whole", "Show.Complete.Series.1080p.WEB-DL", danish),
	}
	if got := recommendedKind(entries, true); entries[got].release.ID != "pack" {
		t.Fatalf("recommended = %s, want the season pack", entries[got].release.ID)
	}
	series(entries, false)
	if entries[0].release.ID != "pack" {
		t.Fatalf("order starts with %s, want the season pack", entries[0].release.ID)
	}
	for _, e := range entries {
		if e.release.ID != "pack" && preferredPack(e) {
			t.Fatalf("%s counts as a season pack", e.release.ID)
		}
	}
	// Danish subtitles still come first: a pack without them does not win,
	// neither the pick nor the list.
	mixed := []streamEntry{entry("pack-plain", "Show.S01.1080p.WEB-DL", nil), entry("episode-da", "Show.S01E01.1080p.WEB-DL", danish)}
	if got := recommendedKind(mixed, true); mixed[got].release.ID != "episode-da" {
		t.Fatalf("recommended = %s, want the Danish episode", mixed[got].release.ID)
	}
	series(mixed, false)
	if mixed[0].release.ID != "episode-da" {
		t.Fatalf("list starts with %s, want the Danish episode", mixed[0].release.ID)
	}
	// Kids: Danish speech first, then the pack.
	speech := []releaseFact{{Name: "audio_languages", Values: []string{"da"}, State: "observed"}}
	kids := []streamEntry{entry("pack-en", "Show.S01.1080p.WEB-DL", nil), entry("episode-da", "Show.S01E01.1080p.WEB-DL", speech), entry("pack-da", "Show.S01.720p.WEB-DL", speech)}
	series(kids, true)
	if kids[0].release.ID != "pack-da" || kids[1].release.ID != "episode-da" {
		t.Fatalf("kids order %s, %s", kids[0].release.ID, kids[1].release.ID)
	}
	// A pack that needs a Dolby Vision TV is not preferred.
	dv := entry("pack-dv", "Show.S01.2160p.DV.WEB-DL", append(measuredFacts("da"), releaseFact{Name: "dv_profile", Values: []string{"5"}, State: "observed"}))
	if preferredPack(dv) {
		t.Fatal("a Dolby Vision-only pack is preferred")
	}
	// Films keep their order: no pack rule.
	if got := recommendedKind([]streamEntry{entry("a", "Movie.2024.1080p", danish), entry("b", "Movie.2024.2160p", danish)}, false); got != 1 {
		t.Fatal("film pick changed")
	}
}

func TestSmallerCopyFallsBackTo1080pFor4KWithoutMatchingDanish(t *testing.T) {
	const gb = 1 << 30
	danish := []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}
	entries := []streamEntry{
		{release: usenetRelease{ID: "4k-da", Title: "Love.Actually.2003.2160p.BluRay.REMUX", Facts: danish}, size: 61 * gb},
		{release: usenetRelease{ID: "4k-web", Title: "Love.Actually.2003.2160p.WEB-DL", Facts: danish}, size: 18 * gb},
		{release: usenetRelease{ID: "1080p-en", Title: "Love.Actually.2003.1080p.WEB-DL"}, size: 6 * gb},
	}
	out, roles := highlight(entries, false, true, "movie")
	if len(out) != 3 || out[0].release.ID != "4k-da" || roles[0] != cardRecommended {
		t.Fatalf("unexpected recommendation: %v %v", out, roles)
	}
	if out[1].release.ID != "1080p-en" || roles[1] != cardSmaller {
		t.Fatalf("expected 1080p fallback copy in slot 2 as cardSmaller, got id=%q role=%v", out[1].release.ID, roles[1])
	}
}

// Nuvio checks decoder tokens first and consults metadata only for groups
// without a decoder match. These inputs also occur without a card title.
func TestCinemaBadgePlayerAndCardVocabulary(t *testing.T) {
	raw, err := assetFiles.ReadFile("assets/badges.json")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Filters []struct{ ID, Pattern, GroupID string }
	}
	if err := json.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	patterns := map[string]*regexp.Regexp{}
	positions := map[string]int{}
	for i, f := range rules.Filters {
		if f.GroupID == "" {
			t.Fatal("missing player group", f.ID)
		}
		positions[f.ID] = i
		if f.ID != "mm-hdr" {
			patterns[f.ID] = regexp.MustCompile(f.Pattern)
		}
	}
	for _, tc := range []struct {
		id, text string
		want     bool
	}{
		{"mm-dts", "DTS 5.1", false}, {"mm-dts", "DTS:X", false}, {"mm-dts", "DTS DTS-HD DTS-HD MA 5.1", true},
		{"mm-ddplus", "2160p 4K UHD HEVC DD+ DDP EAC3 5.1", true},
		{"mm-truehd", "1080p FHD TrueHD 7.1", true},
		{"mm-4k", "2160p 4K UHD HEVC", true},
		{"mm-dansk-tale", "2160p 4K UHD HEVC 5.1 da Danish", true},
		{"mm-dansk-tale", "Film.Danish.1080p.mkv", false},
		{"mm-dansk-tekst", "Dansk tekst ikke bekræftet", false},
		{"mm-engelsk-tale", "1080p FHD AVC en English", true},
		{"mm-saesonpakke", "Hele sæson 12 i én pakke", true},
		{"mm-ready", readyShort, true},
	} {
		if re := patterns[tc.id]; re == nil || re.MatchString(tc.text) != tc.want {
			t.Errorf("%s on %q, want %v", tc.id, tc.text, tc.want)
		}
	}
	if positions["mm-dansk-tekst"] >= positions["mm-4k"] || positions["mm-dansk-tale"] >= positions["mm-4k"] {
		t.Fatal("language badges must be visible before technical details")
	}
}
