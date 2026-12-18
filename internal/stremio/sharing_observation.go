package stremio

import (
	"net"
	"net/netip"
	"strings"
	"time"
)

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
