package stremio

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

// premeasureContinueWindow is how recently a viewer must have watched a
// series for its next episode to be prepared before the generic rows.
const premeasureContinueWindow = 14 * 24 * time.Hour

type premeasureContinuation struct {
	Item        catalogSnapshotItem
	Season      int
	Episode     int
	LastWatched time.Time
}

// premeasureContinueWatching returns the next episode of each series watched
// in this profile in the last 14 days, most recently watched first. A series
// counts once: the furthest episode reached in that period wins, so a family
// that watches together is prepared from where they got to, not from the
// latest rewatch. A child's profile still only prepares titles in its own
// snapshot; the main profile may prepare a series no longer in its catalog.
func (a *addon) premeasureContinueWatching(snapshot *catalogSnapshot) []premeasureContinuation {
	if a.playback == nil || snapshot == nil {
		return nil
	}
	live, history := a.playback.snapshot()
	now := time.Now()
	cutoff := now.Add(-premeasureContinueWindow)
	type progress struct {
		season, episode int
		lastWatched     time.Time
		title           string
	}
	reached := map[string]progress{}
	for _, session := range append(append([]PlaybackSession(nil), live...), history...) {
		if session.FailureCode != "" || session.Kind != "series" || session.IMDb == "" || session.Season < 1 || session.Episode < 1 {
			continue
		}
		if sessionProfile(session) != a.profileID() {
			continue
		}
		seen := session.LastActivity
		if session.StartedAt.After(seen) {
			seen = session.StartedAt
		}
		if session.EndedAt != nil && session.EndedAt.After(seen) {
			seen = *session.EndedAt
		}
		if seen.Before(cutoff) || seen.After(now.Add(5*time.Minute)) {
			continue
		}
		previous, ok := reached[session.IMDb]
		if !ok || session.Season > previous.season || session.Season == previous.season && session.Episode > previous.episode ||
			session.Season == previous.season && session.Episode == previous.episode && seen.After(previous.lastWatched) {
			reached[session.IMDb] = progress{season: session.Season, episode: session.Episode, lastWatched: seen, title: session.Title}
		}
	}
	out := make([]premeasureContinuation, 0, len(reached))
	for imdb, progress := range reached {
		item, ok := snapshot.Lookup(imdb)
		if !ok {
			if a.cfg.KidsMode {
				continue
			}
			item = catalogSnapshotItem{ID: imdb, Type: "series", Name: progress.title}
		}
		if item.Type != "series" || !a.kidsAllowed(target{Kind: "series", IMDb: imdb}) {
			continue
		}
		nextSeason, nextEpisode := progress.season, progress.episode+1
		if body, cached := a.metaCache.get("series:" + imdb); cached {
			if season, episode, found, currentKnown := nextEpisodeInCachedPage(body, progress.season, progress.episode, now); found {
				nextSeason, nextEpisode = season, episode
			} else if currentKnown {
				// The cached series page is complete enough to know its
				// current episode: no next episode has aired yet.
				continue
			}
		}
		out = append(out, premeasureContinuation{
			Item: item, Season: nextSeason, Episode: nextEpisode, LastWatched: progress.lastWatched,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastWatched.Equal(out[j].LastWatched) {
			return out[i].LastWatched.After(out[j].LastWatched)
		}
		return out[i].Item.ID < out[j].Item.ID
	})
	return out
}

// continuePagesBudget bounds how long a run waits for series pages.
const continuePagesBudget = 2 * time.Minute

// loadContinuePages fetches the title page of each series being watched, so
// premeasureContinueWatching knows its next episode. Pages are cached for
// hours, not days: at night the cache is usually cold, and counting one up from
// the last episode asked for an episode that does not exist after every season
// finale.
func (a *addon) loadContinuePages(ctx context.Context) {
	snapshot := a.currentSnapshot()
	if snapshot == nil || a.cinemeta.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, continuePagesBudget)
	defer cancel()
	for _, next := range a.premeasureContinueWatching(snapshot) {
		if ctx.Err() != nil {
			return
		}
		if _, err := a.contentMeta(ctx, "series", next.Item.ID); err != nil {
			logf("premeasure: no episode list for %s: %v", next.Item.ID, err)
		}
	}
}

// nextEpisodeInCachedPage reads only the title cache, never the network: a
// viewer who just opened a series normally has its full episode list there.
// currentKnown tells the caller whether the watched episode was in the list;
// without it an old or partial page must not hide a valid next episode.
func nextEpisodeInCachedPage(body []byte, currentSeason, currentEpisode int, now time.Time) (season, episode int, found, currentKnown bool) {
	var page struct {
		Meta struct {
			Videos []struct {
				Season   int    `json:"season"`
				Episode  int    `json:"episode"`
				Released string `json:"released"`
			} `json:"videos"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &page) != nil {
		return 0, 0, false, false
	}
	videos := page.Meta.Videos
	sort.Slice(videos, func(i, j int) bool {
		if videos[i].Season != videos[j].Season {
			return videos[i].Season < videos[j].Season
		}
		return videos[i].Episode < videos[j].Episode
	})
	for _, video := range videos {
		if video.Season < 1 || video.Season < currentSeason || video.Season == currentSeason && video.Episode <= currentEpisode {
			if video.Season == currentSeason && video.Episode == currentEpisode {
				currentKnown = true
			}
			continue
		}
		if currentKnown {
			released, err := time.Parse(time.RFC3339, video.Released)
			if err != nil || released.After(now) {
				return 0, 0, false, true
			}
			return video.Season, video.Episode, true, true
		}
	}
	return 0, 0, false, currentKnown
}

func sessionProfile(session PlaybackSession) string {
	if session.Profile == "kids" {
		return "kids"
	}
	return "main"
}
