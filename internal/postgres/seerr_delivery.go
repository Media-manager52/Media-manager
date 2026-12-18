package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"
	"uuid"
)

func (store *Store) RecordSeerrDelivery(ctx context.Context, instanceID, requestID, eventID string, payload json.RawMessage, now time.Time) (bool, error) {
	digest := sha256.Sum256(payload)
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	deliveryID := uuid.NewV7()
	command, err := transaction.Exec(ctx, `INSERT INTO seerr_deliveries(id,seerr_instance_id,source,event_id,request_id,payload_sha256,payload,received_at) VALUES($1,$2,'webhook',NULLIF($3,''),$4,$5,$6,$7) ON CONFLICT DO NOTHING`, deliveryID.String(), instanceID, eventID, requestID, digest[:], string(payload), now.UTC())
	if err != nil {
		return false, err
	}
	if command.RowsAffected() == 0 {
		if err := transaction.Commit(ctx); err != nil {
			return false, err
		}
		return false, nil
	}
	outboxPayload, _ := json.Marshal(map[string]string{"delivery_id": deliveryID.String(), "request_id": requestID})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'seerr_delivery',$2,1,'seerr.reconcile',$3,$4,$4)`, uuid.NewV7().String(), deliveryID.String(), string(outboxPayload), now.UTC()); err != nil {
		return false, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
