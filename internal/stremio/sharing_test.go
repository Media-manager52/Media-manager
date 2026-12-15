package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func startSharingTestSession(tracker *playbackTracker, key string, viewer requestViewer, address string) {
	req := httptest.NewRequest(http.MethodGet, "/usenet/test", nil)
	req.RemoteAddr = address + ":1234"
	req.Header.Set("User-Agent", "Nuvio")
	report := tracker.begin(key, viewer, playbackInfo{Kind: "movie", Title: "Frost", IMDb: "tt0000001", Source: "Usenet", SizeBytes: 500 << 20}, req, 0)
	report(2<<20, true)
}

func TestSharingAlertRecordsOnePersonalLinkFromTwoPublicAddresses(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}
	startSharingTestSession(tracker, "main|Thor|one", viewer, "203.0.113.5")
	if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("one address alerted: %+v", alerts)
	}
	startSharingTestSession(tracker, "main|Thor|two", viewer, "198.51.100.7")
	alerts := tracker.SharingAlerts()
	if len(alerts) != 1 {
		t.Fatalf("alerts = %+v, want one", alerts)
	}
	got := alerts[0]
	if got.ViewerID != viewer.ID || got.Viewer != "Thor" || got.Profile != "main" || len(got.Addresses) != 2 || got.Titles[0] != "Frost" {
		t.Fatalf("alert = %+v", got)
	}

	tracker.resolveSharing(viewer.ID, viewer.Name)
	if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("after new address alert returned: %+v", alerts)
	}
	now = now.Add(time.Minute)
	startSharingTestSession(tracker, "main|Thor|three", viewer, "203.0.113.5")
	startSharingTestSession(tracker, "main|Thor|four", viewer, "198.51.100.7")
	if alerts := tracker.SharingAlerts(); len(alerts) != 1 || !alerts[0].FirstSeen.Equal(now) {
		t.Fatalf("new overlap after rotation = %+v", alerts)
	}
}

func TestSharingAlertIgnoresSamePlacePrivateAddressesAndSharedLink(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		first    requestViewer
		second   requestViewer
		address1 string
		address2 string
	}{
		{name: "same public address", first: requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}, second: requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}, address1: "203.0.113.5", address2: "::ffff:203.0.113.5"},
		{name: "home addresses", first: requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}, second: requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}, address1: "192.168.1.10", address2: "10.0.0.7"},
		{name: "two personal links", first: requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}, second: requestViewer{ID: "22222222-2222-4222-8222-222222222222", Name: "Freja", Profile: "main"}, address1: "203.0.113.5", address2: "198.51.100.7"},
		{name: "shared link", first: requestViewer{Profile: "main"}, second: requestViewer{Profile: "main"}, address1: "203.0.113.5", address2: "198.51.100.7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
			tracker.now = func() time.Time { return now }
			startSharingTestSession(tracker, "first", tc.first, tc.address1)
			startSharingTestSession(tracker, "second", tc.second, tc.address2)
			if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
				t.Fatalf("unexpected alert: %+v", alerts)
			}
		})
	}
}

func TestSharingAlertPersistsAndIgnoresOldStreams(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	path := filepath.Join(dir, "playback-history.json")
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}
	startSharingTestSession(tracker, "one", viewer, "203.0.113.5")
	startSharingTestSession(tracker, "two", viewer, "198.51.100.7")
	if alerts := tracker.SharingAlerts(); len(alerts) != 1 {
		t.Fatalf("alerts = %+v", alerts)
	}
	reloaded := newPlaybackTracker(path)
	if alerts := reloaded.SharingAlerts(); len(alerts) != 1 || alerts[0].Viewer != "Thor" {
		t.Fatalf("reloaded alerts = %+v", alerts)
	}

	// A look from hours ago is not a simultaneous stream.
	oldNow := now.Add(-3 * time.Hour)
	other := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
	other.now = func() time.Time { return oldNow }
	startSharingTestSession(other, "old", viewer, "203.0.113.5")
	other.now = func() time.Time { return now }
	startSharingTestSession(other, "now", viewer, "198.51.100.7")
	if alerts := other.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("old look triggered sharing: %+v", alerts)
	}
}

type memorySharingBackend struct {
	mu      sync.Mutex
	alerts  map[string]ViewerSharingAlert
	cleared []string
}

func (m *memorySharingBackend) LoadSharingAlerts(context.Context) ([]ViewerSharingAlert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ViewerSharingAlert, 0, len(m.alerts))
	for _, alert := range m.alerts {
		out = append(out, alert)
	}
	return out, nil
}

func (m *memorySharingBackend) SaveSharingAlert(_ context.Context, alert ViewerSharingAlert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.alerts == nil {
		m.alerts = map[string]ViewerSharingAlert{}
	}
	m.alerts[alert.ViewerID] = alert
	return nil
}

func (m *memorySharingBackend) ClearSharingAlerts(_ context.Context, viewerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.alerts, viewerID)
	m.cleared = append(m.cleared, viewerID)
	return nil
}

func TestSharingAlertsLoadSaveAndClearThroughBackend(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	oldID := "11111111-1111-4111-8111-111111111111"
	newID := "22222222-2222-4222-8222-222222222222"
	backend := &memorySharingBackend{alerts: map[string]ViewerSharingAlert{
		oldID: {ViewerID: oldID, Viewer: "Thor", Profile: "main", Addresses: []string{"198.51.100.7", "203.0.113.5"}, FirstSeen: now, LastSeen: now},
	}}
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	if err := tracker.configureSharing(context.Background(), backend); err != nil {
		t.Fatal(err)
	}
	if alerts := tracker.SharingAlerts(); len(alerts) != 1 || alerts[0].Viewer != "Thor" {
		t.Fatalf("loaded alerts = %+v", alerts)
	}
	viewer := requestViewer{ID: newID, Name: "Freja", Profile: "main"}
	startSharingTestSession(tracker, "one", viewer, "203.0.113.5")
	startSharingTestSession(tracker, "two", viewer, "198.51.100.7")
	deadline := time.Now().Add(2 * time.Second)
	for {
		backend.mu.Lock()
		_, saved := backend.alerts[newID]
		backend.mu.Unlock()
		if saved {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("new alert was not saved to the backend")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tracker.resolveSharing(newID, viewer.Name)
	deadline = time.Now().Add(2 * time.Second)
	for {
		backend.mu.Lock()
		_, stillThere := backend.alerts[newID]
		backend.mu.Unlock()
		if !stillThere {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rotated alert was not cleared in the backend")
		}
		time.Sleep(10 * time.Millisecond)
	}
	backend.mu.Lock()
	cleared := append([]string(nil), backend.cleared...)
	backend.mu.Unlock()
	if len(cleared) != 1 || cleared[0] != newID {
		t.Fatalf("cleared = %v", cleared)
	}
	tracker.flush()
}

func TestNormalizePublicClientAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"203.0.113.5":        "203.0.113.5",
		"[2001:db8::10]:443": "2001:db8::10",
		"::ffff:203.0.113.5": "203.0.113.5",
		"192.168.1.20":       "",
		"10.2.3.4:8000":      "",
		"100.64.1.1":         "",
		"127.0.0.1":          "",
		"169.254.20.1":       "",
		"fe80::1%eth0":       "",
		"fd00::1":            "",
		"":                   "",
		"not-an-address":     "",
	} {
		if got := normalizePublicClientAddress(raw); got != want {
			t.Errorf("normalizePublicClientAddress(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSharingAlertWorksForLegacyFileBackedViewerNames(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{Name: "Thor", Profile: "main"}
	startSharingTestSession(tracker, "one", viewer, "203.0.113.5")
	startSharingTestSession(tracker, "two", viewer, "198.51.100.7")
	alerts := tracker.SharingAlerts()
	if len(alerts) != 1 || alerts[0].Viewer != "Thor" {
		t.Fatalf("alerts = %+v", alerts)
	}
	tracker.resolveSharing("", "Thor")
	if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("after rotation = %+v", alerts)
	}
}

func TestPlaybackRequestKeyKeepsPublicAddressesOnOnePersonalLinkApart(t *testing.T) {
	viewer := requestViewer{Name: "Thor", Profile: "main"}
	first := httptest.NewRequest(http.MethodGet, "/play/a", nil)
	first.RemoteAddr = "203.0.113.5:1234"
	second := httptest.NewRequest(http.MethodGet, "/play/a", nil)
	second.RemoteAddr = "198.51.100.7:1234"
	if a, b := playbackRequestKey(viewer, "play/a", first), playbackRequestKey(viewer, "play/a", second); a == b {
		t.Fatalf("two public addresses shared a personal session key: %s", a)
	}
	shared1 := httptest.NewRequest(http.MethodGet, "/play/a", nil)
	shared1.RemoteAddr = "203.0.113.5:1234"
	shared2 := httptest.NewRequest(http.MethodGet, "/play/a", nil)
	shared2.RemoteAddr = "198.51.100.7:1234"
	if a, b := playbackRequestKey(requestViewer{Profile: "main"}, "play/a", shared1), playbackRequestKey(requestViewer{Profile: "main"}, "play/a", shared2); a != b {
		t.Fatalf("shared link addresses got separate keys: %s != %s", a, b)
	}
}

func TestSharingAlertKeepsOnlyPublicAddressesInOneNotice(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback-history.json"))
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{ID: "11111111-1111-4111-8111-111111111111", Name: "Thor", Profile: "main"}
	startSharingTestSession(tracker, "home", viewer, "192.168.1.20")
	startSharingTestSession(tracker, "laptop", viewer, "10.0.0.7")
	if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("household addresses alerted: %+v", alerts)
	}
	startSharingTestSession(tracker, "cabin", viewer, "203.0.113.5")
	if alerts := tracker.SharingAlerts(); len(alerts) != 0 {
		t.Fatalf("one public address plus household alerted: %+v", alerts)
	}
	startSharingTestSession(tracker, "travel", viewer, "[2001:db8::10]")
	alerts := tracker.SharingAlerts()
	if len(alerts) != 1 {
		t.Fatalf("alerts = %+v, want one", alerts)
	}
	if len(alerts[0].Addresses) != 2 || alerts[0].Addresses[0] != "2001:db8::10" || alerts[0].Addresses[1] != "203.0.113.5" {
		t.Fatalf("addresses = %v, want only the public ones", alerts[0].Addresses)
	}
}

func TestSharingResolveClearsOnlyThatViewerThroughBackend(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	thorID := "11111111-1111-4111-8111-111111111111"
	frejaID := "22222222-2222-4222-8222-222222222222"
	backend := &memorySharingBackend{}
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	if err := tracker.configureSharing(context.Background(), backend); err != nil {
		t.Fatal(err)
	}
	thor := requestViewer{ID: thorID, Name: "Thor", Profile: "main"}
	freja := requestViewer{ID: frejaID, Name: "Freja", Profile: "main"}
	startSharingTestSession(tracker, "thor-one", thor, "203.0.113.5")
	startSharingTestSession(tracker, "thor-two", thor, "198.51.100.7")
	startSharingTestSession(tracker, "freja-one", freja, "203.0.113.5")
	startSharingTestSession(tracker, "freja-two", freja, "198.51.100.7")
	if alerts := tracker.SharingAlerts(); len(alerts) != 2 {
		t.Fatalf("alerts = %+v, want two", alerts)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		backend.mu.Lock()
		_, thorSaved := backend.alerts[thorID]
		_, frejaSaved := backend.alerts[frejaID]
		backend.mu.Unlock()
		if thorSaved && frejaSaved {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("both alerts were not saved to the backend")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tracker.resolveSharing(thor.ID, thor.Name)
	if alerts := tracker.SharingAlerts(); len(alerts) != 1 || alerts[0].ViewerID != frejaID {
		t.Fatalf("after resolving one viewer = %+v, want only Freja", alerts)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		backend.mu.Lock()
		_, thorStillThere := backend.alerts[thorID]
		_, frejaStillThere := backend.alerts[frejaID]
		backend.mu.Unlock()
		if !thorStillThere && frejaStillThere {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("only the rotated viewer's alert should be cleared in the backend")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tracker.flush()
}
