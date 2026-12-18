package newznab

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

// AdvertisedNFOFunction returns the NFO function an observation's provider
// advertised in its "info" attribute ("getnfo", or DrunkenSlug's "info") with
// the release identifier, when the link belongs to the configured endpoint
// and names this exact release. Only the function name is taken from the
// link: the request itself is built against the configured endpoint, so the
// API key never follows a provider-supplied URL.
func AdvertisedNFOFunction(o releases.Observation, configuredBaseURL string) (function string, raw bool, ok bool) {
	if !supportsAdvertisedNFO(configuredBaseURL) {
		return "", false, false
	}
	native, err := RetrievalID(o.NativeGUID, configuredBaseURL)
	if err != nil {
		return "", false, false
	}
	base, err := url.Parse(strings.TrimSpace(configuredBaseURL))
	if err != nil || base.Host == "" {
		return "", false, false
	}
	for _, field := range o.Fields {
		if !strings.EqualFold(strings.TrimSpace(field.Name), "info") {
			continue
		}
		link, err := url.Parse(strings.TrimSpace(field.Value))
		if err != nil || !strings.EqualFold(link.Scheme, base.Scheme) || !strings.EqualFold(link.Host, base.Host) || strings.TrimSuffix(link.Path, "/") != strings.TrimSuffix(base.Path, "/") {
			continue
		}
		query := link.Query()
		function := strings.ToLower(query.Get("t"))
		if (function != "getnfo" && function != "info") || query.Get("id") != native {
			continue
		}
		return function, function == "getnfo", true
	}
	return "", false, false
}

// ErrNFOUnavailable means the provider has no NFO for the release.
var ErrNFOUnavailable = errors.New("provider has no NFO for this release")

// InspectAdvertisedNFO retrieves the NFO the provider advertised for an
// observation: the function its "info" link names, else getnfo for nfo=1. It
// is optional evidence: "no such item" and "no such function" answers are
// recorded as no results, never as a provider failure that could back the
// indexer off.
func (c *Client) InspectAdvertisedNFO(ctx context.Context, o releases.Observation) ([]byte, error) {
	if !supportsAdvertisedNFO(c.config.BaseURL) {
		return nil, ErrNFOUnavailable
	}
	native, err := RetrievalID(o.NativeGUID, c.config.BaseURL)
	if err != nil {
		return nil, ErrNFOUnavailable
	}
	function, raw, ok := AdvertisedNFOFunction(o, c.config.BaseURL)
	if !ok {
		if !advertisesNFOFlag(o) && !servesUnadvertisedNFO(c.config.BaseURL) {
			return nil, ErrNFOUnavailable
		}
		// Newznab's nfo=1 attribute without a link, or a provider whose
		// search answers omit the link: the standard function.
		function, raw = "getnfo", true
	}
	params := []Param{{Name: "t", Value: function}, {Name: "id", Value: native}}
	if raw {
		params = append(params, Param{Name: "raw", Value: "1"})
	}
	unavailable := false
	body, err := c.request(ctx, indexers.WorkloadInteractive, params, 1<<20, nfoResponseValidator(&unavailable))
	if err != nil {
		return nil, err
	}
	if unavailable {
		return nil, ErrNFOUnavailable
	}
	return body, nil
}

// AdvertisesNFO reports whether the provider offered an NFO for this release.
func (c *Client) AdvertisesNFO(o releases.Observation) bool {
	if !supportsAdvertisedNFO(c.config.BaseURL) {
		return false
	}
	_, _, ok := AdvertisedNFOFunction(o, c.config.BaseURL)
	return ok || advertisesNFOFlag(o) || servesUnadvertisedNFO(c.config.BaseURL)
}

// FetchesNFOInBackground reports whether this provider's NFO is worth fetching
// for streaming cards even when detail enrichment is off: its search answers
// carry no media attributes, but its getnfo answers list audio and subtitle
// languages. The fetch must not delay the provider's search answer.
func (c *Client) FetchesNFOInBackground() bool {
	// Providers whose search answers omit media attributes but whose NFO
	// carries them. Fetching in the background keeps the first stream list
	// fast; later opens use the cached facts. Measure-bound exact endpoints.
	return servesUnadvertisedNFO(c.config.BaseURL) ||
		exactNewznabAPIEndpoint(c.config.BaseURL, "api.althub.co.za") ||
		exactNewznabAPIEndpoint(c.config.BaseURL, "ninjacentral.co.za") ||
		exactNewznabAPIEndpoint(c.config.BaseURL, "drunkenslug.com")
}
