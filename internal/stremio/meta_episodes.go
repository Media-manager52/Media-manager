package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// addMissingEpisodes appends TVDB episodes that Cinemeta's list lacks and
// returns how many it added. It is deliberately conservative, because IMDb
// and TVDB sometimes number a show differently (seasons by year, cartoon
// segments counted as episodes, talk shows with partial lists), and a wrong
// guess shows the same episode twice or a fake one:
//   - TVDB must have most of Cinemeta's episodes under the same numbers, aired
//     on the same days (within dateSlack);
//   - it only extends the list past its end, in time as well as in number:
//     later episodes of a season Cinemeta has (that season's shared episodes
//     must agree on dates too) and seasons after Cinemeta's last one, aired no
//     earlier than Cinemeta's last episode;
//   - no specials (season 0), no episodes without an air date or more than a
//     year ahead.
func addMissingEpisodes(meta map[string]any, imdb string, episodes []tvdbEpisode, now time.Time) int {
	const dateSlack = 3 * 24 * time.Hour
	videos, _ := meta["videos"].([]any)
	type key = [2]int
	cinemetaDate := map[key]time.Time{}
	have := map[key]bool{}
	lastEpisode := map[int]int{}
	lastSeasonDate := map[int]time.Time{}
	var lastDate time.Time
	lastSeason := 0
	for _, raw := range videos {
		video, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		season, okSeason := jsonInt(video["season"])
		episode, okEpisode := jsonInt(video["episode"])
		if !okSeason || !okEpisode || season <= 0 {
			continue
		}
		k := key{season, episode}
		have[k] = true
		lastEpisode[season] = max(lastEpisode[season], episode)
		lastSeason = max(lastSeason, season)
		if released, _ := video["released"].(string); len(released) >= 10 {
			if day, err := time.Parse("2006-01-02", released[:10]); err == nil {
				cinemetaDate[k] = day
				if day.After(lastSeasonDate[season]) {
					lastSeasonDate[season] = day
				}
				if day.After(lastDate) {
					lastDate = day
				}
			}
		}
	}
	// A meta without dated, numbered episodes is not one this can check.
	if lastSeason == 0 || lastDate.IsZero() {
		return 0
	}
	tvdbDate := map[key]time.Time{}
	for _, episode := range episodes {
		if day, err := time.Parse("2006-01-02", episode.Aired); err == nil {
			tvdbDate[key{episode.Season, episode.Number}] = day
		}
	}
	// Per season (and overall): episodes both sources date, and how many of
	// those agree.
	compared, agreed := map[int]int{}, map[int]int{}
	numbered := 0
	for k := range have {
		day, onTVDB := tvdbDate[k]
		if onTVDB {
			numbered++
		}
		ours, dated := cinemetaDate[k]
		if !onTVDB || !dated {
			continue
		}
		compared[k[0]]++
		diff := day.Sub(ours)
		if diff < 0 {
			diff = -diff
		}
		if diff <= dateSlack {
			agreed[k[0]]++
		}
	}
	totalCompared, totalAgreed := 0, 0
	for season, count := range compared {
		totalCompared += count
		totalAgreed += agreed[season]
	}
	if numbered*10 < len(have)*8 || totalCompared == 0 || totalAgreed*10 < totalCompared*8 {
		return 0
	}
	seasonAgrees := func(season int) bool {
		return compared[season] > 0 && agreed[season]*10 >= compared[season]*8
	}
	horizon := now.AddDate(1, 0, 0)
	additions := []map[string]any{}
	for _, episode := range episodes {
		k := key{episode.Season, episode.Number}
		if episode.Season <= 0 || episode.Number <= 0 || have[k] {
			continue
		}
		aired, err := time.Parse("2006-01-02", episode.Aired)
		if err != nil || aired.After(horizon) {
			continue
		}
		known, seasonKnown := lastEpisode[episode.Season]
		switch {
		case seasonKnown && episode.Number > known && seasonAgrees(episode.Season) && !aired.Before(lastSeasonDate[episode.Season]):
		case !seasonKnown && episode.Season > lastSeason && !aired.Before(lastDate):
		default:
			continue
		}
		have[k] = true
		video := map[string]any{
			"id":       fmt.Sprintf("%s:%d:%d", imdb, episode.Season, episode.Number),
			"season":   episode.Season,
			"episode":  episode.Number,
			"number":   episode.Number,
			"released": aired.UTC().Format("2006-01-02T15:04:05.000Z"),
		}
		name := episode.Name
		if name == "" || strings.EqualFold(name, "TBA") {
			name = fmt.Sprintf("Afsnit %d", episode.Number)
		}
		video["name"], video["title"] = name, name
		if episode.Overview != "" && !strings.EqualFold(episode.Overview, "TBA") {
			video["overview"], video["description"] = episode.Overview, episode.Overview
		}
		if episode.Image != "" {
			video["thumbnail"] = episode.Image
		}
		if episode.Runtime > 0 {
			video["runtime"] = strconv.Itoa(episode.Runtime) + " min"
		}
		additions = append(additions, video)
	}
	if len(additions) == 0 {
		return 0
	}
	for _, video := range additions {
		videos = append(videos, video)
	}
	sort.SliceStable(videos, func(i, j int) bool {
		left, _ := videos[i].(map[string]any)
		right, _ := videos[j].(map[string]any)
		ls, _ := jsonInt(left["season"])
		rs, _ := jsonInt(right["season"])
		if ls != rs {
			return ls < rs
		}
		le, _ := jsonInt(left["episode"])
		re, _ := jsonInt(right["episode"])
		return le < re
	})
	meta["videos"] = videos
	return len(additions)
}

func jsonInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		return int(number), number == float64(int(number))
	case int:
		return number, true
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	}
	return 0, false
}

// wrestlingTitle matches the shows Media Manager searches by air date; keep it
// in step with Media Manager's sportsEventTitle.
var wrestlingTitle = regexp.MustCompile(`(?i)^(WWE|AEW|NXT|TNA|ROH|NJPW|UFC|Bellator|PFL)\b`)

// episodeAiredAt returns the title page's name and one episode's broadcast
// time for a wrestling show, or "" when the show is not one or the time is
// unknown. known says the search title already names a wrestling show; else
// only a cached title page is read, so ordinary series cost no extra request.
func (a *addon) episodeAiredAt(ctx context.Context, t target, known bool) (string, string) {
	var body []byte
	var err error
	if known {
		body, err = a.contentMeta(ctx, "series", t.IMDb)
	} else if cached, ok := a.metaCache.get("series:" + t.IMDb); ok {
		body = cached
	} else {
		return "", ""
	}
	if err != nil {
		return "", ""
	}
	var page struct {
		Meta struct {
			Name   string `json:"name"`
			Videos []struct {
				Season   int    `json:"season"`
				Episode  int    `json:"episode"`
				Released string `json:"released"`
			} `json:"videos"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &page) != nil || (!known && !wrestlingTitle.MatchString(strings.TrimSpace(page.Meta.Name))) {
		return "", ""
	}
	for _, video := range page.Meta.Videos {
		if video.Season == t.Season && video.Episode == t.Episode {
			if _, err := time.Parse(time.RFC3339, video.Released); err == nil {
				return page.Meta.Name, video.Released
			}
		}
	}
	return "", ""
}
