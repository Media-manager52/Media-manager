package stremio

import (
	"math"
	"testing"
)

func addUsenetReleaseNameFuzzSeeds(f *testing.F) {
	for _, title := range []string{
		"",
		"A",
		"MobLand.S01E01.NORDiC.1080p.WEB-DL.H.264-TWASERiES",
		"Inside.Out.2.2024.DANiSH.HDR.2160p.WEB.H265-TOOSA",
		"Movie.2024.1080p.MULTi.Dansk.Tale.AC3-GRP",
		"Movie.2024.720p.WEB-DL.DKDUB-GRP",
		"Frozen.2013.NORDiC.ENG.2160p.BluRay.TrueHD.7.1.Atmos.x265-NorTekst",
		"Movie.2024.1080p.WEB-DL.DDP5.1.H.264-GRP",
		"Movie.2024.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.7.1.Atmos-GRP",
		"Movie.2024.1080p.BluRay.DTS.X.7.1",
		"UFC.322.Early.Prelims.720p.WEB.H264-RBB",
		"The.Danish.Girl.2015.1080p.BluRay.DTS-GRP",
		"Show S01E01 1080p WEB-DL DDP2.0-MeGusta",
		"Movie.2024.1080p.WEB-DL-HDRip",
		"Movie.2024.1080p.HDCAM",
		"Movie.2024.2160p.REMUX.HDR10Plus.DDP5.1.HEVC",
		"Movie.2024.1080p.BluRay.DTS-HD.MA.5.1",
		"Movie.2024.1080p.WEB-DL.E-AC-3.5.1",
		"Movie.2024.1080p.WEB-DL.AAC2.0",
		"Movie.2024.1080p.WEB-DL.Without.Audio.Metadata",
		"The.Simpsons.S01-S37.1080p.WEB-DL",
		"Amélie.2001.1080p",
		"80.års.fødselsdagen.2025.DANiSH.1080p",
		"Movie.2024.1080p.WEB-DL-",
		"Movie.2024.1080p.WEB-DL-GRP[rarbg]",
		"   ",
		"NaN",
		"Inf",
	} {
		f.Add(title)
	}
}

func equalFloatBits(a, b float64) bool {
	return math.Float64bits(a) == math.Float64bits(b)
}

func FuzzUsenetReleaseNamePresentation(f *testing.F) {
	addUsenetReleaseNameFuzzSeeds(f)
	f.Fuzz(func(t *testing.T, title string) {
		r := usenetRelease{Title: title}

		q := qualityOrder(r)
		again := qualityOrder(r)
		if q.resolution != again.resolution ||
			q.source != again.source ||
			q.dynamic != again.dynamic ||
			q.audio != again.audio ||
			q.size != again.size ||
			!equalFloatBits(q.bitrate, again.bitrate) {
			t.Fatalf("qualityOrder is not deterministic for %q", title)
		}
		if q.resolution < 0 || q.resolution > 6 {
			t.Fatalf("resolution rank %d out of range for %q", q.resolution, title)
		}
		if q.source < 0 || q.source > 6 {
			t.Fatalf("source rank %d out of range for %q", q.source, title)
		}
		if q.dynamic < 0 || q.dynamic > 3 {
			t.Fatalf("dynamic range rank %d out of range for %q", q.dynamic, title)
		}
		if q.audio < 0 || q.audio > 11 {
			t.Fatalf("audio rank %d out of range for %q", q.audio, title)
		}

		quality := qualityFromFacts(r)
		if quality != qualityFromFacts(r) {
			t.Fatalf("qualityFromFacts is not deterministic for %q", title)
		}
		resolutionText := qualityFromText(title)
		if resolutionText != qualityFromText(title) {
			t.Fatalf("qualityFromText is not deterministic for %q", title)
		}
		switch resolutionText {
		case "", "2160p", "1440p", "1080p", "720p", "576p", "480p":
		default:
			t.Fatalf("qualityFromText(%q)=%q", title, resolutionText)
		}

		subtitle := r.subtitleLabel()
		if subtitle != r.subtitleLabel() {
			t.Fatalf("subtitleLabel is not deterministic for %q", title)
		}
		danishTag := hasDanishSubtitleTag(title)
		if danishTag != hasDanishSubtitleTag(title) {
			t.Fatalf("hasDanishSubtitleTag is not deterministic for %q", title)
		}

		flags := []bool{hasDolbyVision(r), hasHDR10Plus(r), hasHDR(r), hasHLG(r)}
		flagsAgain := []bool{hasDolbyVision(r), hasHDR10Plus(r), hasHDR(r), hasHLG(r)}
		for index := range flags {
			if flags[index] != flagsAgain[index] {
				t.Fatalf("HDR detection is not deterministic for %q", title)
			}
		}

		sourceRank := titleSourceRank(title)
		if sourceRank < 0 || sourceRank > 6 {
			t.Fatalf("titleSourceRank(%q)=%d out of range", title, sourceRank)
		}
		if sourceRank != titleSourceRank(title) {
			t.Fatalf("titleSourceRank is not deterministic for %q", title)
		}

		audioRank := titleAudioRank(title)
		if audioRank < 0 || audioRank > 8 {
			t.Fatalf("titleAudioRank(%q)=%d out of range", title, audioRank)
		}
		if audioRank != titleAudioRank(title) {
			t.Fatalf("titleAudioRank is not deterministic for %q", title)
		}

		audioLabel := titleAudioLabel(title)
		if audioLabel != titleAudioLabel(title) {
			t.Fatalf("titleAudioLabel is not deterministic for %q", title)
		}
		channels := titleChannelsLabel(title)
		switch channels {
		case "", "5.1", "7.1", "7.1.4":
		default:
			t.Fatalf("titleChannelsLabel(%q)=%q", title, channels)
		}
		if channels != titleChannelsLabel(title) {
			t.Fatalf("titleChannelsLabel is not deterministic for %q", title)
		}
		if score := channelsScore(title); score < 0 || score > 3 {
			t.Fatalf("channelsScore(%q)=%d out of range", title, score)
		}

		_ = metadataScore(r)
		_ = audioRankFromValue(title)
		_ = sourceRankFromValue(title)

		timed := usenetRelease{
			Title: title,
			Facts: []releaseFact{
				{Name: "duration", Values: []string{title}, State: "observed"},
				{Name: "size", Values: []string{"1000000000"}, State: "observed"},
			},
		}
		if !equalFloatBits(releaseBitrate(timed), releaseBitrate(timed)) {
			t.Fatalf("releaseBitrate is not deterministic for %q", title)
		}
		if !equalFloatBits(durationSeconds(title), durationSeconds(title)) {
			t.Fatalf("durationSeconds is not deterministic for %q", title)
		}
	})
}

func FuzzUsenetReleaseDetailParsing(f *testing.F) {
	f.Add("video_codec", "hevc")
	f.Add("audio_channels", "2 channels")
	f.Add("frame_rate", "23.976 fps")
	f.Add("duration", "1 h 52 min")
	f.Add("source", "webdl")
	f.Add("dynamic_range", "dolby_vision / hdr10plus")
	f.Add("", "")
	f.Add("unknown", "DANiSH.NORDiC.1080p")

	f.Fuzz(func(t *testing.T, field, value string) {
		first := releaseDetail(field, value)
		if first != releaseDetail(field, value) {
			t.Fatalf("releaseDetail is not deterministic for field=%q value=%q", field, value)
		}
		for _, known := range []string{"resolution", "source", "video_codec", "audio_codec", "audio_channels", "dynamic_range", "frame_rate", "duration"} {
			got := releaseDetail(known, value)
			if got != releaseDetail(known, value) {
				t.Fatalf("releaseDetail(%q, %q) is not deterministic", known, value)
			}
		}

		languages := languageNames([]string{value})
		if languages != languageNames([]string{value}) {
			t.Fatalf("languageNames is not deterministic for %q", value)
		}

		seconds := durationSeconds(value)
		if !equalFloatBits(seconds, durationSeconds(value)) {
			t.Fatalf("durationSeconds is not deterministic for %q", value)
		}

		resolved := qualityFromText(value)
		switch resolved {
		case "", "2160p", "1440p", "1080p", "720p", "576p", "480p":
		default:
			t.Fatalf("qualityFromText(%q)=%q", value, resolved)
		}
		if resolved != qualityFromText(value) {
			t.Fatalf("qualityFromText is not deterministic for %q", value)
		}

		if rank := titleAudioRank(value); rank < 0 || rank > 8 {
			t.Fatalf("titleAudioRank(%q)=%d out of range", value, rank)
		}
		if rank := titleSourceRank(value); rank < 0 || rank > 6 {
			t.Fatalf("titleSourceRank(%q)=%d out of range", value, rank)
		}
		if label := titleAudioLabel(value); label != titleAudioLabel(value) {
			t.Fatalf("titleAudioLabel is not deterministic for %q", value)
		}
		if label := titleChannelsLabel(value); label != titleChannelsLabel(value) {
			t.Fatalf("titleChannelsLabel is not deterministic for %q", value)
		}
		if rank := audioRankFromValue(value); rank < 0 {
			t.Fatalf("audioRankFromValue(%q)=%d is negative", value, rank)
		}
		if rank := sourceRankFromValue(value); rank < 0 {
			t.Fatalf("sourceRankFromValue(%q)=%d is negative", value, rank)
		}
		if score := channelsScore(value); score < 0 || score > 3 {
			t.Fatalf("channelsScore(%q)=%d out of range", value, score)
		}
	})
}
