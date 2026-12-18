package main

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
	"github.com/media-manager/media-manager/internal/settings"
	"github.com/media-manager/media-manager/internal/stremio"
)

// pgSupportBackend stores problem reports from Min side in PostgreSQL.
type pgSupportBackend struct{ store *postgres.Store }

func (b pgSupportBackend) Report(ctx context.Context, report stremio.SupportReport) (string, error) {
	ticket, err := b.store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		ViewerID: report.ViewerID, Viewer: report.Viewer, Profile: report.Profile, SessionID: report.SessionID,
		Title: report.Title, IMDb: report.IMDb, Kind: report.Kind, Season: report.Season, Episode: report.Episode,
		Category: report.Category, Message: report.Message, Telemetry: report.Telemetry,
	}, time.Now())
	if errors.Is(err, streamingstore.ErrSupportTicketLimit) {
		return "", stremio.ErrSupportLimit
	}
	if err != nil {
		return "", err
	}
	return ticket.ID.String(), nil
}

func (b pgSupportBackend) AddAction(ctx context.Context, ticketID string, action stremio.SupportAction, reply string) error {
	id, err := uuid.Parse(ticketID)
	if err != nil {
		return err
	}
	_, err = b.store.AddSupportAction(ctx, id, streamingstore.SupportAction{
		ID: action.ID, Kind: action.Kind, Status: action.Status, Release: action.Release, ReleaseKey: action.ReleaseKey,
		ScopeKey: action.ScopeKey, ScopeKind: action.ScopeKind, ScopeIMDb: action.ScopeIMDb, ScopeTitle: action.ScopeTitle,
		Detail: action.Detail, UndoKey: action.UndoKey, CreatedAt: action.CreatedAt, UndoneAt: action.UndoneAt,
	}, reply, time.Now())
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
		entry := stremio.ReleaseBan{Key: ban.TitleKey, ReleaseKey: ban.ReleaseKey, Release: ban.ReleaseTitle, Reason: ban.Reason, CreatedAt: ban.CreatedAt}
		if ban.ScopeKind != "" || ban.ScopeIMDb != "" {
			entry.Scope = &stremio.ReleaseBanScope{Kind: ban.ScopeKind, IMDb: ban.ScopeIMDb, Title: ban.ScopeTitle}
		}
		out = append(out, entry)
	}
	return out, nil
}

func (b pgReleaseBanBackend) Add(ctx context.Context, ban stremio.ReleaseBan) error {
	stored := streamingstore.ReleaseBan{TitleKey: ban.Key, ReleaseKey: ban.ReleaseKey, ReleaseTitle: ban.Release, Reason: ban.Reason}
	if ban.Scope != nil {
		stored.ScopeKind, stored.ScopeIMDb, stored.ScopeTitle = ban.Scope.Kind, ban.Scope.IMDb, ban.Scope.Title
	}
	return b.store.AddReleaseBan(ctx, stored, time.Now())
}

func (b pgReleaseBanBackend) Remove(ctx context.Context, key string) error {
	return b.store.RemoveReleaseBan(ctx, key)
}

// pgReleaseFailureBackend stores title-scoped releases that did not start.
type pgReleaseFailureBackend struct{ store *postgres.Store }

func (b pgReleaseFailureBackend) List(ctx context.Context, now time.Time) ([]stremio.ReleaseFailure, error) {
	failures, err := b.store.ReleaseFailures(ctx, now)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.ReleaseFailure, 0, len(failures))
	for _, failure := range failures {
		out = append(out, stremio.ReleaseFailure{
			ScopeKey: failure.ScopeKey, ReleaseKey: failure.ReleaseKey, Release: failure.ReleaseTitle,
			ScopeKind: failure.ScopeKind, ScopeIMDb: failure.ScopeIMDb, ScopeTitle: failure.ScopeTitle,
			Reason: failure.Reason, RecordedAt: failure.RecordedAt, ExpiresAt: failure.ExpiresAt,
		})
	}
	return out, nil
}

func (b pgReleaseFailureBackend) Add(ctx context.Context, failure stremio.ReleaseFailure) error {
	return b.store.AddReleaseFailure(ctx, streamingstore.ReleaseFailure{
		ScopeKey: failure.ScopeKey, ReleaseKey: failure.ReleaseKey, ReleaseTitle: failure.Release,
		ScopeKind: failure.ScopeKind, ScopeIMDb: failure.ScopeIMDb, ScopeTitle: failure.ScopeTitle,
		Reason: failure.Reason, RecordedAt: failure.RecordedAt, ExpiresAt: failure.ExpiresAt,
	}, time.Now())
}

func (b pgReleaseFailureBackend) Remove(ctx context.Context, scopeKey, releaseKey string) error {
	return b.store.RemoveReleaseFailure(ctx, scopeKey, releaseKey)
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

func (b pgMeasurementInsightsBackend) ReleaseGroupReliability(ctx context.Context) ([]stremio.ReleaseGroupReliability, error) {
	groups, err := b.store.ReleaseGroupReliability(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.ReleaseGroupReliability, 0, len(groups))
	for _, group := range groups {
		out = append(out, stremio.ReleaseGroupReliability{Name: group.Name, Measured: group.Measured, Unreadable: group.Unreadable, Rank: group.Rank})
	}
	return out, nil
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
	for _, group := range insights.ReliabilityGroups {
		out.Reliability = append(out.Reliability, stremio.ReleaseGroupReliability{Name: group.Name, Measured: group.Measured, Unreadable: group.Unreadable, Rank: group.Rank})
	}
	return out, nil
}

// pgLanePauseBackend reads the owner's paused background lanes from
// runtime_settings so the addon schedulers skip paused lanes at once and
// across restarts.
type pgLanePauseBackend struct{ store *postgres.Store }

func (b pgLanePauseBackend) LanePaused(ctx context.Context, lane string) (bool, error) {
	return settings.LanePaused(ctx, b.store, lane)
}
