package stremio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ViewerSharingAlert records that one personal link streamed from two public
// addresses at the same time. It is a gentle hint for the owner, never a
// block: the addon keeps playing while the owner decides whether to make a
// new address.
type ViewerSharingAlert struct {
	ViewerID  string    `json:"viewer_id"`
	Viewer    string    `json:"viewer"`
	Profile   string    `json:"profile"`
	Addresses []string  `json:"addresses"`
	Titles    []string  `json:"titles,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// SharingBackend persists sharing alerts in PostgreSQL when wired. The
// tracker falls back to sharing-alerts.json in the addon data folder.
type SharingBackend interface {
	LoadSharingAlerts(ctx context.Context) ([]ViewerSharingAlert, error)
	SaveSharingAlert(ctx context.Context, alert ViewerSharingAlert) error
	ClearSharingAlerts(ctx context.Context, viewerID string) error
}

const (
	sharingAddressLimit = 8
	sharingTitleLimit   = 6
	sharingWriteEvery   = time.Minute
)

type sharingPersistOp struct {
	alert   *ViewerSharingAlert
	clearID string
}

type sharingPersistQueue = persistQueue[sharingPersistOp]

func newSharingPersistQueue(backend SharingBackend) *sharingPersistQueue {
	return newPersistQueue("sharing-alerts", func(ctx context.Context, op sharingPersistOp) error {
		if op.alert != nil {
			return backend.SaveSharingAlert(ctx, *op.alert)
		}
		if op.clearID != "" {
			return backend.ClearSharingAlerts(ctx, op.clearID)
		}
		return nil
	})
}

// sharingState is guarded by playbackTracker.mu, like the live sessions it
// inspects.
type sharingState struct {
	alerts map[string]ViewerSharingAlert
	writer *sharingPersistQueue
	loaded bool
	reset  map[string]time.Time
}

func (tracker *playbackTracker) configureSharing(ctx context.Context, backend SharingBackend) error {
	if tracker == nil || backend == nil {
		return nil
	}
	tracker.mu.Lock()
	tracker.sharing.writer = newSharingPersistQueue(backend)
	tracker.sharing.loaded = true
	tracker.mu.Unlock()
	alerts, err := backend.LoadSharingAlerts(ctx)
	if err != nil {
		// Detection still works in memory when the database is briefly
		// unavailable at start, and the first new alert retries persist.
		logf("sharing alerts could not be loaded: %v", err)
		return err
	}
	tracker.mu.Lock()
	if tracker.sharing.alerts == nil {
		tracker.sharing.alerts = map[string]ViewerSharingAlert{}
	}
	for _, alert := range alerts {
		alert = normalizeSharingAlert(alert)
		if key := sharingAlertKey(alert); key != "" {
			tracker.sharing.alerts[key] = alert
		}
	}
	tracker.mu.Unlock()
	return nil
}

func (tracker *playbackTracker) sharingFilePath() string {
	if tracker == nil || tracker.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(tracker.path), "sharing-alerts.json")
}

func (tracker *playbackTracker) loadSharingLocked() {
	state := &tracker.sharing
	if state.loaded {
		return
	}
	state.loaded = true
	if state.alerts == nil {
		state.alerts = map[string]ViewerSharingAlert{}
	}
	path := tracker.sharingFilePath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file struct {
		Alerts []ViewerSharingAlert `json:"alerts"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return
	}
	for _, alert := range file.Alerts {
		alert = normalizeSharingAlert(alert)
		if key := sharingAlertKey(alert); key != "" {
			state.alerts[key] = alert
		}
	}
}

func sharingAlertKey(alert ViewerSharingAlert) string {
	if alert.ViewerID != "" {
		return alert.ViewerID
	}
	if alert.Viewer == "" {
		return ""
	}
	return "name:" + strings.ToLower(alert.Viewer) + ":" + alert.Profile
}

func sharingViewerKey(view PlaybackSession) string {
	if view.ViewerID != "" {
		return view.ViewerID
	}
	if view.Viewer == "" {
		return ""
	}
	return "name:" + strings.ToLower(view.Viewer) + ":" + sessionProfile(view)
}

func normalizeSharingAlert(alert ViewerSharingAlert) ViewerSharingAlert {
	alert.Addresses = uniqueStrings(alert.Addresses, sharingAddressLimit)
	if len(alert.Addresses) > 0 {
		sort.Strings(alert.Addresses)
	}
	alert.Titles = uniqueStrings(alert.Titles, sharingTitleLimit)
	if len(alert.Titles) > 0 {
		sort.Strings(alert.Titles)
	}
	if alert.Profile != "kids" {
		alert.Profile = "main"
	}
	return alert
}

func uniqueStrings(values []string, limit int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
