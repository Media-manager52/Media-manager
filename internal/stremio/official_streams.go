package stremio

// These six interviews match the guests in LOL! Network's season 2 playlist
// and TMDB 129458. IMDb puts Metta last, shifting the other five one slot.
// https://www.youtube.com/playlist?list=PLEA9mf3ZJGFw9ByZcIWlHs5w8Xm8KsNWv
// https://www.imdb.com/title/tt7350428/episodes/?season=2
var coldAsBallsSeason2 = [...]struct{ guest, videoID string }{
	{"Metta World Peace", "tmf7_uczXR8"},
	{"Lamar Odom", "J2OUmUkBJeA"},
	{"Johnny Manziel", "fJbioTBP2fU"},
	{"Skip Bayless", "XDRMeD1DlFE"},
	{"Isaiah Thomas", "f13GLFsv7DM"},
	{"Odell Beckham Jr.", "gzWCaYxIo6U"},
}

func officialStreams(t target, explicitTMDB bool) []map[string]any {
	if t.Kind != "series" || t.IMDb != "tt7350428" || t.Season != 2 || t.Episode < 1 || t.Episode > len(coldAsBallsSeason2) {
		return nil
	}
	indices := []int{t.Episode - 1}
	if !explicitTMDB {
		// Some clients display TMDB titles while sending an IMDb stream ID.
		// The guest names let viewers choose the interview shown on their TV.
		indices = append(indices, t.Episode%len(coldAsBallsSeason2))
	}
	streams := make([]map[string]any, 0, 2*len(indices))
	for _, index := range indices {
		episode := coldAsBallsSeason2[index]
		title := "Kevin Hart med " + episode.guest + " · LOL! Network"
		streams = append(streams,
			map[string]any{"name": episode.guest + " · YouTube", "title": title, "ytId": episode.videoID},
			map[string]any{"name": episode.guest + " · Åbn i YouTube", "title": title, "externalUrl": "https://www.youtube.com/watch?v=" + episode.videoID},
		)
	}
	return streams
}
