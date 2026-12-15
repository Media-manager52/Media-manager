package newznab

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
)

type recordingLimitStore struct {
	mu     sync.Mutex
	saved  []indexers.ProviderLimits
	owners []string
}

func (store *recordingLimitStore) LoadIndexerBudget(context.Context, string) (indexers.Snapshot, error) {
	return indexers.Snapshot{}, nil
}

func (store *recordingLimitStore) SaveIndexerBudget(context.Context, indexers.Snapshot) error {
	return nil
}

func (store *recordingLimitStore) SaveProviderLimits(_ context.Context, indexerID string, limits indexers.ProviderLimits) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.saved = append(store.saved, limits)
	store.owners = append(store.owners, indexerID)
	return nil
}

func newTestClient(t *testing.T, indexerID string, server *httptest.Server, scheduler *indexers.Scheduler, timeout time.Duration) *Client {
	t.Helper()
	client, err := New(Config{IndexerID: indexerID, BaseURL: server.URL, APIKey: "test-key", AllowHTTP: true, Timeout: timeout}, scheduler, server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func configuredScheduler(t *testing.T, ids []string, budget indexers.Budget, store indexers.SnapshotStore) *indexers.Scheduler {
	t.Helper()
	scheduler := indexers.NewScheduler(1, store)
	for _, id := range ids {
		if err := scheduler.Configure(id, budget); err != nil {
			t.Fatal(err)
		}
	}
	return scheduler
}

func TestClientReadsProviderLimitFieldsFromAnswer(t *testing.T) {
	t.Parallel()
	const body = `<?xml version="1.0"?><rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel><newznab:apilimits apicurrent="120" apimax="1000" grabcurrent="29" grabmax="30" apioldesttime="Sun, 15 Nov 2026 09:30:00 +0100" graboldesttime="Sun, 15 Nov 2026 10:00:00 +0100"/><newznab:response offset="0" total="42"/></channel></rss>`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(body))
	}))
	defer server.Close()
	store := &recordingLimitStore{}
	scheduler := configuredScheduler(t, []string{"limits"}, indexers.Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute}, store)
	client := newTestClient(t, "limits", server, scheduler, 5*time.Second)
	page, err := client.SearchPage(context.Background(), SearchRequest{Mode: "search"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 42 {
		t.Fatalf("total=%d, want 42", page.Total)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.saved) != 1 || store.owners[0] != "limits" {
		t.Fatalf("saved=%d owners=%v", len(store.saved), store.owners)
	}
	limits := store.saved[0]
	wantOldest := time.Date(2026, 11, 15, 8, 30, 0, 0, time.UTC)
	wantGrabOldest := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	if limits.QueryUsed != 120 || limits.QueryMax != 1000 || limits.GrabUsed != 29 || limits.GrabMax != 30 {
		t.Fatalf("limits=%+v", limits)
	}
	if !limits.QueryOldest.Equal(wantOldest) || !limits.GrabOldest.Equal(wantGrabOldest) || limits.ObservedAt.IsZero() {
		t.Fatalf("times=%+v", limits)
	}
}

func TestClientRateLimitHonorsRetryAfterWithoutRetryStorm(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		writer.Header().Set("Retry-After", "120")
		writer.WriteHeader(http.StatusTooManyRequests)
		_, _ = writer.Write([]byte(`<error code="500" description="too many requests"/>`))
	}))
	defer server.Close()
	scheduler := configuredScheduler(t, []string{"limited"}, indexers.Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute}, nil)
	client := newTestClient(t, "limited", server, scheduler, 5*time.Second)
	_, err := client.SearchPage(context.Background(), SearchRequest{Mode: "search"})
	var httpErr HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTooManyRequests || httpErr.RetryAfter != "120" {
		t.Fatalf("error=%T %v", err, err)
	}
	var coded interface{ SafeCode() string }
	if !errors.As(err, &coded) || coded.SafeCode() != "newznab_http_429" || !strings.Contains(err.Error(), "429") {
		t.Fatalf("classified error=%T %v", err, err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests=%d, want 1", got)
	}
	snapshot := scheduler.Snapshot("limited")
	if snapshot.LastOutcome != indexers.OutcomeRateLimited || !snapshot.CooldownUntil.After(time.Now()) {
		t.Fatalf("snapshot outcome=%q cooldown=%s", snapshot.LastOutcome, snapshot.CooldownUntil)
	}
	// A follow-up background request is deferred locally and never reaches the indexer.
	_, err = client.BackgroundSearchPageGuarded(context.Background(), SearchRequest{Mode: "search"}, nil)
	var deferred indexers.CooldownError
	if !errors.As(err, &deferred) {
		t.Fatalf("follow-up error=%T %v", err, err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests after deferral=%d, want 1", got)
	}
}

func TestClientProviderErrorCodesAreClearErrors(t *testing.T) {
	t.Parallel()
	codes := []string{
		"100", "101", "102",
		"200", "201", "202", "203",
		"300", "301", "302", "303", "304", "305",
		"400",
		"500", "501", "502", "503", "504",
		"600", "700", "800", "900", "910",
	}
	for _, code := range codes {
		code := code
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				_, _ = writer.Write([]byte(`<error code="` + code + `" description="provider detail https://provider.invalid/api?apikey=secret"/>`))
			}))
			defer server.Close()
			scheduler := configuredScheduler(t, []string{"provider"}, indexers.Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute}, nil)
			client := newTestClient(t, "provider", server, scheduler, 5*time.Second)
			_, err := client.SearchPage(context.Background(), SearchRequest{Mode: "search"})
			var provider ProviderError
			if !errors.As(err, &provider) || provider.Code != code {
				t.Fatalf("error=%T %+v", err, err)
			}
			var coded interface{ SafeCode() string }
			if !errors.As(err, &coded) || coded.SafeCode() != "newznab_provider_"+code {
				t.Fatalf("safe code=%v", err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "provider.invalid") || provider.Description != "" {
				t.Fatalf("error leaked provider detail: %q %+v", err.Error(), provider)
			}
			if got := requests.Load(); got != 1 {
				t.Fatalf("requests=%d, want 1", got)
			}
			wantOutcome := indexers.OutcomeSystemFailure
			if code == "100" || code == "101" || code == "102" {
				wantOutcome = indexers.OutcomeAuthFailed
			}
			if got := scheduler.Snapshot("provider").LastOutcome; got != wantOutcome {
				t.Fatalf("outcome=%q, want %q", got, wantOutcome)
			}
		})
	}
}

func TestClientSlowServerHitsTimeoutWithoutRetry(t *testing.T) {
	var requests atomic.Int32
	var received sync.Once
	requestSeen := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		received.Do(func() { close(requestSeen) })
		select {
		case <-request.Context().Done():
		case <-release:
		case <-time.After(2 * time.Second):
		}
	}))
	defer func() {
		close(release)
		server.Close()
	}()
	scheduler := configuredScheduler(t, []string{"slow"}, indexers.Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute}, nil)
	client := newTestClient(t, "slow", server, scheduler, 50*time.Millisecond)
	started := time.Now()
	_, err := client.SearchPage(context.Background(), SearchRequest{Mode: "search"})
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("slow server did not time out")
	}
	var coded interface{ SafeCode() string }
	if !errors.As(err, &coded) || coded.SafeCode() != "newznab_transport_failed" {
		t.Fatalf("classified error=%T %v", err, err)
	}
	if elapsed < 40*time.Millisecond || elapsed > time.Second {
		t.Fatalf("elapsed=%s, want around the 50ms timeout", elapsed)
	}
	select {
	case <-requestSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("server never received the request")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests=%d, want 1", got)
	}
	if got := scheduler.Snapshot("slow").LastOutcome; got != indexers.OutcomeSystemFailure {
		t.Fatalf("outcome=%q, want system_failure", got)
	}
}

func TestClientMalformedXMLAndJSONDoNotPanic(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{
		"truncated XML": `<rss><channel><item><title>cut`,
		"invalid bytes": "\x00\xff<rss><channel>",
		"JSON object":   `{"error":"unexpected JSON","code":500}`,
		"JSON array":    `[1,2,3]`,
		"wrong root":    `<html><body>not Newznab</body></html>`,
		"empty body":    ``,
	}
	for name, body := range bodies {
		body := body
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				_, _ = writer.Write([]byte(body))
			}))
			defer server.Close()
			scheduler := configuredScheduler(t, []string{"malformed-search", "malformed-caps"}, indexers.Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute}, nil)
			searchClient := newTestClient(t, "malformed-search", server, scheduler, 5*time.Second)
			if _, err := searchClient.SearchPage(context.Background(), SearchRequest{Mode: "search"}); err == nil {
				t.Fatal("malformed search answer returned no error")
			}
			if got := scheduler.Snapshot("malformed-search").LastOutcome; got != indexers.OutcomeSystemFailure {
				t.Fatalf("search outcome=%q, want system_failure", got)
			}
			capsClient := newTestClient(t, "malformed-caps", server, scheduler, 5*time.Second)
			if _, err := capsClient.Caps(context.Background()); err == nil {
				t.Fatal("malformed caps answer returned no error")
			}
			if got := scheduler.Snapshot("malformed-caps").LastOutcome; got != indexers.OutcomeSystemFailure {
				t.Fatalf("caps outcome=%q, want system_failure", got)
			}
		})
	}
}

func TestClientPerIndexerPacingIsRespected(t *testing.T) {
	t.Parallel()
	const interval = time.Second
	var mu sync.Mutex
	arrivals := map[string][]time.Time{}
	handler := func(id string) http.HandlerFunc {
		return func(writer http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			arrivals[id] = append(arrivals[id], time.Now())
			mu.Unlock()
			_, _ = writer.Write([]byte(`<rss><channel></channel></rss>`))
		}
	}
	serverA := httptest.NewServer(handler("a"))
	defer serverA.Close()
	serverB := httptest.NewServer(handler("b"))
	defer serverB.Close()
	scheduler := indexers.NewScheduler(4, nil)
	for _, id := range []string{"a", "b"} {
		if err := scheduler.Configure(id, indexers.Budget{MinimumInterval: interval, FailureBackoff: time.Second, MaximumBackoff: time.Minute}); err != nil {
			t.Fatal(err)
		}
	}
	clientA := newTestClient(t, "a", serverA, scheduler, 5*time.Second)
	clientB := newTestClient(t, "b", serverB, scheduler, 5*time.Second)
	if _, err := clientA.BrowseSearch(context.Background(), SearchRequest{Mode: "search"}); err != nil {
		t.Fatal(err)
	}
	aDone := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		_, err := clientA.BrowseSearch(context.Background(), SearchRequest{Mode: "search"})
		if err != nil {
			t.Errorf("second request to indexer a failed: %v", err)
		}
		aDone <- time.Since(start)
	}()
	bStart := time.Now()
	if _, err := clientB.BrowseSearch(context.Background(), SearchRequest{Mode: "search"}); err != nil {
		t.Fatal(err)
	}
	bElapsed := time.Since(bStart)
	aElapsed := <-aDone
	if aElapsed < interval-30*time.Millisecond {
		t.Fatalf("second request to indexer a returned after %s, want at least %s pacing delay", aElapsed, interval)
	}
	if bElapsed > interval/2 {
		t.Fatalf("indexer b waited %s behind indexer a's pacing", bElapsed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(arrivals["a"]) != 2 || len(arrivals["b"]) != 1 {
		t.Fatalf("arrivals=%v", arrivals)
	}
	if gap := arrivals["a"][1].Sub(arrivals["a"][0]); gap < interval-30*time.Millisecond {
		t.Fatalf("indexer a gap=%s, want at least %s", gap, interval)
	}
	if !arrivals["b"][0].Before(arrivals["a"][1]) {
		t.Fatal("indexer b request arrived after indexer a's paced request")
	}
}
