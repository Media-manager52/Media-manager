package acquisition

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/releases"
)

func measuredValues(facts []releases.Fact, name string) string {
	for _, fact := range facts {
		if fact.Name == name {
			return strings.Join(fact.Values, ",")
		}
	}
	return ""
}

func boolPointer(value bool) *bool { return &value }

func TestMeasuredFactsReadSpokenAndSubtitleLanguages(t *testing.T) {
	evidence := mediainfo.Evidence{
		VideoTracks: []mediainfo.Track{
			{Codec: "h264", Width: 1920, Height: 804},
			{Codec: "png", Width: 3840, Height: 2160, AttachedPic: true},
		},
		AudioTracks: []mediainfo.Track{
			{Codec: "eac3", Channels: 6, CanonicalLanguage: "en", Language: "eng", Default: true},
			{Codec: "eac3", Channels: 6, Language: "und", Title: "Dansk"},
			{Codec: "aac", Channels: 2, Language: "eng", CanonicalLanguage: "en", Title: "Commentary with the director"},
			{Codec: "aac", Channels: 2, Language: "dan", CanonicalLanguage: "da", Title: "Synstolkning", VisualImpaired: true},
		},
		SubtitleTracks: []mediainfo.Track{
			{Codec: "subrip", Language: "dan", Title: "Danish | Forced", Forced: boolPointer(true)},
			{Codec: "subrip", Language: "swe"},
			{Codec: "subrip", Language: "eng", Title: "English (SDH)"},
		},
	}
	duration := 5400.0
	evidence.DurationSeconds = &duration
	media := measuredFromEvidence(evidence, "Example.2020.1080p.mkv")
	facts := measuredFacts(media, time.Now())
	for name, want := range map[string]string{
		MeasuredFact:                "ffprobe",
		"audio_languages":           "en,da",
		"extra_audio_languages":     "en,da",
		"subtitle_languages":        "sv,en",
		"forced_subtitle_languages": "da",
		"resolution":                "1080p",
		"audio_codec":               "eac3",
		"audio_channels":            "6 channels",
		"duration":                  "90",
	} {
		if got := measuredValues(facts, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestMeasuredFactsFallBackToTheUploadsNFO(t *testing.T) {
	media := MeasuredMedia{
		Version:      MeasuredMediaVersion,
		Width:        1920,
		Height:       1080,
		Audio:        []MeasuredAudio{{Codec: "aac", Channels: 2, Default: true}},
		Subtitles:    []MeasuredSubtitle{{Title: "Track 1"}},
		NFOAudio:     []string{"da"},
		NFOSubtitles: []string{"da"},
		HasNFO:       true,
	}
	facts := measuredFacts(media, time.Now())
	if got := measuredValues(facts, "audio_languages"); got != "da" {
		t.Fatalf("untagged track with a Danish NFO = %q", got)
	}
	if got := measuredValues(facts, "subtitle_languages"); got != "da" {
		t.Fatalf("subtitles from the NFO = %q", got)
	}
	if got := measuredValues(facts, MeasuredFact); got != "ffprobe,nfo" {
		t.Fatalf("sources = %q", got)
	}
	// A track tagged with a language other than Matroska's default English
	// is never overruled by the NFO.
	media.Audio[0].Language = "sv"
	if got := measuredValues(measuredFacts(media, time.Now()), "audio_languages"); got != "sv" {
		t.Fatalf("tagged Swedish track = %q", got)
	}
}

func TestALoneDefaultEnglishTrackYieldsToTheUploadsNFO(t *testing.T) {
	media := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Language: "en", Default: true}}, NFOAudio: []string{"da"}, HasNFO: true}
	if got := measuredValues(measuredFacts(media, time.Now()), "audio_languages"); got != "" {
		t.Fatalf("doubtful English track still stated as %q", got)
	}
	media.NFOAudio = []string{"en", "da"}
	if got := measuredValues(measuredFacts(media, time.Now()), "audio_languages"); got != "en" {
		t.Fatalf("English confirmed by the NFO = %q", got)
	}
}

func TestSeasonPackEpisodesAreMeasuredApart(t *testing.T) {
	if got := measurementPart(BrowseInput{Kind: catalog.KindSeries, Season: 1, Episode: 2}); got != "S01E02" {
		t.Fatalf("episode part = %q", got)
	}
	if got := measurementPart(BrowseInput{Kind: catalog.KindMovie}); got != "" {
		t.Fatalf("film part = %q", got)
	}
}

func TestOnlyForcedDanishSubtitlesAreNotDanishSubtitles(t *testing.T) {
	media := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Language: "en"}}, Subtitles: []MeasuredSubtitle{
		{Language: "da", Forced: true}, {Language: "en", HearingImpaired: true},
	}}
	facts := measuredFacts(media, time.Now())
	if got := measuredValues(facts, "subtitle_languages"); got != "en" {
		t.Fatalf("full subtitles = %q", got)
	}
	if got := measuredValues(facts, "forced_subtitle_languages"); got != "da" {
		t.Fatalf("forced subtitles = %q", got)
	}
	// A subtitle file beside the video is not given to the player, and an
	// NFO cannot add subtitles the file does not hold.
	media.Subtitles = []MeasuredSubtitle{externalSubtitle(".da")}
	media.NFOSubtitles = []string{"da"}
	if got := measuredValues(measuredFacts(media, time.Now()), "subtitle_languages"); got != "" {
		t.Fatalf("subtitle file or NFO counted as playable subtitles: %q", got)
	}
}

func TestExternalSubtitleNames(t *testing.T) {
	for suffix, want := range map[string]MeasuredSubtitle{
		".da":        {Language: "da", External: true},
		".Forced.da": {Language: "da", Forced: true, External: true},
		".en.sdh":    {Language: "en", HearingImpaired: true, External: true},
		".Danish":    {Language: "da", External: true},
		".und":       {External: true},
		"":           {External: true},
		".hd.da":     {Language: "da", External: true},
		".en.hi":     {Language: "en", HearingImpaired: true, External: true},
		".hi":        {Language: "hi", External: true},
	} {
		if got := externalSubtitle(suffix); got != want {
			t.Errorf("%q = %+v, want %+v", suffix, got, want)
		}
	}
}

func TestApplyMeasuredFactsReplacesLanguagesButKeepsRicherDetails(t *testing.T) {
	now := time.Now()
	facts := []releases.Fact{
		{Name: "audio_language_hints", Values: []string{"da"}, State: releases.FactInferred},
		{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactInferred},
		{Name: "audio_codec", Values: []string{"dts_hd_ma"}, State: releases.FactObserved},
		{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: releases.FactInferred},
		{Name: "resolution", Values: []string{"2160p"}, State: releases.FactInferred},
		{Name: "size", Values: []string{"123"}, State: releases.FactObserved},
	}
	media := MeasuredMedia{Version: MeasuredMediaVersion, Width: 1920, Height: 1080, DynamicRange: "pq",
		Audio: []MeasuredAudio{{Language: "en", Codec: "dts", Channels: 6, Default: true}}, Subtitles: []MeasuredSubtitle{{Language: "sv"}}}
	out := applyMeasuredFacts(facts, media, now)
	for name, want := range map[string]string{
		"audio_language_hints": "",
		"audio_languages":      "en",
		"subtitle_languages":   "sv",
		"audio_codec":          "dts_hd_ma",
		"dynamic_range":        "dolby_vision",
		"resolution":           "1080p",
		"size":                 "123",
		"audio_channels":       "6 channels",
	} {
		if got := measuredValues(out, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	// What came from the file is named, so a card can drop it all again.
	if got := measuredValues(out, MeasuredFieldsFact); !strings.Contains(got, "audio_channels") || !strings.Contains(got, "resolution") || strings.Contains(got, "audio_codec") {
		t.Errorf("measured fields = %q", got)
	}
}

func TestAMeasuredFileWithoutSubtitlesLosesTheNameHint(t *testing.T) {
	facts := []releases.Fact{
		{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactInferred},
		{Name: "audio_languages", Values: []string{"da"}, State: releases.FactInferred},
		{Name: "language", Values: []string{"Danish"}, State: releases.FactObserved},
	}
	media := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Codec: "aac", Channels: 2}}, Subtitles: []MeasuredSubtitle{}}
	out := applyMeasuredFacts(facts, media, time.Now())
	if got := measuredValues(out, "subtitle_languages"); got != "" {
		t.Fatalf("name hint kept as subtitles: %q", got)
	}
	if got := measuredValues(out, "audio_languages"); got != "" {
		t.Fatalf("name hint kept as audio: %q", got)
	}
	if got := measuredValues(out, "language"); got != "Danish" {
		t.Fatalf("the indexer's own attribute was dropped: %q", got)
	}
}

func TestTheIndexersLanguageOnlyStandsInForAnUnnamedTrack(t *testing.T) {
	indexer := []releases.Fact{{Name: "language", Values: []string{"English"}, State: releases.FactObserved}}
	unnamed := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Codec: "aac"}}}
	if got := measuredValues(applyMeasuredFacts(indexer, unnamed, time.Now()), "language"); got != "English" {
		t.Fatalf("unnamed track lost the indexer's language: %q", got)
	}
	doubtful := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Language: "en"}}, NFOAudio: []string{"da"}}
	if got := measuredValues(applyMeasuredFacts(indexer, doubtful, time.Now()), "language"); got != "" {
		t.Fatalf("doubtful track kept the indexer's language: %q", got)
	}
	named := MeasuredMedia{Version: MeasuredMediaVersion, Audio: []MeasuredAudio{{Language: "da"}}, File: "/nuvio/Example/Example.mkv"}
	out := applyMeasuredFacts(indexer, named, time.Now())
	if got := measuredValues(out, "language"); got != "" {
		t.Fatalf("named track kept the indexer's language: %q", got)
	}
	if got := measuredValues(out, MeasuredPathFact); got != "/nuvio/Example/Example.mkv" {
		t.Fatalf("measured path = %q", got)
	}
}

func TestDirectorsCutIsNotACommentaryTrack(t *testing.T) {
	media := measuredFromEvidence(mediainfo.Evidence{AudioTracks: []mediainfo.Track{
		{Codec: "eac3", Language: "eng", Title: "English - Director's Cut 5.1"},
		{Codec: "aac", Language: "eng", Title: "Director's commentary"},
	}}, "/x.mkv")
	if media.Audio[0].Extra || !media.Audio[1].Extra {
		t.Fatalf("extra tracks = %+v", media.Audio)
	}
}

func TestMeasuredResolutionUsesWidthToo(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		want          string
	}{{3840, 1600, "2160p"}, {1920, 800, "1080p"}, {1280, 536, "720p"}, {720, 576, "576p"}, {640, 360, "480p"}} {
		if got := measuredResolution(tc.width, tc.height); got != tc.want {
			t.Errorf("%dx%d = %s, want %s", tc.width, tc.height, got, tc.want)
		}
	}
}

func TestTrackLanguageIgnoresUndeterminedTags(t *testing.T) {
	for _, tc := range []struct {
		track mediainfo.Track
		want  string
	}{
		{mediainfo.Track{Language: "und"}, ""},
		{mediainfo.Track{Language: "und", Title: "Danish 5.1"}, "da"},
		{mediainfo.Track{Language: "", Title: "DK"}, "da"},
		{mediainfo.Track{Language: "dan"}, "da"},
		{mediainfo.Track{Language: "xyz", Title: "Original"}, ""},
		{mediainfo.Track{Language: "", Title: "DD5.1"}, ""},
		{mediainfo.Track{Language: "eng", Title: "Dansk"}, "da"},
		{mediainfo.Track{Language: "eng", Title: "English 5.1"}, "en"},
		{mediainfo.Track{Language: "eng"}, "en"},
	} {
		if got := trackLanguage(tc.track); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.track, got, tc.want)
		}
	}
}

func TestReadSiblingsTakesOnlyThisVideosFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nuvio", "Show.S01.1080p-GRP")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"Show.S01E01.1080p-GRP.mkv":           "video",
		"Show.S01E01.1080p-GRP.da.srt":        "1",
		"Show.S01E01.1080p-GRP.Forced.da.srt": "1",
		"Show.S01E010.1080p-GRP.en.srt":       "1",
		"Show.S01E01.1080p-GRP2.sv.srt":       "1",
		"Show.S01.1080p-GRP.nfo":              "Audio: Danish",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := readSiblings(context.Background(), root, "nuvio/Show.S01.1080p-GRP/Show.S01E01.1080p-GRP.mkv")
	if found.videoSize != 5 || len(found.subtitles) != 2 || string(found.nfo) != "Audio: Danish" {
		t.Fatalf("siblings = %+v nfo=%q", found.subtitles, found.nfo)
	}
	// A second NFO makes the release folder's NFO ambiguous.
	if err := os.WriteFile(filepath.Join(dir, "Show.S01E02.1080p-GRP.nfo"), []byte("Audio: English"), 0o600); err != nil {
		t.Fatal(err)
	}
	if found := readSiblings(context.Background(), root, "nuvio/Show.S01.1080p-GRP/Show.S01E01.1080p-GRP.mkv"); found.nfo != nil {
		t.Fatalf("an ambiguous NFO was read: %q", found.nfo)
	}
}

func TestMeasuredDolbyVisionProfile(t *testing.T) {
	zero := 0
	media := measuredFromEvidence(mediainfo.Evidence{VideoTracks: []mediainfo.Track{{Codec: "hevc", Width: 3840, Height: 2160, DVProfile: 5, DVCompatibility: &zero}}}, "/x.mkv")
	facts := measuredFacts(media, time.Now())
	if measuredValues(facts, DVProfileFact) != "5" || measuredValues(facts, DVCompatibilityFact) != "0" || measuredValues(facts, "dynamic_range") != "dolby_vision" {
		t.Fatalf("facts = %+v", facts)
	}
	named := []releases.Fact{{Name: "dynamic_range", Values: []string{"hdr"}, State: releases.FactInferred}}
	if got := measuredValues(applyMeasuredFacts(named, media, time.Now()), "dynamic_range"); got != "dolby_vision" {
		t.Fatalf("a name's HDR kept beside a measured Dolby Vision track: %q", got)
	}
}

func TestASeasonPackEpisodeTakesOnlyTheLanguagesOfTheMeasuredOne(t *testing.T) {
	first := MeasuredMedia{Version: MeasuredMediaVersion, File: "/nuvio/Show.S01/Show.S01E01.mkv", DurationSeconds: 1300, Width: 1920, Height: 1080, VideoCodec: "h264",
		Audio:     []MeasuredAudio{{Language: "da", Codec: "aac", Channels: 2}},
		Subtitles: []MeasuredSubtitle{{Language: "da"}}}
	pack := packLanguages(first)
	if pack.DurationSeconds != 0 || pack.Width != 0 || pack.VideoCodec != "" || pack.File != first.File {
		t.Fatalf("pack languages kept another file's details: %+v", pack)
	}
	// Another episode keeps its own resolution and sound; only the
	// languages come from the measured episode.
	own := []releases.Fact{
		{Name: "resolution", Values: []string{"720p"}, State: releases.FactObserved},
		{Name: "audio_codec", Values: []string{"ac3"}, State: releases.FactObserved},
		{Name: "audio_languages", Values: []string{"en"}, State: releases.FactInferred},
	}
	facts := map[string][]string{}
	for _, fact := range applyPackLanguages(own, pack, time.Now()) {
		facts[fact.Name] = fact.Values
	}
	if strings.Join(facts["audio_languages"], ",") != "da" || strings.Join(facts["subtitle_languages"], ",") != "da" ||
		strings.Join(facts["resolution"], ",") != "720p" || strings.Join(facts["audio_codec"], ",") != "ac3" || len(facts[MeasuredFact]) == 0 {
		t.Fatalf("facts = %v", facts)
	}
}

func TestTransientAltMountPrepareErrorsAreClassifiedUnavailable(t *testing.T) {
	for _, err := range []error{
		altmount.APIError{StatusCode: http.StatusInternalServerError, Message: "boom"},
		altmount.APIError{StatusCode: http.StatusServiceUnavailable, Message: "down"},
		altmount.APIError{StatusCode: http.StatusUnauthorized, Message: "bad key"},
		altmount.APIError{StatusCode: http.StatusTooManyRequests, Message: "slow down"},
		&url.Error{Op: "Post", URL: "http://altmount:8080", Err: errors.New("connection refused")},
		io.ErrUnexpectedEOF,
	} {
		if !isTransientAltMountPrepareError(err) {
			t.Fatalf("expected transient error for %T (%v)", err, err)
		}
	}
	for _, err := range []error{
		altmount.APIError{StatusCode: http.StatusBadRequest, Message: "bad nzb"},
		ErrStreamReleaseDead,
		ErrStreamAmbiguous,
		altmount.ErrStreamResponse,
		context.DeadlineExceeded,
	} {
		if isTransientAltMountPrepareError(err) {
			t.Fatalf("expected non-transient error for %T (%v)", err, err)
		}
	}
}
