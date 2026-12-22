package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/postgres"
	"golang.org/x/sync/singleflight"
)

// StreamPreparer turns a viewer's release choice into a file AltMount can
// serve right away. Media Manager fetches the NZB (with the indexer's
// credentials) and hands it to AltMount (with AltMount's API key). The client
// only learns the prepared file's path on the read-only mount, so it never
// holds an indexer key, an AltMount key or AltMount's download key.
type StreamPreparer struct {
	Browse *BrowseService
	// APIKey is AltMount's API key; its streaming endpoint accepts nothing
	// else.
	APIKey string
	// KeyFromConnection lets preparation work without APIKey: the key is then
	// read from the AltMount connection in use, with the login saved for it.
	// That AltMount also gets its stream endpoint turned on. The key is kept
	// in memory only.
	KeyFromConnection bool
	// Category is the AltMount queue category for viewer playback.
	Category  string
	Timeout   time.Duration
	Transport http.RoundTripper
	// Probe reads a prepared file's tracks after preparation (see
	// stream_measure.go); nil turns measuring off.
	MediaProbe *mediainfo.Probe
	measure    streamMeasureState
	flights    singleflight.Group
	probes     streamProbeCache
	health     streamHealthCache
	keyMu      sync.Mutex
	readKey    readAltMountKey
}

// readAltMountKey is an API key read from one AltMount connection. It belongs
// to that connection at that address and is never sent to another AltMount.
type readAltMountKey struct {
	connection string
	value      string
}

var (
	// ErrStreamPreparationUnavailable means streaming preparation is not
	// configured: no enabled AltMount connection, or one that gives no API key.
	ErrStreamPreparationUnavailable = errors.New("stream preparation is not configured")
	// ErrStreamServiceUnavailable means AltMount or local metadata storage had
	// a transient outage, transport error or server rejection unrelated to the
	// chosen release itself.
	ErrStreamServiceUnavailable = errors.New("stream preparation service is temporarily unavailable")
	// ErrStreamRetrieval wraps a failure to get the NZB from the indexer.
	ErrStreamRetrieval = errors.New("the selected release could not be retrieved")
	// ErrStreamReleaseDead means the release can never play: its articles
	// are gone or it holds no playable file.
	ErrStreamReleaseDead = altmount.ErrStreamArticlesMissing
	// ErrStreamAmbiguous means AltMount found zero or several videos.
	ErrStreamAmbiguous = altmount.ErrStreamAmbiguous
	// ErrStreamReleaseFailed means AltMount tried this release and failed. It
	// is about the release, not an outage.
	ErrStreamReleaseFailed = altmount.ErrStreamReleaseFailed
	// ErrStreamEpisodeMissing means the release plays but does not hold the
	// requested episode, so nothing is wrong with its other episodes.
	ErrStreamEpisodeMissing = errors.New("the release does not hold the requested episode")
)

// PreparedStream is the prepared file: its path on the read-only AltMount
// mount, and nothing that grants access to AltMount.
type PreparedStream = altmount.PreparedStream

// DefaultStreamCategory keeps viewer playback apart from library acquisitions
// in AltMount. It is the category the addon used before preparation moved here.
const DefaultStreamCategory = "nuvio"

// Configured reports whether Prepare can work at all.
func (p *StreamPreparer) Configured() bool {
	return p != nil && p.Browse != nil && (p.APIKey != "" || p.KeyFromConnection)
}

// Prepare retrieves the chosen NZB and has AltMount prepare its one video.
// Concurrent calls for the same choice share one retrieval and upload.
func (p *StreamPreparer) Prepare(ctx context.Context, token string) (PreparedStream, error) {
	if !p.Configured() {
		return PreparedStream{}, ErrStreamPreparationUnavailable
	}
	meter := backgroundPreparation(ctx)
	flightKey := token
	if meter != nil && meter.CacheOnly {
		flightKey = "cached:" + token
	}
	for attempt := 0; ; attempt++ {
		ch := p.flights.DoChan(flightKey, func() (any, error) {
			// One viewer closing the request must not abort an upload that
			// another request for the same choice is waiting on.
			work, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.timeout()+15*time.Second)
			defer cancel()
			return p.prepare(work, token)
		})
		select {
		case <-ctx.Done():
			return PreparedStream{}, ctx.Err()
		case res := <-ch:
			if res.Err != nil {
				// A live viewer coalesced onto a background flight that
				// deferred on the viewer reserve retries on its own.
				if meter == nil && attempt == 0 && errors.Is(res.Err, ErrBackgroundDeferred) {
					continue
				}
				return PreparedStream{}, res.Err
			}
			return res.Val.(PreparedStream), nil
		}
	}
}

func (p *StreamPreparer) prepare(ctx context.Context, token string) (PreparedStream, error) {
	integration, config, err := p.altMount(ctx)
	var client *altmount.StreamClient
	if err == nil {
		client, err = p.streamClient(ctx, integration, config)
	}
	if err != nil {
		if errors.Is(err, ErrStreamPreparationUnavailable) {
			return PreparedStream{}, err
		}
		return PreparedStream{}, fmt.Errorf("%w: %w", ErrStreamServiceUnavailable, err)
	}
	body, filename, in, err := p.Browse.Download(ctx, token)
	if err != nil {
		if errors.Is(err, ErrBrowseExpired) || errors.Is(err, ErrBackgroundDeferred) {
			return PreparedStream{}, err
		}
		return PreparedStream{}, fmt.Errorf("%w: %w", ErrStreamRetrieval, err)
	}
	// The exact upload is named before AltMount's (possibly long)
	// preparation, while the choice is certainly known.
	identity, choice, known := p.Browse.choiceIdentity(ctx, token)
	category := p.Category
	if category == "" {
		category = DefaultStreamCategory
	}
	prepared, err := client.Prepare(ctx, altmount.StreamRequest{Filename: filename, NZB: body, Category: category, Timeout: p.timeout(), Season: int(in.Season), Episode: int(in.Episode)})
	if err == nil && known {
		p.measureAfterPrepare(identity, choice, body, prepared)
	}
	var apiErr altmount.APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusNotFound) {
		// AltMount's key was changed, or its stream endpoint was turned off:
		// read both again on the next try.
		p.forgetReadKey()
	}
	if err != nil && isTransientAltMountPrepareError(err) {
		return PreparedStream{}, fmt.Errorf("%w: %w", ErrStreamServiceUnavailable, err)
	}
	var none altmount.NoStreamsError
	if errors.As(err, &none) {
		return PreparedStream{}, p.explainNoStreams(ctx, integration, config, none, in.Episode > 0)
	}
	return prepared, err
}

func isTransientAltMountPrepareError(err error) bool {
	if errors.Is(err, ErrStreamReleaseDead) || errors.Is(err, ErrStreamReleaseFailed) || errors.Is(err, ErrStreamAmbiguous) || errors.Is(err, altmount.ErrStreamResponse) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return false
	}
	var apiErr altmount.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= 500 || apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusTooManyRequests
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) || errors.As(err, &timeout) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	return false
}

// EffectiveTimeout returns the configured preparation timeout or its 100s default.
func (p *StreamPreparer) EffectiveTimeout() time.Duration {
	return p.timeout()
}

func (p *StreamPreparer) timeout() time.Duration {
	if p.Timeout > 0 {
		return p.Timeout
	}
	return 100 * time.Second
}

// altMount reads the enabled (preferably default) AltMount download client on
// every call, so a settings change applies without a restart.
func (p *StreamPreparer) altMount(ctx context.Context) (postgres.Integration, altMountConfig, error) {
	var config altMountConfig
	integrations, err := p.Browse.Search.Store.ListIntegrations(ctx)
	if err != nil {
		return postgres.Integration{}, config, err
	}
	var chosen *postgres.Integration
	for index, integration := range integrations {
		if integration.Kind != "altmount" || !integration.Enabled {
			continue
		}
		if chosen == nil || integration.Default && !chosen.Default {
			chosen = &integrations[index]
		}
	}
	if chosen == nil {
		return postgres.Integration{}, config, ErrStreamPreparationUnavailable
	}
	return *chosen, config, json.Unmarshal(chosen.Config, &config)
}

func (p *StreamPreparer) client(ctx context.Context) (*altmount.StreamClient, error) {
	integration, config, err := p.altMount(ctx)
	if err != nil {
		return nil, err
	}
	return p.streamClient(ctx, integration, config)
}

func (p *StreamPreparer) streamClient(ctx context.Context, integration postgres.Integration, config altMountConfig) (*altmount.StreamClient, error) {
	key := p.APIKey
	if key == "" {
		if !p.KeyFromConnection {
			return nil, ErrStreamPreparationUnavailable
		}
		var err error
		if key, err = p.connectionKey(ctx, integration, config); err != nil {
			return nil, err
		}
	}
	return altmount.NewStreamClient(config.BaseURL, key, config.AllowHTTP, p.Transport)
}

// connectionKey returns the API key of the AltMount connection in use, read
// once per connection and address and then kept.
func (p *StreamPreparer) connectionKey(ctx context.Context, integration postgres.Integration, config altMountConfig) (string, error) {
	p.keyMu.Lock()
	defer p.keyMu.Unlock()
	connection := integration.ID.String() + " " + config.BaseURL
	if p.readKey.connection == connection && p.readKey.value != "" {
		return p.readKey.value, nil
	}
	var resolve SecretResolver
	if p.Browse != nil && p.Browse.Search != nil {
		resolve = p.Browse.Search.ResolveSecret
	}
	client, err := newAltMountClient(config, integration.SecretRef, resolve, p.Transport)
	if err != nil {
		return "", err
	}
	key, err := client.StreamAccess(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrStreamPreparationUnavailable, err)
	}
	p.readKey = readAltMountKey{connection: connection, value: key}
	return key, nil
}

func (p *StreamPreparer) forgetReadKey() {
	p.keyMu.Lock()
	p.readKey = readAltMountKey{}
	p.keyMu.Unlock()
}
