package stremio

import "testing"

func TestSeveralEpisodes(t *testing.T) {
	for title, want := range map[string]bool{
		"Show.S09E01E02.1080p": true, "Show.S02E32E33E34.720p": true, "Show.S03E25E23.720p": true,
		"Show.S10E17-E18.1080p": true, "Show.S01E01-S01E02.1080p": true, "Show.S01E11+E12.1080p": true,
		"Show.S03E26.E27.720p": true, "Show.S01E01-13.GERMAN.1080p": true, "Show.S04E19-20.Title.1080p": true,
		"Show.S01E01-02-03.1080p": true, "Show.S01E01-13": true, "Show.S01E01-08.DRTV.1080p.WEB-DL": true,
		"Show.S01E01.1080p": false, "Show.S01.1080p": false, "24.2001-S01E01-12-00.A.M.1080p": false,
		"Show.S17E01-100.Years.1080p": false, "Show.s05e20.e603.1080p": false, "Show.S01E05-1080p": false,
		"Show.2019-S03E04-037-Tonight": false, "Show.S01E05.Emma.1080p": false, "Show-S04E04-30.Days.1080p": false,
	} {
		if got := severalEpisodes(title); got != want {
			t.Errorf("severalEpisodes(%s) = %v", title, got)
		}
	}
}
