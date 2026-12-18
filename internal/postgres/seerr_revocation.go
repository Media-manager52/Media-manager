package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func (store *Store) MarkSeerrRequestMissing(ctx context.Context, instanceID, requestID string, deliveryID uuid.UUID, now time.Time) error {
	_, err := store.Pool.Exec(ctx, `UPDATE seerr_request_snapshots SET state='deleted',last_delivery_id=$3,revision=revision+1,reconciled_at=$4 WHERE seerr_instance_id=$1 AND request_id=$2 AND state<>'deleted'`, instanceID, requestID, deliveryID.String(), now.UTC())
	return err
}

func (store *Store) ReconcileSeerrRevocation(ctx context.Context, instanceID, requestID string, now time.Time) (bool, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	// A request owns the workflows it created and, through a season workflow it
	// owns, the single-episode workflows dispatched from that season (airing
	// seasons and episode-only postings). Episode workflows carry no provenance
	// of their own, so they are matched through their season; without this a
	// revoked request left its episodes searching and downloading. A workflow
	// another approved request still tracks, directly or through its season,
	// is kept.
	rows, err := transaction.Query(ctx, `SELECT workflow.id::text,workflow.state,workflow.revision
		FROM workflows workflow
		WHERE workflow.terminal_at IS NULL
		AND EXISTS(
			SELECT 1 FROM seerr_request_workflows provenance
			JOIN workflows tracked ON tracked.id=provenance.workflow_id
			WHERE provenance.seerr_instance_id=$1 AND provenance.request_id=$2 AND provenance.owns_workflow
			AND (tracked.id=workflow.id OR (
				tracked.media_id=workflow.media_id AND tracked.edition=workflow.edition AND tracked.variant LIKE 'season:%'
				AND tracked.variant NOT LIKE '%:episode:%'
				AND workflow.variant LIKE tracked.variant || ':episode:%'
			))
		)
		AND NOT EXISTS(
			SELECT 1 FROM seerr_request_workflows other
			JOIN seerr_request_snapshots snapshot ON snapshot.seerr_instance_id=other.seerr_instance_id AND snapshot.request_id=other.request_id
			JOIN workflows other_tracked ON other_tracked.id=other.workflow_id
			WHERE NOT (other.seerr_instance_id=$1 AND other.request_id=$2) AND snapshot.state='2'
			AND (other_tracked.id=workflow.id OR (
				other_tracked.media_id=workflow.media_id AND other_tracked.edition=workflow.edition AND other_tracked.variant LIKE 'season:%'
				AND other_tracked.variant NOT LIKE '%:episode:%'
				AND workflow.variant LIKE other_tracked.variant || ':episode:%'
			))
		)
		ORDER BY workflow.id FOR UPDATE OF workflow`, instanceID, requestID)
	if err != nil {
		return false, err
	}
	type revocation struct {
		id       string
		state    string
		revision int64
	}
	var pending []revocation
	for rows.Next() {
		var item revocation
		if err := rows.Scan(&item.id, &item.state, &item.revision); err != nil {
			rows.Close()
			return false, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	needsAttention := false
	for _, item := range pending {
		preRetrieval := item.state == "monitored" || item.state == "waiting" || item.state == "searching" || item.state == "candidate_selected" || item.state == "held" || item.state == "blocked"
		toState := "cancelled"
		reason := "Seerr request is no longer approved before retrieval"
		var terminalAt any = now.UTC()
		if !preRetrieval {
			toState = "needs_attention"
			reason = "Seerr request changed after retrieval started; owner action is required"
			terminalAt = nil
			needsAttention = true
		}
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=revision+1,updated_at=$3,terminal_at=$4,attention_code=CASE WHEN $2='needs_attention' THEN 'seerr_request_revoked' ELSE NULL END,attention_detail=CASE WHEN $2='needs_attention' THEN $5 ELSE NULL END WHERE id=$1 AND revision=$6`, item.id, toState, now.UTC(), terminalAt, reason, item.revision); err != nil {
			return false, err
		}
		if toState == "cancelled" {
			if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds SET state='cancelled',closed_at=$2,close_reason=$3 WHERE workflow_id=$1 AND state='open'`, item.id, now.UTC(), reason); err != nil {
				return false, err
			}
			if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, item.id, now.UTC()); err != nil {
				return false, err
			}
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,$5,'seerr',$6)`, item.id, item.revision+1, item.state, toState, reason, now.UTC()); err != nil {
			return false, err
		}
	}
	return needsAttention, transaction.Commit(ctx)
}
