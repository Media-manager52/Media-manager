package main

import (
	"context"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

type pgPlaybackBackend struct {
	store *postgres.Store
}

func newPGPlaybackBackend(store *postgres.Store) stremio.PlaybackBackend {
	if store == nil {
		return nil
	}
	return &pgPlaybackBackend{store: store}
}

func playbackRecordFromSession(s stremio.PlaybackSession) postgres.PlaybackHistoryRecord {
	id, err := uuid.Parse(s.RecordID)
	if err != nil {
		id = uuid.NewV7()
	}
	var ttfb *int64
	if s.TTFBMs > 0 {
		v := s.TTFBMs
		ttfb = &v
	}
	return postgres.PlaybackHistoryRecord{
		ID:         id,
		SessionKey: s.ID,
		ViewerID:   s.ViewerID, Viewer: s.Viewer,
		Profile:         s.Profile,
		Kind:            s.Kind,
		Title:           s.Title,
		Year:            s.Year,
		Season:          s.Season,
		Episode:         s.Episode,
		IMDb:            s.IMDb,
		Poster:          s.Poster,
		Release:         s.Release,
		Source:          s.Source,
		Indexer:         s.Indexer,
		Quality:         s.Quality,
		SizeBytes:       s.SizeBytes,
		PositionBytes:   s.PositionBytes,
		DurationSeconds: s.DurationSeconds,
		BytesSent:       s.BytesSent,
		PeakBPS:         s.PeakBitsPerSecond,
		TTFBMs:          ttfb,
		State:           s.State,
		FailureCode:     s.FailureCode,
		Device:          s.Device,
		Address:         s.Address,
		StartedAt:       s.StartedAt,
		LastActivity:    s.LastActivity,
		EndedAt:         s.EndedAt,
	}
}

func playbackSessionFromRecord(r postgres.PlaybackHistoryRecord) stremio.PlaybackSession {
	var ttfb int64
	if r.TTFBMs != nil {
		ttfb = *r.TTFBMs
	}
	return stremio.PlaybackSession{
		RecordID: r.ID.String(),
		ID:       r.SessionKey,
		ViewerID: r.ViewerID, Viewer: r.Viewer,
		Profile:           r.Profile,
		Kind:              r.Kind,
		Title:             r.Title,
		Year:              r.Year,
		Season:            r.Season,
		Episode:           r.Episode,
		IMDb:              r.IMDb,
		Poster:            r.Poster,
		Release:           r.Release,
		Source:            r.Source,
		Indexer:           r.Indexer,
		Quality:           r.Quality,
		SizeBytes:         r.SizeBytes,
		PositionBytes:     r.PositionBytes,
		DurationSeconds:   r.DurationSeconds,
		BytesSent:         r.BytesSent,
		PeakBitsPerSecond: r.PeakBPS,
		TTFBMs:            ttfb,
		State:             r.State,
		FailureCode:       r.FailureCode,
		Device:            r.Device,
		Address:           r.Address,
		StartedAt:         r.StartedAt,
		LastActivity:      r.LastActivity,
		EndedAt:           r.EndedAt,
	}
}

func (b *pgPlaybackBackend) LoadHistory(ctx context.Context, since time.Time, limit int) ([]stremio.PlaybackSession, error) {
	records, err := b.store.ListStreamingPlaybackHistory(ctx, since, limit)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.PlaybackSession, 0, len(records))
	for _, rec := range records {
		out = append(out, playbackSessionFromRecord(rec))
	}
	return out, nil
}

func (b *pgPlaybackBackend) ImportLegacyHistory(ctx context.Context, sessions []stremio.PlaybackSession) (int, bool, error) {
	records := make([]postgres.PlaybackHistoryRecord, 0, len(sessions))
	for _, s := range sessions {
		records = append(records, playbackRecordFromSession(s))
	}
	return b.store.ImportLegacyPlaybackHistory(ctx, records, time.Now().UTC())
}

func (b *pgPlaybackBackend) UpsertHistory(ctx context.Context, session stremio.PlaybackSession) error {
	return b.store.UpsertStreamingPlaybackHistory(ctx, playbackRecordFromSession(session))
}

func (b *pgPlaybackBackend) RenameViewer(ctx context.Context, viewerID, _, newName string) (int, error) {
	return b.store.RenameStreamingPlaybackViewer(ctx, viewerID, newName)
}

func (b *pgPlaybackBackend) ClearSharedHistory(ctx context.Context) (int, error) {
	return b.store.DeleteSharedStreamingPlaybackHistory(ctx)
}

func (b *pgPlaybackBackend) PruneHistory(ctx context.Context, keepAfter time.Time, maxRows int) error {
	return b.store.PruneStreamingPlaybackHistory(ctx, keepAfter, maxRows)
}

type pgReleaseHealthBackend struct {
	store *postgres.Store
}

func newPGReleaseHealthBackend(store *postgres.Store) stremio.ReleaseHealthBackend {
	if store == nil {
		return nil
	}
	return &pgReleaseHealthBackend{store: store}
}

func (b *pgReleaseHealthBackend) Load(ctx context.Context, profile string, now time.Time) ([]stremio.ReleaseHealthEntry, error) {
	records, err := b.store.LoadStreamReleaseHealth(ctx, profile, now)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.ReleaseHealthEntry, 0, len(records))
	for _, rec := range records {
		out = append(out, stremio.ReleaseHealthEntry{
			Profile:      rec.Profile,
			HealthKey:    rec.HealthKey,
			Status:       rec.Status,
			Indexer:      rec.Indexer,
			ReleaseTitle: rec.ReleaseTitle,
			RecordedAt:   rec.RecordedAt,
			ExpiresAt:    rec.ExpiresAt,
		})
	}
	return out, nil
}

func (b *pgReleaseHealthBackend) ImportLegacy(ctx context.Context, profile string, entries []stremio.ReleaseHealthEntry) (int, bool, error) {
	records := make([]postgres.ReleaseHealthRecord, 0, len(entries))
	for _, e := range entries {
		records = append(records, postgres.ReleaseHealthRecord{
			Profile:      profile,
			HealthKey:    e.HealthKey,
			Status:       e.Status,
			Indexer:      e.Indexer,
			ReleaseTitle: e.ReleaseTitle,
			RecordedAt:   e.RecordedAt,
			ExpiresAt:    e.ExpiresAt,
		})
	}
	return b.store.ImportLegacyReleaseHealth(ctx, profile, records, time.Now().UTC())
}

func (b *pgReleaseHealthBackend) Upsert(ctx context.Context, entry stremio.ReleaseHealthEntry) error {
	return b.store.UpsertStreamReleaseHealth(ctx, postgres.ReleaseHealthRecord{
		Profile:      entry.Profile,
		HealthKey:    entry.HealthKey,
		Status:       entry.Status,
		Indexer:      entry.Indexer,
		ReleaseTitle: entry.ReleaseTitle,
		RecordedAt:   entry.RecordedAt,
		ExpiresAt:    entry.ExpiresAt,
	})
}

func (b *pgReleaseHealthBackend) Delete(ctx context.Context, profile, healthKey string) error {
	return b.store.DeleteStreamReleaseHealth(ctx, profile, healthKey)
}

type pgLimitRefusalBackend struct {
	store *postgres.Store
}

func (b pgLimitRefusalBackend) RecordStreamLimitRefusal(ctx context.Context, viewer string, at time.Time) error {
	return b.store.RecordStreamLimitRefusal(ctx, viewer, at)
}
