package main

import (
	"context"
	"errors"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
	"github.com/media-manager/media-manager/internal/stremio"
)

// pgSupportBackend stores problem reports from Min side in PostgreSQL.
type pgSupportBackend struct{ store *postgres.Store }

func (b pgSupportBackend) Report(ctx context.Context, report stremio.SupportReport) error {
	_, err := b.store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		ViewerID: report.ViewerID, Viewer: report.Viewer, Profile: report.Profile, SessionID: report.SessionID,
		Title: report.Title, IMDb: report.IMDb, Kind: report.Kind, Season: report.Season, Episode: report.Episode,
		Category: report.Category, Message: report.Message, Telemetry: report.Telemetry,
	}, time.Now())
	if errors.Is(err, streamingstore.ErrSupportTicketLimit) {
		return stremio.ErrSupportLimit
	}
	return err
}

func (b pgSupportBackend) ForViewer(ctx context.Context, viewerID, viewer, profile string) ([]stremio.SupportStatus, error) {
	tickets, err := b.store.ListViewerSupportTickets(ctx, viewerID, viewer, profile, 20)
	if err != nil {
		return nil, err
	}
	statuses := make([]stremio.SupportStatus, 0, len(tickets))
	for _, ticket := range tickets {
		statuses = append(statuses, stremio.SupportStatus{
			Title: ticket.Title, Category: ticket.Category, Status: ticket.Status, Reply: ticket.Reply,
			Season: ticket.Season, Episode: ticket.Episode, CreatedAt: ticket.CreatedAt,
		})
	}
	return statuses, nil
}
