package stremio

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const maxDanishSeasons = 25

// DanishEpisodes fetches Danish episode titles, overviews and HD still images
// for the requested seasons of a TMDB series, bounded and cached per season.
// The result is incomplete if a requested season lookup failed.
func (r *tmdbResolver) DanishEpisodes(ctx context.Context, tmdbID int, seasons []int) (map[seasonEpisodeKey]tmdbDanishEpisode, bool) {
	if r == nil || tmdbID <= 0 || len(seasons) == 0 {
		return nil, true
	}
	unique := make([]int, 0, len(seasons))
	seen := map[int]bool{}
	for _, s := range seasons {
		if s < 1 || s > 100 || seen[s] {
			continue
		}
		seen[s] = true
		unique = append(unique, s)
	}
	if len(unique) == 0 || len(unique) > maxDanishSeasons {
		return nil, true
	}
	out := map[seasonEpisodeKey]tmdbDanishEpisode{}
	var missing []int
	now := time.Now()
	r.mu.Lock()
	for _, s := range unique {
		key := fmt.Sprintf("da-season:%d:%d", tmdbID, s)
		if cached, ok := r.cache[key]; ok && now.Before(cached.until) {
			for k, ep := range cached.episodes {
				out[k] = ep
			}
			continue
		}
		missing = append(missing, s)
	}
	r.mu.Unlock()
	if len(missing) == 0 {
		return out, true
	}

	type seasonResult struct {
		season int
		eps    map[seasonEpisodeKey]tmdbDanishEpisode
		ok     bool
	}
	results := make([]seasonResult, len(missing))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(4, len(missing)) {
		workers.Go(func() {
			for i := range jobs {
				s := missing[i]
				var data struct {
					Episodes []struct {
						Number   int    `json:"episode_number"`
						Name     string `json:"name"`
						Overview string `json:"overview"`
						Still    string `json:"still_path"`
					} `json:"episodes"`
				}
				if err := r.getJSON(ctx, fmt.Sprintf("/tv/%d/season/%d?language=da-DK", tmdbID, s), &data); err != nil {
					continue
				}
				eps := make(map[seasonEpisodeKey]tmdbDanishEpisode, len(data.Episodes))
				for _, ep := range data.Episodes {
					if ep.Number < 1 || ep.Number > 9999 {
						continue
					}
					item := tmdbDanishEpisode{
						Name:     strings.TrimSpace(ep.Name),
						Overview: strings.TrimSpace(ep.Overview),
					}
					if strings.HasPrefix(ep.Still, "/") {
						item.Still = "https://image.tmdb.org/t/p/w780" + ep.Still
					}
					eps[seasonEpisodeKey{season: s, episode: ep.Number}] = item
				}
				results[i] = seasonResult{season: s, eps: eps, ok: true}
			}
		})
	}
	for i := range missing {
		jobs <- i
	}
	close(jobs)
	workers.Wait()

	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	complete := true
	for _, res := range results {
		if !res.ok {
			complete = false
			continue
		}
		key := fmt.Sprintf("da-season:%d:%d", tmdbID, res.season)
		r.cache[key] = tmdbCacheEntry{episodes: res.eps, until: time.Now().Add(24 * time.Hour)}
		for k, ep := range res.eps {
			out[k] = ep
		}
	}
	r.mu.Unlock()
	return out, complete
}

func (r *tmdbResolver) cacheDanish(key string, overlay tmdbDanishMeta, ttl time.Duration) {
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	r.cache[key] = tmdbCacheEntry{danish: overlay, until: time.Now().Add(ttl)}
	r.mu.Unlock()
}
