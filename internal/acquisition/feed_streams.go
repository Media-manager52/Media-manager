package acquisition

import (
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
)

// maxFeedCategoryIDs bounds an owner-selected category list sent to a feed.
const maxFeedCategoryIDs = 128

// feedRequestCategories are the categories whose newest uploads are read:
// the indexer's own search categories, else the movie and series categories
// the owner selected for it, else the standard movie and TV roots.
func feedRequestCategories(config indexerConfig) []int {
	if len(config.Categories) > 0 {
		return config.Categories
	}
	if len(config.MovieCategoryIDs) > 0 && len(config.SeriesCategoryIDs) > 0 && !config.CategorySelectionReviewRequired {
		selected := append(append([]int{}, config.MovieCategoryIDs...), config.SeriesCategoryIDs...)
		if len(selected) <= maxFeedCategoryIDs {
			return selected
		}
	}
	return feedCategories
}

// FeedStreamDecision says, by an indexer's API address, which requests its
// newest uploads are read with; nil means the one ordinary request.
type FeedStreamDecision func(baseURL string) []newznab.FeedStream

// SingleFeedRequest reads every indexer with the one ordinary request.
func SingleFeedRequest(string) []newznab.FeedStream { return nil }

// feedStream is one request an indexer's newest uploads are read with. The
// ordinary single request has no name.
type feedStream struct {
	Name       string
	Mode       string
	Categories []int
}

// feedStreamsFor returns the requests one indexer's newest uploads are read
// with: the ordinary single search request, or one movie and one series
// request where the indexer's answers to those carry more (see
// newznab.FeedStreams).
func feedStreamsFor(config indexerConfig, decide FeedStreamDecision) []feedStream {
	if decide == nil {
		decide = newznab.FeedStreams
	}
	split := decide(config.BaseURL)
	if len(split) == 0 {
		return []feedStream{{Mode: "search", Categories: feedRequestCategories(config)}}
	}
	streams := make([]feedStream, 0, len(split))
	for _, stream := range split {
		streams = append(streams, feedStream{Name: stream.Name, Mode: stream.Mode, Categories: feedStreamCategories(config, stream)})
	}
	return streams
}

// feedStreamCategories are the categories of one movie or series request: the
// indexer's own search categories under the stream's root, else the
// categories the owner selected for that kind, else the root itself.
func feedStreamCategories(config indexerConfig, stream newznab.FeedStream) []int {
	var own []int
	for _, category := range config.Categories {
		if category >= stream.RootCategory && category < stream.RootCategory+1000 {
			own = append(own, category)
		}
	}
	if len(own) > 0 {
		return own
	}
	selected := config.SeriesCategoryIDs
	if stream.Name == newznab.FeedStreamMovie {
		selected = config.MovieCategoryIDs
	}
	if len(config.MovieCategoryIDs) > 0 && len(config.SeriesCategoryIDs) > 0 && !config.CategorySelectionReviewRequired && len(selected) <= maxFeedCategoryIDs {
		return append([]int{}, selected...)
	}
	return []int{stream.RootCategory}
}

func feedSeenKey(indexerID uuid.UUID, stream string) string {
	return indexerID.String() + "/" + stream
}

func (watcher *FeedWatcher) seenFor(indexerID uuid.UUID, stream string) *feedSeen {
	key := feedSeenKey(indexerID, stream)
	if watcher.seen == nil {
		watcher.seen = map[string]*feedSeen{}
	}
	if watcher.seen[key] == nil {
		watcher.seen[key] = &feedSeen{known: map[string]bool{}}
	}
	return watcher.seen[key]
}
