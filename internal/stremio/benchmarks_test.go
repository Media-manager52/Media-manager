package stremio

import (
	"fmt"
	"net/http/httptest"
	"sort"
	"strconv"
	"testing"
)

var benchmarkSink int

var benchmarkGenres = [][]string{
	{"Action", "Adventure"},
	{"Comedy"},
	{"Crime", "Drama"},
	{"Drama"},
	{"Horror", "Thriller"},
	{"Science Fiction", "Action"},
	{"Sci-Fi & Fantasy"},
	{"Documentary"},
	{"Family", "Animation"},
	{"Romance", "Comedy"},
	{"Mystery", "Crime"},
	{"War", "Drama"},
	{"Western"},
}

func benchmarkSnapshotTitles(count int) *catalogSnapshot {
	items := make([]catalogSnapshotItem, count)
	languages := []string{"en", "da", "fr", "de"}
	for i := range items {
		rating := 5 + float64(i%50)/10
		year := 1960 + i%66
		items[i] = catalogSnapshotItem{
			TMDBID:      100000 + i,
			ID:          fmt.Sprintf("tt%07d", 1000000+i),
			Type:        "movie",
			Name:        fmt.Sprintf("Benchmark Film %d", i),
			Poster:      fmt.Sprintf("https://image.tmdb.org/t/p/w500/poster-%d.jpg", i),
			Background:  fmt.Sprintf("https://image.tmdb.org/t/p/w1280/backdrop-%d.jpg", i),
			ReleaseInfo: strconv.Itoa(year),
			IMDbRating:  &rating,
			Genres:      benchmarkGenres[i%len(benchmarkGenres)],
			Description: "En dansk filmbeskrivelse til katalogbenchmarken.",
			Language:    languages[i%len(languages)],
		}
	}
	return &catalogSnapshot{
		GeneratedAt: "2026-01-01T00:00:00Z",
		Source:      "benchmark",
		Catalogs:    map[string][]catalogSnapshotItem{"benchmark-movies": items},
	}
}

func BenchmarkSnapshotCatalogPage(b *testing.B) {
	snapshot := benchmarkSnapshotTitles(5000)
	a := &addon{}
	a.snapshot.Store(snapshot)
	request := httptest.NewRequest("GET", "/catalog/movie/benchmark-movies.json", nil)
	response := httptest.NewRecorder()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response.Body.Reset()
		a.snapshotCatalog(response, request, []string{"benchmark-movies"}, "movie", "", false)
		benchmarkSink = response.Body.Len()
	}
}

func benchmarkStreamList(count int) []streamEntry {
	resolutions := []string{"2160p", "1080p", "1080p", "720p", "576p"}
	sources := []string{"bluray_remux", "bluray", "webdl", "webrip", "hdtv"}
	sourceTags := []string{"BluRay.REMUX", "BluRay", "WEB-DL", "WEBRip", "HDTV"}
	videoCodecs := []string{"H.265", "H.264", "AV1"}
	audioCodecs := []string{"truehd_atmos", "dts_hd_ma", "eac3", "aac", "ac3"}
	audioTags := []string{"TrueHD.7.1.Atmos", "DTS-HD.MA.5.1", "EAC3.5.1", "AAC.2.0", "AC3.5.1"}
	danishTags := []string{"", "", "", ".DKDUB", ".NORDiC", ".DANiSH", ".DANSUB"}
	entries := make([]streamEntry, count)
	for i := range entries {
		res := resolutions[i%len(resolutions)]
		source := sources[i%len(sources)]
		title := fmt.Sprintf("Benchmark.Film.2024.%s.%s.%s.%s%s-GRP%d",
			res, sourceTags[i%len(sourceTags)], videoCodecs[i%len(videoCodecs)], audioTags[i%len(audioTags)], danishTags[i%len(danishTags)], i%12)
		facts := []releaseFact{
			{Name: "resolution", Values: []string{res}, State: "observed"},
			{Name: "source", Values: []string{source}, State: "observed"},
			{Name: "video_codec", Values: []string{"h265"}, State: "observed"},
			{Name: "audio_codec", Values: []string{audioCodecs[i%len(audioCodecs)]}, State: "observed"},
			{Name: "audio_channels", Values: []string{"5.1"}, State: "observed"},
			{Name: "size", Values: []string{strconv.Itoa(2_000_000_000 + i*50_000_000)}, State: "observed"},
		}
		switch i % 5 {
		case 0:
			facts = append(facts, releaseFact{Name: "subtitle_languages", Values: []string{"da", "en"}, State: "observed"})
		case 1:
			facts = append(facts, releaseFact{Name: "subtitle_languages", Values: []string{"en", "de"}, State: "observed"})
		case 2:
			facts = append(facts,
				releaseFact{Name: measuredFactName, Values: []string{"ffprobe"}, State: "observed"},
				releaseFact{Name: "audio_languages", Values: []string{"da", "en"}, State: "observed"},
				releaseFact{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"},
			)
		}
		if i%7 == 0 {
			facts = append(facts, releaseFact{Name: "dynamic_range", Values: []string{"dolby_vision_hdr10"}, State: "observed"})
		}
		entries[i] = streamEntry{
			release:  usenetRelease{ID: fmt.Sprintf("release-%04d", i), Title: title, Indexer: fmt.Sprintf("Indexer %d", i%5), Facts: facts},
			ready:    i%9 == 0,
			verified: i%6 == 0,
			size:     int64(2_000_000_000 + i*50_000_000),
		}
	}
	return entries
}

func BenchmarkSortStreamsDanish(b *testing.B) {
	base := benchmarkStreamList(200)
	buf := make([]streamEntry, len(base))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(buf, base)
		sort.SliceStable(buf, func(i, j int) bool {
			return entryLessKind(buf[i], buf[j], false, false, false)
		})
		benchmarkSink = len(buf[0].release.Title)
	}
}

func BenchmarkGenreFilterTitles(b *testing.B) {
	items := benchmarkSnapshotTitles(5000).Catalogs["benchmark-movies"]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		matched := 0
		for _, item := range items {
			if hasGenre(item.Genres, "Komedie") {
				matched++
			}
		}
		benchmarkSink = matched
	}
}
