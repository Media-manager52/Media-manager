package stremio

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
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

func sharingSessionActive(session *liveSession, now time.Time) bool {
	if session == nil || session.BytesSent < playbackMinimumBytes {
		return false
	}
	idle := now.Sub(session.LastActivity)
	if idle < 0 {
		idle = 0
	}
	return idle < playbackPlayingGrace
}

// normalizePublicClientAddress ignores household, loopback and carrier-NAT
// addresses: two devices behind one router are not two public places. Test
// networks stay usable as public fixtures, which is also how the playback
// tests describe remote viewers.
func normalizePublicClientAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	addr = addr.Unmap().WithZone("")
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return ""
	}
	if addr.Is4() {
		bytes := addr.As4()
		if bytes[0] == 0 || bytes[0] == 100 && bytes[1] >= 64 && bytes[1] <= 127 {
			return ""
		}
	}
	return addr.String()
}

// observeSharingLocked looks for two live streams on one personal link from
// different public addresses. It never changes or stops a stream.
func (tracker *playbackTracker) observeSharingLocked(now time.Time) {
	if tracker == nil {
		return
	}
	state := &tracker.sharing
	tracker.loadSharingLocked()
	if len(tracker.sessions) < 2 {
		return
	}
	if state.alerts == nil {
		state.alerts = map[string]ViewerSharingAlert{}
	}
	type observation struct {
		viewer, profile, viewerID string
		addresses                 []string
		titles                    []string
	}
	observations := map[string]*observation{}
	for _, session := range tracker.sessions {
		view := session.PlaybackSession
		viewerKey := sharingViewerKey(view)
		if viewerKey == "" || view.Viewer == "" || !sharingSessionActive(session, now) {
			continue
		}
		if reset, ok := state.reset[viewerKey]; ok && !view.StartedAt.After(reset) {
			continue
		}
		address := normalizePublicClientAddress(view.Address)
		if address == "" {
			continue
		}
		observed := observations[viewerKey]
		if observed == nil {
			observed = &observation{viewer: view.Viewer, profile: sessionProfile(view), viewerID: view.ViewerID}
			observations[viewerKey] = observed
		}
		observed.addresses = append(observed.addresses, address)
		if view.Title != "" {
			observed.titles = append(observed.titles, view.Title)
		}
	}
	for viewerKey, observed := range observations {
		addresses := uniqueStrings(observed.addresses, sharingAddressLimit)
		if len(addresses) < 2 {
			continue
		}
		titles := uniqueStrings(observed.titles, sharingTitleLimit)
		alert, exists := state.alerts[viewerKey]
		changed := !exists
		if !exists {
			alert = ViewerSharingAlert{
				ViewerID: observed.viewerID, Viewer: observed.viewer, Profile: observed.profile,
				Addresses: addresses, Titles: titles, FirstSeen: now.UTC(), LastSeen: now.UTC(),
			}
		} else {
			alert.Viewer, alert.Profile = observed.viewer, observed.profile
			beforeAddresses, beforeTitles := alert.Addresses, alert.Titles
			alert.Addresses = uniqueStrings(append(alert.Addresses, addresses...), sharingAddressLimit)
			alert.Titles = uniqueStrings(append(alert.Titles, titles...), sharingTitleLimit)
			if !equalStrings(alert.Addresses, beforeAddresses) || !equalStrings(alert.Titles, beforeTitles) {
				changed = true
			}
			if changed || now.Sub(alert.LastSeen) >= sharingWriteEvery {
				alert.LastSeen = now.UTC()
				changed = true
			}
		}
		alert = normalizeSharingAlert(alert)
		if !changed {
			continue
		}
		state.alerts[viewerKey] = alert
		tracker.saveSharingLocked(alert, "")
	}
}

func (tracker *playbackTracker) saveSharingLocked(alert ViewerSharingAlert, clearID string) {
	state := &tracker.sharing
	if state.writer != nil {
		op := sharingPersistOp{clearID: clearID}
		if clearID == "" {
			copyAlert := alert
			op.alert = &copyAlert
		}
		state.writer.enqueue(op)
		return
	}
	path := tracker.sharingFilePath()
	if path == "" {
		return
	}
	list := make([]ViewerSharingAlert, 0, len(state.alerts))
	for _, item := range state.alerts {
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].LastSeen.Equal(list[j].LastSeen) {
			return list[i].LastSeen.After(list[j].LastSeen)
		}
		return list[i].ViewerID < list[j].ViewerID
	})
	raw, err := json.Marshal(struct {
		Alerts []ViewerSharingAlert `json:"alerts"`
	}{list})
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	temporary := path + ".tmp"
	if os.WriteFile(temporary, raw, 0o600) == nil {
		_ = os.Rename(temporary, path)
	}
}

// SharingAlerts returns the owner-only list of personal links that streamed
// from two public addresses at the same time, newest first.
func (tracker *playbackTracker) SharingAlerts() []ViewerSharingAlert {
	if tracker == nil {
		return nil
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	tracker.observeSharingLocked(now)
	alerts := make([]ViewerSharingAlert, 0, len(tracker.sharing.alerts))
	for _, alert := range tracker.sharing.alerts {
		alerts = append(alerts, alert)
	}
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	sort.Slice(alerts, func(i, j int) bool {
		if !alerts[i].LastSeen.Equal(alerts[j].LastSeen) {
			return alerts[i].LastSeen.After(alerts[j].LastSeen)
		}
		return alerts[i].ViewerID < alerts[j].ViewerID
	})
	return alerts
}

// resolveSharing forgets an alert after its link was rotated. Streams that
// started on the old link do not immediately trigger the same alert again.
func (tracker *playbackTracker) resolveSharing(viewerID, viewerName string) {
	if tracker == nil || viewerID == "" && viewerName == "" {
		return
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadSharingLocked()
	if tracker.sharing.reset == nil {
		tracker.sharing.reset = map[string]time.Time{}
	}
	if viewerID != "" {
		tracker.sharing.reset[viewerID] = now
	}
	for key, alert := range tracker.sharing.alerts {
		match := viewerID != "" && alert.ViewerID == viewerID || alert.ViewerID == "" && viewerName != "" && strings.EqualFold(alert.Viewer, viewerName)
		if match {
			delete(tracker.sharing.alerts, key)
			tracker.sharing.reset[key] = now
			if alert.ViewerID != "" {
				tracker.saveSharingLocked(ViewerSharingAlert{}, alert.ViewerID)
			}
		}
	}
	tracker.mu.Unlock()
}

func (tracker *playbackTracker) renameSharingLocked(viewerID, oldName, newName string) {
	if tracker == nil || newName == "" {
		return
	}
	tracker.loadSharingLocked()
	for id, alert := range tracker.sharing.alerts {
		if viewerID != "" && id != viewerID || viewerID == "" && !strings.EqualFold(alert.Viewer, oldName) {
			continue
		}
		if alert.Viewer == newName {
			continue
		}
		alert.Viewer = newName
		delete(tracker.sharing.alerts, id)
		tracker.sharing.alerts[sharingAlertKey(alert)] = alert
		tracker.saveSharingLocked(alert, "")
	}
}
