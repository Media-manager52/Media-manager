package newznab

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

// BrowseSearch performs a viewer-facing search that may wait for its next
// permitted pacing slot instead of deferring behind background recovery work.
func (client *Client) BrowseSearch(ctx context.Context, request SearchRequest) ([]releases.Observation, error) {
	return client.search(ctx, indexers.WorkloadBrowse, request, nil)
}

func (client *Client) CommissionSearch(ctx context.Context, request SearchRequest) ([]releases.Observation, error) {
	return client.search(ctx, indexers.WorkloadCommissioning, request, nil)
}

// SearchPage is one page of a search answer. Total is the provider's stated
// result count for the whole search, or 0 when the provider states none.
type SearchPage struct {
	Observations []releases.Observation
	Total        int
	// Offset is the starting offset the provider stated in newznab:response,
	// when OffsetStated is true. Providers that omit it leave Offset at zero.
	Offset       int
	OffsetStated bool
}

// SearchPage is Search that also returns the provider's stated total.
func (client *Client) SearchPage(ctx context.Context, request SearchRequest) (SearchPage, error) {
	return client.searchPage(ctx, indexers.WorkloadInteractive, request, nil)
}

// BackgroundSearchPageGuarded is BackgroundSearchGuarded that also returns the
// provider's stated total.
func (client *Client) BackgroundSearchPageGuarded(ctx context.Context, request SearchRequest, guard func(context.Context) error) (SearchPage, error) {
	return client.searchPage(ctx, indexers.WorkloadBackground, request, guard)
}

// FeedPage reads one page of an indexer's newest uploads. It is an ordinary
// paced search request without a search term, charged to the query allowance,
// and it waits for the indexer's next pacing slot instead of deferring.
func (client *Client) FeedPage(ctx context.Context, request SearchRequest) (SearchPage, error) {
	return client.searchPage(ctx, indexers.WorkloadFeed, request, nil)
}

func (client *Client) search(ctx context.Context, workload indexers.Workload, request SearchRequest, guard func(context.Context) error) ([]releases.Observation, error) {
	page, err := client.searchPage(ctx, workload, request, guard)
	return page.Observations, err
}

func (client *Client) searchPage(ctx context.Context, workload indexers.Workload, request SearchRequest, guard func(context.Context) error) (SearchPage, error) {
	mode := strings.TrimSpace(request.Mode)
	if mode == "" {
		mode = "search"
	}
	params := []Param{{Name: "t", Value: mode}}
	params = append(params, request.Params...)
	if len(request.Categories) > 0 {
		values := make([]string, 0, len(request.Categories))
		for _, category := range request.Categories {
			values = append(values, strconv.Itoa(category))
		}
		params = append(params, Param{Name: "cat", Value: strings.Join(values, ",")})
	}
	if request.Limit > 0 {
		params = append(params, Param{Name: "limit", Value: strconv.Itoa(request.Limit)})
	}
	if request.Offset > 0 {
		params = append(params, Param{Name: "offset", Value: strconv.Itoa(request.Offset)})
	}
	if request.Extended {
		params = append(params, Param{Name: "extended", Value: "1"})
	}
	var page SearchPage
	_, err := client.requestGuarded(ctx, workload, params, client.bodyLimit, guard, false, func(body []byte) (indexers.Outcome, error) {
		parsed, total, offset, offsetStated, parseErr := ParseSearchPageResponse(body, client.config.IndexerID, mode, time.Now().UTC())
		if parseErr != nil {
			return validationFailureOutcome(parseErr), parseErr
		}
		page = SearchPage{Observations: sanitizeObservationsWithCredential(parsed, client.config.APIKey), Total: total, Offset: offset, OffsetStated: offsetStated}
		if len(parsed) == 0 {
			return indexers.OutcomeNoResults, nil
		}
		return indexers.OutcomeSuccess, nil
	})
	return page, err
}

func (client *Client) Caps(ctx context.Context) (CapsSnapshot, error) {
	var snapshot CapsSnapshot
	_, err := client.request(ctx, indexers.WorkloadCommissioning, []Param{{Name: "t", Value: "caps"}}, client.bodyLimit, func(body []byte) (indexers.Outcome, error) {
		parsed, parseErr := ParseCaps(body, time.Now().UTC())
		if parseErr != nil {
			return validationFailureOutcome(parseErr), parseErr
		}
		snapshot = parsed
		return indexers.OutcomeSuccess, nil
	})
	return snapshot, err
}

func sanitizeObservationsWithCredential(observations []releases.Observation, credential string) []releases.Observation {
	result := make([]releases.Observation, len(observations))
	for index, observation := range observations {
		result[index] = SanitizeObservationWithCredential(observation, credential)
	}
	return result
}
