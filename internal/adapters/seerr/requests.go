package seerr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalidConfig       = errors.New("invalid Seerr configuration")
	ErrUnauthorizedWebhook = errors.New("invalid Seerr webhook authorization")
	ErrInvalidWebhook      = errors.New("invalid Seerr webhook payload")
	ErrResponseTooLarge    = errors.New("Seerr response exceeds configured limit")
	ErrRequestNotFound     = errors.New("Seerr request was not found")
)

func New(config Config, transport http.RoundTripper) (*Client, error) {
	base, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || strings.TrimSpace(config.APIKey) == "" || (base.Scheme != "https" && !(config.AllowHTTP && base.Scheme == "http")) {
		return nil, ErrInvalidConfig
	}
	if config.Timeout <= 0 {
		config.Timeout = 20 * time.Second
	}
	if config.ResponseLimit <= 0 {
		config.ResponseLimit = 4 << 20
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	base.Path = strings.TrimSuffix(base.Path, "/")
	return &Client{base: base, apiKey: config.APIKey, http: &http.Client{Transport: transport, Timeout: config.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Seerr redirects are disabled") }}, responseLimit: config.ResponseLimit}, nil
}

func (client *Client) Request(ctx context.Context, id int64) (Request, error) {
	if id <= 0 {
		return Request{}, ErrInvalidConfig
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/request/" + strconv.FormatInt(id, 10)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return Request{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return Request{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return Request{}, ErrRequestNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Request{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return Request{}, err
	}
	if int64(len(body)) > client.responseLimit {
		return Request{}, ErrResponseTooLarge
	}
	var result Request
	if err := json.Unmarshal(body, &result); err != nil {
		return Request{}, err
	}
	return result, nil
}

// RequestDecision is an owner decision on a pending Seerr request.
type RequestDecision string

const (
	DecisionApprove RequestDecision = "approve"
	DecisionDecline RequestDecision = "decline"
)

// Seerr request statuses. Seerr sets Completed itself once it considers the
// requested media available (or deleted); it is not an owner decision.
const (
	RequestStatusPending   = 1
	RequestStatusApproved  = 2
	RequestStatusDeclined  = 3
	RequestStatusFailed    = 4
	RequestStatusCompleted = 5
)

// DecideRequest approves or declines one pending Seerr request and returns
// Seerr's resulting request. It succeeds only when Seerr echoes the same
// request identity with the status that matches the decision.
func (client *Client) DecideRequest(ctx context.Context, id int64, decision RequestDecision) (Request, error) {
	want := RequestStatusApproved
	if decision == DecisionDecline {
		want = RequestStatusDeclined
	} else if decision != DecisionApprove {
		return Request{}, ErrInvalidConfig
	}
	if id <= 0 {
		return Request{}, ErrInvalidConfig
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/request/" + strconv.FormatInt(id, 10) + "/" + string(decision)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return Request{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return Request{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return Request{}, ErrRequestNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Request{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return Request{}, err
	}
	if int64(len(body)) > client.responseLimit {
		return Request{}, ErrResponseTooLarge
	}
	var result Request
	if err := json.Unmarshal(body, &result); err != nil {
		return Request{}, err
	}
	if result.ID != id {
		return Request{}, errors.New("Seerr returned a different request identity")
	}
	if result.Status != want {
		return Request{}, fmt.Errorf("Seerr reported request status %d after %s", result.Status, decision)
	}
	return result, nil
}
