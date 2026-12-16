package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func shortenCatalogBudgets(t *testing.T) {
	t.Helper()
	previousCatalog, previousTMDB := catalogResponseBudget, tmdbRequestBudget
	catalogResponseBudget = 300 * time.Millisecond
	tmdbRequestBudget = 150 * time.Millisecond
	resetTimeoutWarnings()
	setReleaseFailures(nil, time.Now())
	t.Cleanup(func() {
		catalogResponseBudget, tmdbRequestBudget = previousCatalog, previousTMDB
		resetTimeoutWarnings()
		setReleaseFailures(nil, time.Now())
	})
}

func captureLogBuffer(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}

func resolverForServer(t *testing.T, serverURL string) *tmdbResolver {
	t.Helper()
	cfg := config{TMDBBaseURL: serverURL, TMDBToken: "test-token"}
	resolver := cfg.tmdbResolver()
	if resolver == nil {
		t.Fatal("tmdbResolver returned nil")
	}
	return resolver
}

func hangingServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	return server
}

func lateServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[]}`))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCatalogRowTimesOutWithoutBlocking(t *testing.T) {
	for name, newServer := range map[string]func(*testing.T) *httptest.Server{
		"hangs":        hangingServer,
		"answers late": lateServer,
	} {
		t.Run(name, func(t *testing.T) {
			shortenCatalogBudgets(t)
			server := newServer(t)
			resolver := resolverForServer(t, server.URL)
			a := &addon{tmdb: resolver}
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/catalog/movie/"+tmdbSearchMovieID+".json", nil)
			started := time.Now()
			handled := a.tmdbSearchCatalog(recorder, request, "movie", tmdbSearchMovieID, "search=matrix")
			elapsed := time.Since(started)
			if !handled {
				t.Fatal("tmdbSearchCatalog did not handle its own catalog")
			}
			if elapsed > catalogResponseBudget+150*time.Millisecond {
				t.Fatalf("row took %s, budget is %s", elapsed, catalogResponseBudget)
			}
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			var body struct {
				Metas []json.RawMessage `json:"metas"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v (%s)", err, recorder.Body.String())
			}
			if len(body.Metas) != 0 {
				t.Fatalf("got %d metas, want 0", len(body.Metas))
			}
			if releaseFailedFor(target{Kind: "movie", IMDb: "tt0133093"}, "The.Matrix.1999.1080p") {
				t.Fatal("a timeout must not mark the release as failed")
			}
			releaseFailures.mu.RLock()
			active := len(releaseFailures.active)
			releaseFailures.mu.RUnlock()
			if active != 0 {
				t.Fatalf("release failures recorded: %d", active)
			}
		})
	}
}

func TestCatalogRowFallsBackToCachedSearch(t *testing.T) {
	shortenCatalogBudgets(t)
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"id":603,"media_type":"movie","title":"The Matrix","release_date":"1999-03-31"}]}`))
	}))
	defer healthy.Close()
	resolver := resolverForServer(t, healthy.URL)
	a := &addon{tmdb: resolver}
	cached, err := resolver.Search(context.Background(), "movie", "matrix")
	if err != nil {
		t.Fatalf("initial search: %v", err)
	}
	if len(cached) != 1 || cached[0]["id"] != "tmdb:603" {
		t.Fatalf("initial search = %v", cached)
	}
	resolver.mu.Lock()
	entry := resolver.searches["matrix"]
	entry.until = time.Now().Add(-time.Minute)
	resolver.searches["matrix"] = entry
	resolver.mu.Unlock()
	resolver.base = hangingServer(t).URL

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/catalog/movie/"+tmdbSearchMovieID+".json", nil)
	started := time.Now()
	if !a.tmdbSearchCatalog(recorder, request, "movie", tmdbSearchMovieID, "search=matrix") {
		t.Fatal("tmdbSearchCatalog did not handle its own catalog")
	}
	if elapsed := time.Since(started); elapsed > catalogResponseBudget+150*time.Millisecond {
		t.Fatalf("row took %s, budget is %s", elapsed, catalogResponseBudget)
	}
	var body struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Metas) != 1 || body.Metas[0]["id"] != "tmdb:603" {
		t.Fatalf("metas = %v, want the cached The Matrix", body.Metas)
	}
}

func TestTimeoutWarningIsRateLimited(t *testing.T) {
	shortenCatalogBudgets(t)
	buffer := captureLogBuffer(t)
	warnTimeout("TMDb")
	warnTimeout("TMDb")
	if got := strings.Count(buffer.String(), "Tidsgrænse"); got != 1 {
		t.Fatalf("logged %d timeout warnings for one dependency in one minute, want 1:\n%s", got, buffer.String())
	}
	warnTimeout("Cinemeta")
	if got := strings.Count(buffer.String(), "Tidsgrænse"); got != 2 {
		t.Fatalf("logged %d timeout warnings after a second dependency, want 2:\n%s", got, buffer.String())
	}
	timeoutWarnings.Lock()
	timeoutWarnings.last["TMDb"] = time.Now().Add(-2 * time.Minute)
	timeoutWarnings.Unlock()
	warnTimeout("TMDb")
	if got := strings.Count(buffer.String(), "Tidsgrænse"); got != 3 {
		t.Fatalf("logged %d timeout warnings after the minute passed, want 3:\n%s", got, buffer.String())
	}
}

func TestTMDBRequestGetsDeadlineFromBackground(t *testing.T) {
	shortenCatalogBudgets(t)
	resolver := resolverForServer(t, hangingServer(t).URL)
	started := time.Now()
	if _, err := resolver.Meta(context.Background(), "movie", "tt0133093"); err == nil {
		t.Fatal("Meta succeeded against a hanging server")
	}
	if elapsed := time.Since(started); elapsed > catalogResponseBudget+150*time.Millisecond {
		t.Fatalf("Meta took %s, budget is %s", elapsed, catalogResponseBudget)
	}
}

func TestWithBudgetNeverExtendsExistingDeadline(t *testing.T) {
	shortenCatalogBudgets(t)
	parent, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	parentDeadline, _ := parent.Deadline()
	ctx, stop := withBudget(parent, time.Second)
	defer stop()
	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("withBudget returned a context without a deadline")
	}
	if deadline.After(parentDeadline) {
		t.Fatalf("withBudget extended deadline from %s to %s", parentDeadline, deadline)
	}
}
