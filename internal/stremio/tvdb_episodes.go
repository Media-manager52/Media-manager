package stremio

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var errNotOnTVDB = errors.New("not on TVDB")

// Episodes returns TVDB's aired-order episodes for an IMDb series ID. A
// series TVDB doesn't know returns no episodes and no error.
func (c *tvdbClient) Episodes(ctx context.Context, imdb string) ([]tvdbEpisode, error) {
	c.mu.Lock()
	cached, ok := c.cache[imdb]
	c.mu.Unlock()
	if ok && time.Now().Before(cached.until) && (cached.err != nil || time.Until(cached.until) > titleRefreshAhead) {
		return cached.episodes, cached.err
	}
	ctx, cancel := withBudget(ctx, metaFetchTimeout)
	defer cancel()
	episodes, err := c.fetchEpisodes(ctx, imdb)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, errNotOnTVDB) {
		episodes, err = nil, nil
	}
	ttl := metaCacheTTL
	if err != nil {
		ttl = metaErrorCacheTTL
	}
	c.mu.Lock()
	c.storeEpisodesLocked(imdb, tvdbEpisodesEntry{episodes: episodes, err: err, until: time.Now().Add(ttl)})
	c.mu.Unlock()
	return episodes, err
}

func (c *tvdbClient) storeEpisodesLocked(imdb string, entry tvdbEpisodesEntry) {
	if _, exists := c.cache[imdb]; !exists && len(c.cache) >= tvdbCacheCapacity {
		now := time.Now()
		for key, cached := range c.cache {
			if !now.Before(cached.until) {
				delete(c.cache, key)
			}
		}
		for len(c.cache) >= tvdbCacheCapacity {
			for key := range c.cache {
				delete(c.cache, key)
				break
			}
		}
	}
	c.cache[imdb] = entry
}

func (c *tvdbClient) fetchEpisodes(ctx context.Context, imdb string) ([]tvdbEpisode, error) {
	var search struct {
		Data []struct {
			Series *struct {
				ID int `json:"id"`
			} `json:"series"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/search/remoteid/"+url.PathEscape(imdb), &search); err != nil {
		return nil, err
	}
	seriesID := 0
	for _, hit := range search.Data {
		if hit.Series != nil && hit.Series.ID > 0 {
			seriesID = hit.Series.ID
			break
		}
	}
	if seriesID == 0 {
		return nil, errNotOnTVDB
	}
	episodes := []tvdbEpisode{}
	for page := 0; page < tvdbMaxPages; page++ {
		var envelope struct {
			Data struct {
				Episodes []struct {
					SeasonNumber int     `json:"seasonNumber"`
					Number       int     `json:"number"`
					Name         *string `json:"name"`
					Aired        *string `json:"aired"`
					Overview     *string `json:"overview"`
					Image        *string `json:"image"`
					Runtime      *int    `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		path := "/series/" + strconv.Itoa(seriesID) + "/episodes/official?page=" + strconv.Itoa(page)
		if err := c.get(ctx, path, &envelope); err != nil {
			return nil, err
		}
		for _, raw := range envelope.Data.Episodes {
			episode := tvdbEpisode{Season: raw.SeasonNumber, Number: raw.Number}
			if raw.Name != nil {
				episode.Name = strings.TrimSpace(*raw.Name)
			}
			if raw.Aired != nil {
				episode.Aired = strings.TrimSpace(*raw.Aired)
			}
			if raw.Overview != nil {
				episode.Overview = strings.TrimSpace(*raw.Overview)
			}
			if raw.Image != nil {
				episode.Image = strings.TrimSpace(*raw.Image)
			}
			if raw.Runtime != nil {
				episode.Runtime = *raw.Runtime
			}
			episodes = append(episodes, episode)
		}
		if envelope.Links.Next == nil || *envelope.Links.Next == "" {
			break
		}
	}
	return episodes, nil
}
