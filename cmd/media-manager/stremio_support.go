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

// pgWatchlistBackend stores Min liste in PostgreSQL.
type pgWatchlistBackend struct{ store *postgres.Store }

func (b pgWatchlistBackend) Add(ctx context.Context, viewerID string, item stremio.WatchItem) error {
	err := b.store.AddWatchlistItem(ctx, viewerID, streamingstore.WatchlistItem{IMDb: item.IMDb, Kind: item.Kind, Title: item.Title, Poster: item.Poster, Year: item.Year}, time.Now())
	if errors.Is(err, streamingstore.ErrWatchlistFull) {
		return stremio.ErrWatchlistFull
	}
	return err
}

func (b pgWatchlistBackend) Remove(ctx context.Context, viewerID, imdb string) error {
	return b.store.RemoveWatchlistItem(ctx, viewerID, imdb)
}

func (b pgWatchlistBackend) List(ctx context.Context, viewerID string) ([]stremio.WatchItem, error) {
	items, err := b.store.Watchlist(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.WatchItem, 0, len(items))
	for _, item := range items {
		out = append(out, stremio.WatchItem{IMDb: item.IMDb, Kind: item.Kind, Title: item.Title, Poster: item.Poster, Year: item.Year, AddedAt: item.AddedAt})
	}
	return out, nil
}

func (b pgWatchlistBackend) ProfileTitles(ctx context.Context, profile string, limit int) ([]stremio.WatchItem, error) {
	items, err := b.store.ProfileWatchlistTitles(ctx, profile, limit)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.WatchItem, 0, len(items))
	for _, item := range items {
		out = append(out, stremio.WatchItem{IMDb: item.IMDb, Kind: item.Kind, Title: item.Title, AddedAt: item.AddedAt})
	}
	return out, nil
}

// pgReleaseBanBackend stores the owner's Nuvio/Stremio release bans.
type pgReleaseBanBackend struct{ store *postgres.Store }

func (b pgReleaseBanBackend) List(ctx context.Context) ([]stremio.ReleaseBan, error) {
	bans, err := b.store.ReleaseBans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.ReleaseBan, 0, len(bans))
	for _, ban := range bans {
		out = append(out, stremio.ReleaseBan{Key: ban.TitleKey, Release: ban.ReleaseTitle, Reason: ban.Reason, CreatedAt: ban.CreatedAt})
	}
	return out, nil
}

func (b pgReleaseBanBackend) Add(ctx context.Context, ban stremio.ReleaseBan) error {
	return b.store.AddReleaseBan(ctx, streamingstore.ReleaseBan{TitleKey: ban.Key, ReleaseTitle: ban.Release, Reason: ban.Reason}, time.Now())
}

func (b pgReleaseBanBackend) Remove(ctx context.Context, key string) error {
	return b.store.RemoveReleaseBan(ctx, key)
}

// pgMeasurementInsightsBackend reads measured upload statistics from
// PostgreSQL for smarter exploring. The owner's Klargøring page reads the same
// data directly from the store through the HTTP API.
type pgMeasurementInsightsBackend struct{ store *postgres.Store }

func newPGMeasurementInsightsBackend(store *postgres.Store) stremio.MeasurementInsightsBackend {
	if store == nil {
		return nil
	}
	return pgMeasurementInsightsBackend{store: store}
}

func (b pgMeasurementInsightsBackend) MeasurementInsights(ctx context.Context) (stremio.MeasurementInsights, error) {
	insights, err := b.store.MeasurementInsights(ctx)
	if err != nil {
		return stremio.MeasurementInsights{}, err
	}
	out := stremio.MeasurementInsights{}
	for _, group := range insights.Groups {
		out.Groups = append(out.Groups, stremio.ReleaseGroupInsight{Name: group.Name, Measured: group.Measured, DanishAudio: group.DanishAudio})
	}
	return out, nil
}
