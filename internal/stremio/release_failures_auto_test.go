package stremio

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type autoFailureBackend struct {
	added []ReleaseFailure
}

func (b *autoFailureBackend) List(context.Context, time.Time) ([]ReleaseFailure, error) {
	return nil, nil
}

func (b *autoFailureBackend) Add(_ context.Context, failure ReleaseFailure) error {
	b.added = append(b.added, failure)
	return nil
}

func (b *autoFailureBackend) Remove(context.Context, string, string) error { return nil }

func resetAutomaticReleaseFailures() {
	automaticPrepareFailures.mu.Lock()
	automaticPrepareFailures.counts = map[string]automaticFailureEntry{}
	automaticPrepareFailures.mu.Unlock()
	releaseFailures.mu.Lock()
	releaseFailures.active = map[string]map[string]time.Time{}
	releaseFailures.mu.Unlock()
}

func httpPrepareResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestAutomaticReleaseFailureNeedsThreeCountableFailuresForSameTitle(t *testing.T) {
	resetAutomaticReleaseFailures()
	t.Cleanup(resetAutomaticReleaseFailures)
	backend := &autoFailureBackend{}
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	other := target{Kind: "movie", IMDb: "tt0232500"}
	const release = "The.Matrix.1999.1080p.WEB-DL-GRP"

	if countablePrepareFailure(errDeadRelease) || countablePrepareFailure(context.DeadlineExceeded) ||
		countablePrepareFailure(preparationHTTPError(httpPrepareResponse(http.StatusServiceUnavailable, `{"error":{"code":"streaming_preparation_unavailable"}}`))) ||
		countablePrepareFailure(preparationHTTPError(httpPrepareResponse(http.StatusServiceUnavailable, `{"error":{"code":"streaming_retrieval_unavailable"}}`))) ||
		countablePrepareFailure(preparationHTTPError(httpPrepareResponse(http.StatusInternalServerError, `<html>proxy error</html>`))) ||
		countablePrepareFailure(preparationHTTPError(httpPrepareResponse(http.StatusBadGateway, `<html>bad gateway</html>`))) ||
		countablePrepareFailure(preparationHTTPError(httpPrepareResponse(http.StatusTooManyRequests, `{}`))) {
		t.Fatal("transient, proxy or release-classified errors must not count toward the automatic failure blacklist")
	}
	u := &usenetService{blocked: map[string]time.Time{}, dead: map[string]time.Time{}, probed: map[string]time.Time{}}
	u.dead["k"] = time.Now()
	u.blockRelease("k", "One", release)
	if _, duplicated := u.blocked["k"]; duplicated {
		t.Fatal("dead release must not also be recorded as blocked")
	}
	generic := preparationHTTPError(httpPrepareResponse(http.StatusBadGateway, `{"error":{"code":"streaming_preparation_failed"}}`))
	if !countablePrepareFailure(generic) {
		t.Fatal("explicit streaming_preparation_failed 502 should count")
	}
	for i := 0; i < 2; i++ {
		if noteAutomaticReleaseFailure(context.Background(), backend, movie, release, "gentagne fejl") {
			t.Fatalf("failure %d hid the release too early", i+1)
		}
	}
	if len(backend.added) != 0 || releaseFailedFor(movie, release) {
		t.Fatal("release hidden before the third failure")
	}
	if !noteAutomaticReleaseFailure(context.Background(), backend, movie, release, "gentagne fejl") {
		t.Fatal("third failure did not record the automatic release failure")
	}
	if len(backend.added) != 1 || backend.added[0].ScopeKey != releaseScopeKey(movie.Kind, movie.IMDb) || backend.added[0].ReleaseKey != normalizeReleaseTitle(release) {
		t.Fatalf("stored failure = %+v", backend.added)
	}
	if !releaseFailedFor(movie, release) || releaseFailedFor(other, release) {
		t.Fatal("automatic failure must be scoped to the title")
	}
	clearAutomaticReleaseFailure(movie, release)
	if noteAutomaticReleaseFailure(context.Background(), backend, movie, release, "gentagne fejl") {
		t.Fatal("success must clear the failure counter")
	}
}
