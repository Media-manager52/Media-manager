package newznab

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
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
