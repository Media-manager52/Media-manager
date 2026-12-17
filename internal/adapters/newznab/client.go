package newznab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

const (
	defaultResponseLimit = int64(16 << 20)
	defaultNZBLimit      = int64(128 << 20)
	maxRedirects         = 2
	maxRedirectAddresses = 16
	redirectDrainLimit   = int64(8 << 10)
	maxNZBFiles          = 10_000
	maxNZBSegments       = 1_000_000
	maxNZBMessageIDBytes = 1_024
)

type Param struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SearchRequest struct {
	Mode       string  `json:"mode"`
	Params     []Param `json:"params"`
	Categories []int   `json:"categories,omitempty"`
	Limit      int     `json:"limit,omitempty"`
	Offset     int     `json:"offset,omitempty"`
	Extended   bool    `json:"extended"`
}

type NZBPackage struct {
	Body     []byte
	Identity [sha256.Size]byte
}

type Config struct {
	IndexerID string
	BaseURL   string
	APIKey    string
	AllowHTTP bool
	Timeout   time.Duration
}

type Client struct {
	config                   Config
	base                     *url.URL
	http                     *http.Client
	transport                http.RoundTripper
	scheduler                *indexers.Scheduler
	bodyLimit                int64
	nzbLimit                 int64
	resolveRedirectAddresses func(context.Context, string) ([]netip.Addr, error)
	dialPinnedAddress        func(context.Context, string, string) (net.Conn, error)
}

type HTTPError struct {
	StatusCode int
	RetryAfter string
}

func (err HTTPError) Error() string { return fmt.Sprintf("newznab returned HTTP %d", err.StatusCode) }
func (err HTTPError) SafeCode() string {
	if err.StatusCode < 100 || err.StatusCode > 599 {
		return "newznab_http_error"
	}
	return fmt.Sprintf("newznab_http_%d", err.StatusCode)
}

type safeError struct {
	code  string
	cause error
}

func (err safeError) Error() string    { return err.cause.Error() }
func (err safeError) Unwrap() error    { return err.cause }
func (err safeError) SafeCode() string { return err.code }

func classified(code string, cause error) error {
	return safeError{code: code, cause: cause}
}

var (
	ErrInvalidEndpoint   = errors.New("invalid Newznab endpoint")
	ErrResponseTooLarge  = errors.New("Newznab response exceeds the configured limit")
	ErrInvalidNZB        = errors.New("downloaded document is not NZB XML")
	ErrSchedulerRequired = errors.New("indexer scheduler is required")
	ErrCrossHostRedirect = errors.New("cross-host redirect rejected")
	ErrTLSDowngrade      = errors.New("TLS downgrade rejected")
	ErrTooManyRedirects  = errors.New("too many redirects")
	ErrUnsafeRedirect    = errors.New("unsafe redirect target rejected")
	ErrRedirectURLPolicy = errors.New("redirect URL policy rejected")
	ErrRedirectDNS       = errors.New("redirect DNS resolution rejected")
	ErrRedirectAddress   = errors.New("redirect DNS address rejected")
	ErrRedirectTransport = errors.New("redirect pinned transport rejected")
)

func unsafeRedirect(reason error) error {
	return errors.Join(ErrUnsafeRedirect, reason)
}

type responseValidator func([]byte) (indexers.Outcome, error)

func New(config Config, scheduler *indexers.Scheduler, transport http.RoundTripper) (*Client, error) {
	if scheduler == nil {
		return nil, ErrSchedulerRequired
	}
	if strings.TrimSpace(config.IndexerID) == "" {
		return nil, indexers.ErrIndexerIDRequired
	}
	parsed, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || (parsed.Scheme != "https" && !(config.AllowHTTP && parsed.Scheme == "http")) {
		return nil, ErrInvalidEndpoint
	}
	if _, err := exactOrigin(parsed); err != nil {
		return nil, ErrInvalidEndpoint
	}
	if config.Timeout <= 0 {
		config.Timeout = 30 * time.Second
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	client := &Client{
		config:                   config,
		base:                     parsed,
		transport:                transport,
		scheduler:                scheduler,
		bodyLimit:                defaultResponseLimit,
		nzbLimit:                 defaultNZBLimit,
		resolveRedirectAddresses: lookupRedirectAddresses,
		dialPinnedAddress:        defaultPinnedDialer(config.Timeout),
	}
	client.http = &http.Client{Transport: transport, CheckRedirect: rejectAutomaticRedirect}
	return client, nil
}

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

func (client *Client) request(ctx context.Context, workload indexers.Workload, params []Param, limit int64, validate responseValidator) ([]byte, error) {
	return client.requestGuarded(ctx, workload, params, limit, nil, false, validate)
}

func (client *Client) requestGuarded(ctx context.Context, workload indexers.Workload, params []Param, limit int64, guard func(context.Context) error, allowCrossOriginRedirect bool, validate responseValidator) ([]byte, error) {
	endpoint := *client.base
	endpoint.RawQuery = encode(params, client.config.APIKey)
	return client.requestTargetGuarded(ctx, workload, &endpoint, limit, guard, allowCrossOriginRedirect, validate)
}

func (client *Client) requestTargetGuarded(ctx context.Context, workload indexers.Workload, endpoint *url.URL, limit int64, guard func(context.Context) error, allowCrossOriginRedirect bool, validate responseValidator) ([]byte, error) {
	permit, err := client.scheduler.Acquire(ctx, client.config.IndexerID, workload)
	if err != nil {
		return nil, err
	}
	recorded := false
	defer func() {
		if !recorded {
			permit.Close()
		}
	}()
	requestCtx, cancel := context.WithTimeout(ctx, client.config.Timeout)
	defer cancel()

	req, err := newNewznabRequest(requestCtx, endpoint)
	if err != nil {
		recorded = true
		_ = permit.Record(context.Background(), indexers.OutcomeSystemFailure, nil)
		return nil, classified("newznab_request_build_failed", errors.New("could not construct Newznab request"))
	}
	var guardFailure error
	requestGuard := guard
	if guard != nil {
		requestGuard = func(guardCtx context.Context) error {
			if err := guard(guardCtx); err != nil {
				guardFailure = err
				return err
			}
			return nil
		}
	}
	response, closeResponseTransport, redirected, err := client.doWithManualRedirects(requestCtx, req, allowCrossOriginRedirect, requestGuard)
	if guardFailure != nil {
		recorded = true
		_ = permit.Record(context.Background(), indexers.OutcomeCancelled, nil)
		return nil, guardFailure
	}
	if err != nil {
		recorded = true
		_ = permit.Record(context.Background(), indexers.OutcomeSystemFailure, nil)
		code := "newznab_transport_failed"
		switch {
		case errors.Is(err, ErrCrossHostRedirect):
			code = "newznab_cross_host_redirect_rejected"
		case errors.Is(err, ErrTLSDowngrade):
			code = "newznab_tls_downgrade_rejected"
		case errors.Is(err, ErrTooManyRedirects):
			code = "newznab_too_many_redirects"
		case errors.Is(err, ErrRedirectURLPolicy):
			code = "newznab_redirect_url_policy_rejected"
		case errors.Is(err, ErrRedirectDNS):
			code = "newznab_redirect_dns_resolution_rejected"
		case errors.Is(err, ErrRedirectAddress):
			code = "newznab_redirect_dns_address_rejected"
		case errors.Is(err, ErrRedirectTransport):
			code = "newznab_redirect_pinned_transport_rejected"
		case errors.Is(err, ErrUnsafeRedirect):
			code = "newznab_unsafe_redirect_target_rejected"
		}
		return nil, classified(code, errors.New("Newznab request failed"))
	}
	defer closeResponseTransport()
	defer response.Body.Close()
	outcome := classify(response.StatusCode)
	if redirected && outcome == indexers.OutcomeAuthFailed {
		outcome = indexers.OutcomeSystemFailure
	}
	body, readErr := readBounded(response.Body, limit)
	if readErr != nil {
		outcome = indexers.OutcomeSystemFailure
	}
	var validationErr error
	if readErr == nil && response.StatusCode >= 200 && response.StatusCode < 300 {
		outcome, validationErr = validate(body)
		// The indexer's own usage counters, when its answer states them. An
		// NZB is not an API answer and carries none.
		if workload != indexers.WorkloadRetrieval {
			if stated, ok := ParseProviderLimits(body, time.Now()); ok {
				client.scheduler.ObserveProviderLimits(context.Background(), client.config.IndexerID, stated)
			}
		}
	}
	recorded = true
	if recordErr := permit.Record(context.Background(), outcome, response.Header); recordErr != nil {
		return nil, fmt.Errorf("persist indexer pacing state: %w", recordErr)
	}
	if readErr != nil {
		if errors.Is(readErr, ErrResponseTooLarge) {
			return nil, classified("newznab_response_too_large", readErr)
		}
		return nil, classified("newznab_response_read_failed", errors.New("Newznab response could not be read"))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, HTTPError{StatusCode: response.StatusCode, RetryAfter: response.Header.Get("Retry-After")}
	}
	if validationErr != nil {
		return nil, validationErr
	}
	return body, nil
}

func validationFailureOutcome(err error) indexers.Outcome {
	var provider ProviderError
	if errors.As(err, &provider) && (provider.Code == "100" || provider.Code == "101" || provider.Code == "102") {
		return indexers.OutcomeAuthFailed
	}
	return indexers.OutcomeSystemFailure
}

func providerErrorDocument(body []byte) (ProviderError, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = true
	for {
		token, err := decoder.Token()
		if err != nil {
			return ProviderError{}, false
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !strings.EqualFold(start.Name.Local, "error") {
			return ProviderError{}, false
		}
		provider := ProviderError{}
		for _, attribute := range start.Attr {
			switch strings.ToLower(attribute.Name.Local) {
			case "code":
				provider.Code = attribute.Value
			case "description":
				provider.Description = attribute.Value
			}
		}
		return finalizeProviderError(provider), true
	}
}

func encode(params []Param, apiKey string) string {
	all := make([]Param, 0, len(params)+2)
	all = append(all, Param{Name: "apikey", Value: apiKey}, Param{Name: "o", Value: "xml"})
	all = append(all, params...)
	parts := make([]string, 0, len(all))
	for _, param := range all {
		if strings.TrimSpace(param.Name) == "" {
			continue
		}
		parts = append(parts, url.QueryEscape(param.Name)+"="+url.QueryEscape(param.Value))
	}
	return strings.Join(parts, "&")
}

func classify(status int) indexers.Outcome {
	switch {
	case status == http.StatusTooManyRequests:
		return indexers.OutcomeRateLimited
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return indexers.OutcomeAuthFailed
	case status < 200 || status >= 300:
		return indexers.OutcomeSystemFailure
	default:
		return indexers.OutcomeSuccess
	}
}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}
