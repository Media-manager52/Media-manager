package accountstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// RotateStreamingViewerToken gives a person a new address: the old token
// stops working at once, the person's id, settings and history stay.
func (store *Accounts) RotateStreamingViewerToken(ctx context.Context, id uuid.UUID, tokenHash, tokenCiphertext []byte, now time.Time) (StreamingViewerRecord, error) {
	if len(tokenHash) != 32 || len(tokenCiphertext) < 29 || len(tokenCiphertext) > 4096 {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	defer tx.Rollback(ctx)
	rec, err := scanStreamingViewer(tx.QueryRow(ctx, `UPDATE streaming_viewers SET token_hash=$2, token_ciphertext=$3, updated_at=$4 WHERE id=$1 RETURNING `+viewerColumns,
		id.String(), tokenHash, tokenCiphertext, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	detail, _ := json.Marshal(map[string]string{"name": rec.Name})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.token_rotated','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), rec.ID.String(), detail, now.UTC(),
	); err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, tx.Commit(ctx)
}
