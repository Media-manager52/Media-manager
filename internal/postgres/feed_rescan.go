package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// RescanRoundResult counts what OpenRescanFoundRounds did.
type RescanRoundResult struct {
	RoundsOpened int
	Refused      int
}

// OpenRescanFoundRounds opens the next round for titles whose round is used up
// and whose own scheduled rescan found a newly observed eligible release
// (discovery `ready`), at most limit titles per call. It is the owner's "start
// next round" under every one of its guards, and shares the limit of one
// automatic round per title per feedRoundInterval with the newest-uploads
// path. A refusal writes nothing but a note on the discovery, so the same
// discovery is not asked again; a later discovery is.
func (store *Store) OpenRescanFoundRounds(ctx context.Context, now time.Time, limit int) (RescanRoundResult, error) {
	var result RescanRoundResult
	now = now.UTC()
	rows, err := store.Pool.Query(ctx, `SELECT discovery.workflow_id::text FROM workflow_retry_discovery discovery
		JOIN workflows workflow ON workflow.id=discovery.workflow_id
		WHERE discovery.state='ready' AND workflow.state='waiting' AND workflow.terminal_at IS NULL
		  AND discovery.automatic_round_refused_generation IS DISTINCT FROM discovery.rescan_generation
		  AND NOT EXISTS(SELECT 1 FROM workflow_transitions transition WHERE transition.workflow_id=discovery.workflow_id
		    AND transition.actor='worker' AND transition.reason=ANY($1) AND transition.occurred_at>$2)
		ORDER BY discovery.updated_at,discovery.workflow_id LIMIT $3`, automaticRoundReasons, now.Add(-feedRoundInterval), limit)
	if err != nil {
		return result, err
	}
	var ready []uuid.UUID
	for rows.Next() {
		var idText string
		if err := rows.Scan(&idText); err != nil {
			rows.Close()
			return result, err
		}
		if id, parseErr := uuid.Parse(idText); parseErr == nil {
			ready = append(ready, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return result, err
	}
	for _, workflowID := range ready {
		outcome, err := store.openRescanRound(ctx, workflowID, now)
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			// A concurrent change: the next call decides again.
			continue
		}
		switch outcome {
		case "round_opened":
			result.RoundsOpened++
		case "not_applicable":
			result.Refused++
		}
	}
	return result, nil
}

func (store *Store) openRescanRound(ctx context.Context, workflowID uuid.UUID, now time.Time) (string, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return "", err
	}
	defer transaction.Rollback(ctx)
	outcome, err := store.openAutomaticRound(ctx, transaction, workflowID, now, rescanRoundReason, "rescan_found")
	if err != nil {
		return "", err
	}
	if outcome == "not_applicable" {
		if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET automatic_round_refused_generation=rescan_generation WHERE workflow_id=$1 AND state='ready'`, workflowID.String()); err != nil {
			return "", err
		}
	}
	return outcome, transaction.Commit(ctx)
}
