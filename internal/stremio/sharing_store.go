package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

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
