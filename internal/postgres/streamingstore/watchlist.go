package streamingstore

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// WatchlistItem is one title on a person's Min liste.
type WatchlistItem struct {
	IMDb    string
	Kind    string
	Title   string
	Poster  string
	Year    int
	AddedAt time.Time
}

// MaxWatchlistItems bounds one person's list.
const MaxWatchlistItems = 200

var watchlistIMDb = regexp.MustCompile(`^tt[0-9]{1,12}$`)

var (
	ErrWatchlistInvalid = errors.New("a saved title needs an IMDb id, movie or series and a title")
	ErrWatchlistFull    = errors.New("the list is full")
)

// AddWatchlistItem saves a title on viewerID's list (again: moves it first).
func (store *Streaming) AddWatchlistItem(ctx context.Context, viewerID string, item WatchlistItem, now time.Time) error {
	item.Title = strings.TrimSpace(item.Title)
	if _, err := uuid.Parse(viewerID); err != nil || !watchlistIMDb.MatchString(item.IMDb) || (item.Kind != "movie" && item.Kind != "series") || utf8.RuneCountInString(item.Title) < 1 || utf8.RuneCountInString(item.Title) > 300 || utf8.RuneCountInString(item.Poster) > 1000 {
		return ErrWatchlistInvalid
	}
	var count int
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM viewer_watchlist WHERE viewer_id=$1::uuid AND imdb_id<>$2`, viewerID, item.IMDb).Scan(&count); err != nil {
		return err
	}
	if count >= MaxWatchlistItems {
		return ErrWatchlistFull
	}
	_, err := store.Pool.Exec(ctx, `INSERT INTO viewer_watchlist(viewer_id, imdb_id, kind, title, poster, year, added_at) VALUES($1::uuid,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (viewer_id, imdb_id) DO UPDATE SET title=EXCLUDED.title, poster=EXCLUDED.poster, year=EXCLUDED.year, added_at=EXCLUDED.added_at`,
		viewerID, item.IMDb, item.Kind, item.Title, item.Poster, item.Year, now.UTC())
	return err
}

// RemoveWatchlistItem removes a title from viewerID's list.
func (store *Streaming) RemoveWatchlistItem(ctx context.Context, viewerID, imdb string) error {
	_, err := store.Pool.Exec(ctx, `DELETE FROM viewer_watchlist WHERE viewer_id=$1::uuid AND imdb_id=$2`, viewerID, imdb)
	return err
}

// Watchlist returns viewerID's list, newest first.
func (store *Streaming) Watchlist(ctx context.Context, viewerID string) ([]WatchlistItem, error) {
	rows, err := store.Pool.Query(ctx, `SELECT imdb_id, kind, title, poster, year, added_at FROM viewer_watchlist WHERE viewer_id=$1::uuid ORDER BY added_at DESC LIMIT $2`, viewerID, MaxWatchlistItems)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []WatchlistItem{}
	for rows.Next() {
		var item WatchlistItem
		if err := rows.Scan(&item.IMDb, &item.Kind, &item.Title, &item.Poster, &item.Year, &item.AddedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ProfileWatchlistTitles returns the titles saved by the people of one addon
// profile ("main", or "kids" for Unge and Børn), most saved first, so the
// night run can prepare them before anything else.
func (store *Streaming) ProfileWatchlistTitles(ctx context.Context, profile string, limit int) ([]WatchlistItem, error) {
	rows, err := store.Pool.Query(ctx, `SELECT w.imdb_id, min(w.kind), min(w.title), max(w.added_at)
		FROM viewer_watchlist w JOIN streaming_viewers v ON v.id = w.viewer_id
		WHERE CASE WHEN $1 = 'main' THEN v.profile = 'main' ELSE v.profile IN ('teen', 'kids') END
		GROUP BY w.imdb_id ORDER BY count(*) DESC, max(w.added_at) DESC LIMIT $2`, normalizeHealthProfile(profile), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []WatchlistItem{}
	for rows.Next() {
		var item WatchlistItem
		if err := rows.Scan(&item.IMDb, &item.Kind, &item.Title, &item.AddedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
