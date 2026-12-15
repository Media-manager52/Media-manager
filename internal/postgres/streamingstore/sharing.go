package streamingstore

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"uuid"
)

// ViewerSharingAlert is one personal link seen streaming from two different
// public IP addresses at the same time.
type ViewerSharingAlert struct {
	ViewerID  string
	Viewer    string
	Profile   string
	Addresses []string
	Titles    []string
	FirstSeen time.Time
	LastSeen  time.Time
}

var ErrSharingAlertInvalid = errors.New("a sharing alert needs a viewer, two public addresses and a profile")

func normalizeSharingAlert(alert ViewerSharingAlert) (ViewerSharingAlert, error) {
	alert.Viewer = strings.TrimSpace(alert.Viewer)
	alert.Addresses = cleanSharingValues(alert.Addresses, 16)
	alert.Titles = cleanSharingValues(alert.Titles, 16)
	if alert.ViewerID == "" || alert.Viewer == "" || len([]rune(alert.Viewer)) > 40 || len(alert.Addresses) < 2 || len(alert.Addresses) > 16 {
		return ViewerSharingAlert{}, ErrSharingAlertInvalid
	}
	if alert.Profile != "kids" {
		alert.Profile = "main"
	}
	if alert.FirstSeen.IsZero() {
		alert.FirstSeen = time.Now().UTC()
	}
	if alert.LastSeen.IsZero() || alert.LastSeen.Before(alert.FirstSeen) {
		alert.LastSeen = alert.FirstSeen
	}
	alert.FirstSeen, alert.LastSeen = alert.FirstSeen.UTC(), alert.LastSeen.UTC()
	return alert, nil
}

func cleanSharingValues(values []string, limit int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 200 || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
		if len(out) == limit {
			break
		}
	}
	sort.Strings(out)
	return out
}

// SaveViewerSharingAlert records or refreshes a sharing alert.
func (store *Streaming) SaveViewerSharingAlert(ctx context.Context, alert ViewerSharingAlert) error {
	alert, err := normalizeSharingAlert(alert)
	if err != nil {
		return err
	}
	if _, err := uuid.Parse(alert.ViewerID); err != nil {
		return ErrSharingAlertInvalid
	}
	_, err = store.Pool.Exec(ctx, `INSERT INTO streaming_viewer_sharing_alerts(viewer_id, viewer, profile, addresses, titles, first_seen, last_seen)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (viewer_id) DO UPDATE SET
			viewer=EXCLUDED.viewer, profile=EXCLUDED.profile, addresses=EXCLUDED.addresses, titles=EXCLUDED.titles,
			first_seen=LEAST(streaming_viewer_sharing_alerts.first_seen, EXCLUDED.first_seen),
			last_seen=GREATEST(streaming_viewer_sharing_alerts.last_seen, EXCLUDED.last_seen)`,
		alert.ViewerID, alert.Viewer, alert.Profile, alert.Addresses, alert.Titles, alert.FirstSeen, alert.LastSeen)
	return err
}

// ClearViewerSharingAlerts removes the alert after a new address was made.
func (store *Streaming) ClearViewerSharingAlerts(ctx context.Context, viewerID string) error {
	if _, err := uuid.Parse(viewerID); err != nil {
		return nil
	}
	_, err := store.Pool.Exec(ctx, `DELETE FROM streaming_viewer_sharing_alerts WHERE viewer_id=$1::uuid`, viewerID)
	return err
}

// LoadViewerSharingAlerts returns the active alerts, newest first.
func (store *Streaming) LoadViewerSharingAlerts(ctx context.Context) ([]ViewerSharingAlert, error) {
	rows, err := store.Pool.Query(ctx, `SELECT viewer_id::text, viewer, profile, addresses, titles, first_seen, last_seen
		FROM streaming_viewer_sharing_alerts ORDER BY last_seen DESC, viewer_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alerts := []ViewerSharingAlert{}
	for rows.Next() {
		var alert ViewerSharingAlert
		if err := rows.Scan(&alert.ViewerID, &alert.Viewer, &alert.Profile, &alert.Addresses, &alert.Titles, &alert.FirstSeen, &alert.LastSeen); err != nil {
			return nil, err
		}
		alerts = append(alerts, alert)
	}
	return alerts, rows.Err()
}
