package newznab

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
)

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
