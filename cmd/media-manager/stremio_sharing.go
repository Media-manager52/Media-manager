package main

import (
	"context"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

// pgSharingBackend stores gentle personal-link sharing alerts in PostgreSQL.
type pgSharingBackend struct{ store *postgres.Store }

func (b pgSharingBackend) LoadSharingAlerts(ctx context.Context) ([]stremio.ViewerSharingAlert, error) {
	rows, err := b.store.LoadViewerSharingAlerts(ctx)
	if err != nil {
		return nil, err
	}
	alerts := make([]stremio.ViewerSharingAlert, 0, len(rows))
	for _, row := range rows {
		alerts = append(alerts, stremio.ViewerSharingAlert{
			ViewerID: row.ViewerID, Viewer: row.Viewer, Profile: row.Profile,
			Addresses: row.Addresses, Titles: row.Titles, FirstSeen: row.FirstSeen, LastSeen: row.LastSeen,
		})
	}
	return alerts, nil
}

func (b pgSharingBackend) SaveSharingAlert(ctx context.Context, alert stremio.ViewerSharingAlert) error {
	return b.store.SaveViewerSharingAlert(ctx, postgres.ViewerSharingAlert{
		ViewerID: alert.ViewerID, Viewer: alert.Viewer, Profile: alert.Profile,
		Addresses: alert.Addresses, Titles: alert.Titles, FirstSeen: alert.FirstSeen, LastSeen: alert.LastSeen,
	})
}

func (b pgSharingBackend) ClearSharingAlerts(ctx context.Context, viewerID string) error {
	return b.store.ClearViewerSharingAlerts(ctx, viewerID)
}
