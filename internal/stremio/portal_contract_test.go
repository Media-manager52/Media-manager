package stremio

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// portalViewerBackend keeps viewers in memory and gives each viewer an ID,
// like the PostgreSQL backend does in production. Min liste keys items by
// viewer ID, so the legacy file store (which has no IDs) cannot exercise it.
type portalViewerBackend struct {
	mu      sync.Mutex
	viewers []Viewer
}

func (b *portalViewerBackend) Load(context.Context) (ViewerState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ViewerState{Viewers: append([]Viewer(nil), b.viewers...)}, nil
}

func (b *portalViewerBackend) ImportLegacy(context.Context, ViewerState) (int, bool, error) {
	return 0, false, nil
}

func (b *portalViewerBackend) Add(_ context.Context, viewer Viewer) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, existing := range b.viewers {
		if strings.EqualFold(existing.Name, viewer.Name) {
			return ErrViewerExists
		}
	}
	b.viewers = append(b.viewers, viewer)
	return nil
}

func (b *portalViewerBackend) Update(_ context.Context, currentName string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (Viewer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.viewers {
		if !strings.EqualFold(b.viewers[i].Name, currentName) {
			continue
		}
		v := &b.viewers[i]
		if newName != nil {
			v.Name = *newName
		}
		if dolbyVision != nil {
			v.DolbyVision = *dolbyVision
		}
		if device != nil {
			v.Device = *device
		}
		if maxStreams != nil {
			v.MaxConcurrentStreams = *maxStreams
		}
		if profile != nil {
			v.Profile = *profile
		}
		if expiresAt != nil {
			if expiresAt.IsZero() {
				v.ExpiresAt = nil
			} else {
				at := *expiresAt
				v.ExpiresAt = &at
			}
		}
		return *v, nil
	}
	return Viewer{}, ErrViewerNotFound
}

func (b *portalViewerBackend) Remove(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.viewers {
		if strings.EqualFold(b.viewers[i].Name, name) {
			b.viewers = append(b.viewers[:i], b.viewers[i+1:]...)
			return nil
		}
	}
	return ErrViewerNotFound
}

func (b *portalViewerBackend) UpdateLanguage(_ context.Context, currentName, language string) (Viewer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.viewers {
		if strings.EqualFold(b.viewers[i].Name, currentName) {
			b.viewers[i].Language = language
			return b.viewers[i], nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}

func (b *portalViewerBackend) Rotate(_ context.Context, viewer Viewer) (Viewer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.viewers {
		if b.viewers[i].ID == viewer.ID {
			b.viewers[i] = viewer
			return viewer, nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}

func (b *portalViewerBackend) SetSharedLinksDisabled(context.Context, bool) error { return nil }

type portalWatchlistFake struct {
	mu      sync.Mutex
	items   map[string][]WatchItem
	adds    int
	removes int
}

func newPortalWatchlist() *portalWatchlistFake {
	return &portalWatchlistFake{items: map[string][]WatchItem{}}
}

func (w *portalWatchlistFake) Add(_ context.Context, viewerID string, item WatchItem) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.adds++
	kept := make([]WatchItem, 0, len(w.items[viewerID]))
	for _, existing := range w.items[viewerID] {
		if existing.IMDb != item.IMDb {
			kept = append(kept, existing)
		}
	}
	w.items[viewerID] = append([]WatchItem{item}, kept...)
	return nil
}

func (w *portalWatchlistFake) Remove(_ context.Context, viewerID, imdb string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.removes++
	var kept []WatchItem
	for _, item := range w.items[viewerID] {
		if item.IMDb != imdb {
			kept = append(kept, item)
		}
	}
	w.items[viewerID] = kept
	return nil
}

func (w *portalWatchlistFake) List(_ context.Context, viewerID string) ([]WatchItem, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]WatchItem(nil), w.items[viewerID]...), nil
}

func (w *portalWatchlistFake) ProfileTitles(context.Context, string, int) ([]WatchItem, error) {
	return nil, nil
}

func (w *portalWatchlistFake) has(viewerID, imdb string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, item := range w.items[viewerID] {
		if item.IMDb == imdb {
			return true
		}
	}
	return false
}

func (w *portalWatchlistFake) count(viewerID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.items[viewerID])
}

func (w *portalWatchlistFake) mutationCalls() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.adds + w.removes
}

func (w *portalWatchlistFake) order(viewerID string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	ids := make([]string, 0, len(w.items[viewerID]))
	for _, item := range w.items[viewerID] {
		ids = append(ids, item.IMDb)
	}
	return ids
}

type portalSupport struct {
	mu          sync.Mutex
	reports     []SupportReport
	limit       bool
	reportCalls int
}

func (s *portalSupport) Report(_ context.Context, report SupportReport) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reportCalls++
	if s.limit {
		return "", ErrSupportLimit
	}
	s.reports = append(s.reports, report)
	return "ticket-1", nil
}

func (s *portalSupport) AddAction(context.Context, string, SupportAction, string) error { return nil }

func (s *portalSupport) ForViewer(_ context.Context, viewerID, _, _ string) ([]SupportStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SupportStatus
	for _, report := range s.reports {
		if report.ViewerID == viewerID {
			out = append(out, SupportStatus{
				Title: report.Title, Category: report.Category, Status: "resolved",
				Reply: "Rettet nu", CreatedAt: time.Now(),
			})
		}
	}
	return out, nil
}

func (s *portalSupport) reportsCopy() []SupportReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SupportReport(nil), s.reports...)
}

func (s *portalSupport) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reportCalls
}

func (s *portalSupport) setLimit(limit bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limit = limit
}

type portalFixture struct {
	viewers   *viewerStore
	liv       Viewer
	support   *portalSupport
	watchlist *portalWatchlistFake
	tracker   *playbackTracker
	profile   *addon
	server    *httptest.Server
}

// newPortalTestServer wires the personal token check the same way the profile
// router does: a token that does not resolve to a current viewer gets 404,
// and a resolved viewer gets their own Min side.
func newPortalTestServer(t *testing.T, viewers *viewerStore, tracker *playbackTracker, profile *addon) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/{token}/"+portalSegment, func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		viewer, ok := viewers.lookup(token)
		if !ok {
			http.NotFound(w, r)
			return
		}
		servePortal(w, r, viewers, tracker, viewer, profile, token)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	profile.cfg.PublicBaseURL = server.URL
	return server
}

func newPortalFixture(t *testing.T) *portalFixture {
	t.Helper()
	viewers, err := newViewerStoreWithBackend(context.Background(), "", &portalViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	liv, err := viewers.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if liv.ID == "" {
		t.Fatal("viewer has no id")
	}
	support := &portalSupport{}
	viewers.support = support
	watchlist := newPortalWatchlist()
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{{
		RecordID: "rec-liv", ViewerID: liv.ID, Viewer: "Liv", Profile: "main",
		Kind: "movie", Title: "Frost", Year: 2013, IMDb: "tt2294629",
		Release: "Frost.2013.DANiSH.1080p", Source: "Usenet",
		SizeBytes: 100, PositionBytes: 95, LastActivity: time.Now(),
	}}
	snapshot := &catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"films": {
				{ID: "tt2294629", Type: "movie", Name: "Frost", ReleaseInfo: "2013"},
				{ID: "tt0000002", Type: "movie", Name: "Bluey", ReleaseInfo: "2018"},
			},
		},
		byID: map[string]catalogSnapshotItem{
			"tt2294629": {ID: "tt2294629", Type: "movie", Name: "Frost", ReleaseInfo: "2013"},
			"tt0000002": {ID: "tt0000002", Type: "movie", Name: "Bluey", ReleaseInfo: "2018"},
		},
	}
	profile := &addon{cfg: config{}, watchlist: watchlist}
	profile.snapshot.Store(snapshot)
	server := newPortalTestServer(t, viewers, tracker, profile)
	return &portalFixture{viewers: viewers, liv: liv, support: support, watchlist: watchlist, tracker: tracker, profile: profile, server: server}
}

func (f *portalFixture) post(t *testing.T, origin string, form url.Values) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, f.server.URL+"/"+f.liv.Token+"/"+portalSegment, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func TestPortalMinSideShowsPersonsOwnPage(t *testing.T) {
	f := newPortalFixture(t)
	if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt2294629", Kind: "movie", Title: "Frost", Year: 2013}); err != nil {
		t.Fatal(err)
	}
	page := f.server.URL + "/" + f.liv.Token + "/" + portalSegment
	response, body := get(t, page)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, want := range []string{
		"Hej Liv",
		"Voksen",
		"Sådan kommer du i gang",
		"Åbn Nuvio",
		"Tilføj addon-adressen",
		"Vælg din profil",
		"Kopiér",
		"Kopieret",
		"Åbn i Stremio",
		"<svg",
		f.server.URL + "/" + f.liv.Token + "/manifest.json",
		f.server.URL + "/" + f.liv.Token + "/" + portalSegment,
		"Dit tv",
		"Min liste",
		"Fjern Frost fra Min liste",
		"Det har du set",
		"Rapportér et problem",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	if csp := response.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") || !strings.Contains(csp, "script-src 'sha256-"+portalScriptHash+"'") || strings.Contains(csp, "script-src 'unsafe-inline'") {
		t.Fatalf("csp = %q", csp)
	}
}

func TestPortalReportForm(t *testing.T) {
	f := newPortalFixture(t)
	response, body := f.post(t, f.server.URL, url.Values{
		"action": {"report"}, "session": {"rec-liv"}, "category": {"danish_audio"}, "message": {"Kun engelsk"},
	})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	if !strings.Contains(body, "Tak! Vi har fået din besked om Frost") {
		t.Fatal("confirmation missing")
	}
	if !strings.Contains(body, "Dine sager") || !strings.Contains(body, "Rettet nu") {
		t.Fatal("own case not shown")
	}
	reports := f.support.reportsCopy()
	if len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
	report := reports[0]
	if report.ViewerID != f.liv.ID || report.Profile != "main" || report.Title != "Frost" ||
		report.Category != "danish_audio" || report.Message != "Kun engelsk" {
		t.Fatalf("report = %+v", report)
	}
	if report.Telemetry["release"] != "Frost.2013.DANiSH.1080p" {
		t.Fatalf("telemetry = %+v", report.Telemetry)
	}
	if _, ok := report.Telemetry["address"]; ok {
		t.Fatalf("telemetry leaked address: %+v", report.Telemetry)
	}

	response, _ = f.post(t, "https://evil.example", url.Values{
		"action": {"report"}, "session": {"rec-liv"}, "category": {"wrong_language"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site status %d", response.StatusCode)
	}
	if got := len(f.support.reportsCopy()); got != 1 {
		t.Fatalf("cross-site report was filed: %d", got)
	}

	response, _ = f.post(t, "", url.Values{
		"action": {"report"}, "session": {"rec-liv"}, "category": {"stutters"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("missing origin status %d", response.StatusCode)
	}
	if got := len(f.support.reportsCopy()); got != 1 {
		t.Fatalf("report without origin was filed: %d", got)
	}

	f.support.setLimit(true)
	response, body = f.post(t, f.server.URL, url.Values{
		"action": {"report"}, "session": {"rec-liv"}, "category": {"stutters"},
	})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("limit status %d", response.StatusCode)
	}
	if !strings.Contains(body, "mange beskeder i dag") {
		t.Fatal("limit not explained")
	}
}

func TestPortalMinListeForms(t *testing.T) {
	f := newPortalFixture(t)

	response, body := f.post(t, f.server.URL, url.Values{"action": {"watch_add"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("add status %d", response.StatusCode)
	}
	if !strings.Contains(body, "Frost er gemt på Min liste.") {
		t.Fatal("add confirmation missing")
	}
	if !f.watchlist.has(f.liv.ID, "tt2294629") {
		t.Fatal("title was not added to Min liste")
	}
	if !strings.Contains(body, "Fjern Frost fra Min liste") {
		t.Fatal("saved title is not shown with a remove button")
	}

	response, _ = f.post(t, "https://evil.example", url.Values{"action": {"watch_add"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site add status %d", response.StatusCode)
	}
	if got := f.watchlist.count(f.liv.ID); got != 1 {
		t.Fatalf("cross-site add changed the list: %d", got)
	}

	response, body = f.post(t, f.server.URL, url.Values{"action": {"watch_remove"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("remove status %d", response.StatusCode)
	}
	if !strings.Contains(body, "Fjernet fra Min liste.") {
		t.Fatal("remove confirmation missing")
	}
	if f.watchlist.has(f.liv.ID, "tt2294629") {
		t.Fatal("title was not removed from Min liste")
	}

	if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt2294629", Kind: "movie", Title: "Frost"}); err != nil {
		t.Fatal(err)
	}
	response, _ = f.post(t, "https://evil.example", url.Values{"action": {"watch_remove"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site remove status %d", response.StatusCode)
	}
	if !f.watchlist.has(f.liv.ID, "tt2294629") {
		t.Fatal("cross-site remove changed the list")
	}

	response, body = f.post(t, f.server.URL, url.Values{"action": {"watch_add"}, "imdb": {"tt9999999"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("unknown title status %d", response.StatusCode)
	}
	if !strings.Contains(body, `class="bad"`) || !strings.Contains(body, "Den titel kan ikke gemmes her.") {
		t.Fatal("unknown title was not refused")
	}
}

func TestPortalTVChoiceForm(t *testing.T) {
	f := newPortalFixture(t)

	response, body := f.post(t, f.server.URL, url.Values{"device": {"hd"}, "dolby_vision": {"no"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("save status %d", response.StatusCode)
	}
	if !strings.Contains(body, "Gemt. Det gælder fra næste gang, du vælger noget at se.") {
		t.Fatal("save confirmation missing")
	}
	saved, ok := f.viewers.lookup(f.liv.Token)
	if !ok || saved.Device != "hd" || saved.DolbyVision != "no" {
		t.Fatalf("saved viewer = %+v, %v", saved, ok)
	}

	response, _ = f.post(t, "https://evil.example", url.Values{"device": {"4k"}, "dolby_vision": {"yes"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site status %d", response.StatusCode)
	}
	saved, _ = f.viewers.lookup(f.liv.Token)
	if saved.Device != "hd" || saved.DolbyVision != "no" {
		t.Fatalf("cross-site post changed the viewer: %+v", saved)
	}

	response, _ = f.post(t, "", url.Values{"device": {"4k"}, "dolby_vision": {"yes"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("missing origin status %d", response.StatusCode)
	}

	response, body = f.post(t, f.server.URL, url.Values{"device": {"8k"}, "dolby_vision": {"no"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("invalid status %d", response.StatusCode)
	}
	if !strings.Contains(body, "Det valg findes ikke. Prøv igen.") {
		t.Fatal("invalid choice not explained")
	}
	saved, _ = f.viewers.lookup(f.liv.Token)
	if saved.Device != "hd" || saved.DolbyVision != "no" {
		t.Fatalf("invalid choice changed the viewer: %+v", saved)
	}
}

func TestPortalGuestPassAndUnknownTokenCannotOpenMinSide(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	soon := time.Now().Add(time.Hour)
	guest, err := viewers.add("Gæst", "kids", &soon)
	if err != nil {
		t.Fatal(err)
	}
	server := newTeenKidsServerWith(t, viewers)
	page := server.URL + "/" + guest.Token + "/" + portalSegment
	response, body := get(t, page)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("active pass status %d", response.StatusCode)
	}
	if !strings.Contains(body, "gæstepas") {
		t.Fatal("page does not mention the guest pass")
	}

	past := time.Now().Add(-time.Minute)
	if _, err := viewers.update("Gæst", nil, nil, nil, nil, nil, &past); err != nil {
		t.Fatal(err)
	}
	response, _ = get(t, page)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("ended pass status %d", response.StatusCode)
	}

	response, _ = get(t, server.URL+"/ukendt-token/"+portalSegment)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown token status %d", response.StatusCode)
	}
}
