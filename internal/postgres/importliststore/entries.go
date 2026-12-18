package importliststore

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

// ImportListSeen is one title read from a list.
type ImportListSeen struct {
	MediaKind string
	TMDBID    int64
	IMDbID    string
	TVDBID    int64
	Title     string
	Year      int
	Rank      int
}

// RecordImportListRead stores what a read of the list found: new titles
// become pending, known titles get their latest name, rank and seen time.
// Titles no longer on the list are left as they are.
func (store *ImportLists) RecordImportListRead(ctx context.Context, id uuid.UUID, seen []ImportListSeen, now time.Time) (int, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer transaction.Rollback(ctx)
	if err := transaction.QueryRow(ctx, `SELECT id::text FROM import_lists WHERE id=$1 FOR UPDATE`, id.String()).Scan(new(string)); errors.Is(err, pgx.ErrNoRows) {
		return 0, dbcore.ErrNotFound
	} else if err != nil {
		return 0, err
	}
	added := 0
	for _, entry := range seen {
		if entry.MediaKind != "movie" && entry.MediaKind != "series" || entry.TMDBID <= 0 || strings.TrimSpace(entry.Title) == "" {
			continue
		}
		var imdb, tvdb, year any
		if entry.IMDbID != "" {
			imdb = entry.IMDbID
		}
		if entry.TVDBID > 0 {
			tvdb = entry.TVDBID
		}
		if entry.Year >= 1800 && entry.Year <= 9999 {
			year = int16(entry.Year)
		}
		var inserted bool
		if err := transaction.QueryRow(ctx, `INSERT INTO import_list_entries(import_list_id,media_kind,tmdb_id,imdb_id,tvdb_id,title,year,rank,state,first_seen_at,last_seen_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,'pending',$9,$9,$9)
			ON CONFLICT(import_list_id,media_kind,tmdb_id) DO UPDATE SET imdb_id=COALESCE(EXCLUDED.imdb_id,import_list_entries.imdb_id),tvdb_id=COALESCE(EXCLUDED.tvdb_id,import_list_entries.tvdb_id),
				title=EXCLUDED.title,year=COALESCE(EXCLUDED.year,import_list_entries.year),rank=EXCLUDED.rank,last_seen_at=EXCLUDED.last_seen_at
			RETURNING xmax=0`, id.String(), entry.MediaKind, entry.TMDBID, imdb, tvdb, entry.Title, year, max(entry.Rank, 0), now.UTC()).Scan(&inserted); err != nil {
			return 0, err
		}
		if inserted {
			added++
		}
	}
	return added, transaction.Commit(ctx)
}

const importListEntryColumns = `media_kind,tmdb_id,COALESCE(imdb_id,''),COALESCE(tvdb_id,0),title,COALESCE(year,0),rank,state,COALESCE(detail,''),media_id::text,attempts,first_seen_at,last_seen_at,updated_at`

func scanImportListEntry(row dbcore.RowScanner) (ImportListEntry, error) {
	var entry ImportListEntry
	var year int16
	var mediaText *string
	if err := row.Scan(&entry.MediaKind, &entry.TMDBID, &entry.IMDbID, &entry.TVDBID, &entry.Title, &year, &entry.Rank, &entry.State, &entry.Detail, &mediaText, &entry.Attempts, &entry.FirstSeenAt, &entry.LastSeenAt, &entry.UpdatedAt); err != nil {
		return ImportListEntry{}, err
	}
	entry.Year = int(year)
	entry.MediaID = parseOptionalUUID(mediaText)
	return entry, nil
}

// OpenImportListEntries returns titles still to be added: new ones first in
// list order, then ones that failed before.
func (store *ImportLists) OpenImportListEntries(ctx context.Context, id uuid.UUID, limit int) ([]ImportListEntry, error) {
	rows, err := store.Pool.Query(ctx, `SELECT `+importListEntryColumns+` FROM import_list_entries WHERE import_list_id=$1 AND state IN ('pending','failed') ORDER BY state='failed',rank,tmdb_id LIMIT $2`, id.String(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ImportListEntry{}
	for rows.Next() {
		entry, err := scanImportListEntry(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

// ImportListEntries lists every title a followed list has carried, in list
// order.
func (store *ImportLists) ImportListEntries(ctx context.Context, id uuid.UUID) ([]ImportListEntry, error) {
	rows, err := store.Pool.Query(ctx, `SELECT `+importListEntryColumns+` FROM import_list_entries WHERE import_list_id=$1 ORDER BY rank,media_kind,tmdb_id LIMIT 5000`, id.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ImportListEntry{}
	for rows.Next() {
		entry, err := scanImportListEntry(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

// SetImportListEntry records what happened to one title. A failure counts an
// attempt; the title is tried again on the next read.
func (store *ImportLists) SetImportListEntry(ctx context.Context, id uuid.UUID, kind string, tmdbID int64, state, detail string, mediaID *uuid.UUID, now time.Time) error {
	switch state {
	case "added", "in_library", "removed_earlier", "failed", "pending":
	default:
		return errors.New("invalid import-list entry state")
	}
	if len(detail) > 500 {
		detail = dbcore.TruncateText(detail, 500)
	}
	_, err := store.Pool.Exec(ctx, `UPDATE import_list_entries SET state=$4,detail=NULLIF($5,''),media_id=COALESCE($6,media_id),attempts=attempts+CASE WHEN $4='failed' THEN 1 ELSE 0 END,updated_at=$7
		WHERE import_list_id=$1 AND media_kind=$2 AND tmdb_id=$3`, id.String(), kind, tmdbID, state, detail, optionalUUID(mediaID), now.UTC())
	return err
}

// FinishImportListSync records how a read went and when the next is due.
func (store *ImportLists) FinishImportListSync(ctx context.Context, id uuid.UUID, state, detail string, synced bool, next time.Time, now time.Time) error {
	if len(detail) > 500 {
		detail = dbcore.TruncateText(detail, 500)
	}
	_, err := store.Pool.Exec(ctx, `UPDATE import_lists SET last_sync_state=$2,last_sync_detail=NULLIF($3,''),last_synced_at=CASE WHEN $4 THEN $5 ELSE last_synced_at END,next_sync_at=$6 WHERE id=$1`, id.String(), state, detail, synced, now.UTC(), next.UTC())
	return err
}

// KnownMedia finds a title already in the catalogue by any of its verified
// identities. deleted is true when the owner removed it.
func (store *ImportLists) KnownMedia(ctx context.Context, kind string, identities map[string]string) (*uuid.UUID, bool, error) {
	for _, namespace := range []string{"tmdb", "imdb", "tvdb"} {
		value := identities[namespace]
		if value == "" {
			continue
		}
		var mediaText string
		var deleted bool
		err := store.Pool.QueryRow(ctx, `SELECT identity.media_id::text,media.deleted_at IS NOT NULL FROM external_identities identity JOIN media_items media ON media.id=identity.media_id
			WHERE identity.media_kind=$1 AND identity.namespace=$2 AND identity.value=$3 AND identity.state='verified' ORDER BY media.deleted_at NULLS FIRST LIMIT 1`, kind, namespace, value).Scan(&mediaText, &deleted)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		id, parseErr := uuid.Parse(mediaText)
		if parseErr != nil {
			return nil, false, parseErr
		}
		return &id, deleted, nil
	}
	return nil, false, nil
}
