package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

func (store *Store) RecordAdoptionMediaInfo(ctx context.Context, operationID uuid.UUID, evidence json.RawMessage, now time.Time) error {
	if operationID == (uuid.UUID{}) || len(evidence) < 2 || len(evidence) > 1<<20 || !json.Valid(evidence) {
		return errors.New("invalid adoption media-info evidence")
	}
	var object map[string]any
	if err := json.Unmarshal(evidence, &object); err != nil || object == nil {
		return errors.New("invalid adoption media-info evidence")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, evidence); err != nil {
		return errors.New("invalid adoption media-info evidence")
	}
	digest := sha256.Sum256(compact.Bytes())
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var kind, state string
	var existing []byte
	if err := transaction.QueryRow(ctx, `SELECT kind,state,media_info_sha256 FROM adoption_operations WHERE id=$1 FOR UPDATE`, operationID.String()).Scan(&kind, &state, &existing); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if kind != "primary" || state != "verified" {
		return errors.New("adoption primary file is not verified")
	}
	if existing != nil {
		if !bytes.Equal(existing, digest[:]) {
			return ErrConcurrentModification
		}
		return transaction.Commit(ctx)
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_operations SET media_info=$2,media_info_sha256=$3,media_info_recorded_at=$4 WHERE id=$1`, operationID.String(), compact.Bytes(), digest[:], now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) MarkAdoptionOperation(ctx context.Context, id uuid.UUID, state, detail string, now time.Time) error {
	if !slices.Contains([]string{"applied", "verified", "preserved", "rolled_back", "failed"}, state) {
		return errors.New("invalid adoption operation state")
	}
	detail = strings.TrimSpace(detail)
	detail = dbcore.TruncateText(detail, 200)
	command, err := store.Pool.Exec(ctx, `UPDATE adoption_operations SET state=$2,last_error=NULLIF($3,''),applied_at=CASE WHEN $2='applied' THEN $4 ELSE applied_at END,verified_at=CASE WHEN $2='verified' THEN $4 ELSE verified_at END,rolled_back_at=CASE WHEN $2='rolled_back' THEN $4 ELSE rolled_back_at END WHERE id=$1`, id.String(), state, detail, now.UTC())
	if err == nil && command.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (store *Store) QueueAdoptionPlexConfirmation(ctx context.Context, batchID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var incomplete int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM adoption_operations WHERE batch_id=$1 AND NOT (
		kind='unknown_preserved' AND state='preserved' OR
		kind='recognized_companion' AND state='verified' OR
		kind='primary' AND state='verified' AND media_info IS NOT NULL
	)`, batchID.String()).Scan(&incomplete); err != nil {
		return err
	}
	if incomplete != 0 {
		return errors.New("adoption filesystem operations or media-info evidence are not verified")
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_items SET execution_state='filesystem_verified' WHERE batch_id=$1 AND review_state='approved'`, batchID.String()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"batch_id": batchID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'adoption_batch',$2,1,'adoption.plex_confirm_requested',$3,$4,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), batchID.String(), payload, now.UTC(), now.UTC().Add(5*time.Second)); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
