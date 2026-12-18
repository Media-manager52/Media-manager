package accountstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ListStreamingViewers returns every personal viewer ordered case-insensitively by name.
func (store *Accounts) ListStreamingViewers(ctx context.Context) ([]StreamingViewerRecord, error) {
	rows, err := store.Pool.Query(ctx, `SELECT `+viewerColumns+` FROM streaming_viewers ORDER BY lower(name), created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []StreamingViewerRecord{}
	for rows.Next() {
		rec, err := scanStreamingViewer(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// StreamingViewerByTokenHash looks up one personal viewer in O(1) via its
// unique SHA-256 token hash.
func (store *Accounts) StreamingViewerByTokenHash(ctx context.Context, tokenHash []byte) (StreamingViewerRecord, error) {
	if len(tokenHash) != 32 {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	rec, err := scanStreamingViewer(store.Pool.QueryRow(ctx, `SELECT `+viewerColumns+` FROM streaming_viewers WHERE token_hash=$1`, tokenHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	return rec, err
}
