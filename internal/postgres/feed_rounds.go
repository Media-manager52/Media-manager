package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// openFeedRound opens the next bounded round for a matched title exactly as
// the owner's "start next round" would, and under every guard of that action:
// the workflow is waiting, its newest round is exhausted, discovery holds an
// eligible release that was not tried, the profile's policy is the round's,
// and the retained-output limit is not reached. On top of that a workflow
// gets at most one such round per feedRoundInterval. The round's search then asks
// the indexers and applies the profile's rules as every search does. It
// returns "round_opened", or "not_applicable" when the action is refused.
func (store *Store) openFeedRound(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, now time.Time) (string, error) {
	return store.openAutomaticRound(ctx, transaction, workflowID, now, feedRoundReason, "feed_match")
}

// openAutomaticRound is openFeedRound for either path: reason is recorded on
// the transition and source on the audit event.
func (store *Store) openAutomaticRound(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, now time.Time, reason, source string) (string, error) {
	var recent bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflow_transitions WHERE workflow_id=$1 AND actor='worker' AND reason=ANY($2) AND occurred_at>$3)`,
		workflowID.String(), automaticRoundReasons, now.Add(-feedRoundInterval)).Scan(&recent); err != nil {
		return "", err
	}
	if recent {
		return "not_applicable", nil
	}
	// A savepoint, so a refusal leaves nothing of the attempt behind in the
	// caller's transaction.
	attempt, err := transaction.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer attempt.Rollback(ctx)
	err = store.openNextAcquisitionRound(ctx, attempt, workflowID, now, "worker", reason)
	var refusal ActionRefusal
	if errors.As(err, &refusal) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrConcurrentModification) {
		if rollbackErr := attempt.Rollback(ctx); rollbackErr != nil {
			return "", rollbackErr
		}
		return "not_applicable", nil
	}
	if err != nil {
		return "", err
	}
	detail, _ := json.Marshal(map[string]any{"reason": source})
	if _, err := attempt.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'worker','workflow.acquisition_round_opened','workflow',$2,$3,$4)`, uuid.NewV7().String(), workflowID.String(), detail, now); err != nil {
		return "", err
	}
	if err := attempt.Commit(ctx); err != nil {
		return "", err
	}
	return "round_opened", nil
}

// feedDiscoveriesWithARelease lists the titles whose discovery a match brought
// forward within feedMatchLifetime and which has found a release since.
func (store *Store) feedDiscoveriesWithARelease(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := store.Pool.Query(ctx, `SELECT hit.workflow_id::text FROM indexer_feed_matches hit
		JOIN workflow_retry_discovery discovery ON discovery.workflow_id=hit.workflow_id AND discovery.state='ready'
		WHERE hit.outcome='discovery_advanced' AND hit.settled_at>$1
		GROUP BY hit.workflow_id ORDER BY min(hit.settled_at),hit.workflow_id LIMIT $2`, now.Add(-feedMatchLifetime), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []uuid.UUID
	for rows.Next() {
		var idText string
		if err := rows.Scan(&idText); err != nil {
			return nil, err
		}
		if id, parseErr := uuid.Parse(idText); parseErr == nil {
			found = append(found, id)
		}
	}
	return found, rows.Err()
}

// openFoundFeedRound finishes what a match started: the discovery it brought
// forward found a release, so the round is opened and the matches say so.
// A refusal settles them as not applicable, so the title is not asked again
// for the same uploads.
func (store *Store) openFoundFeedRound(ctx context.Context, workflowID uuid.UUID, now time.Time) (string, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return "", err
	}
	defer transaction.Rollback(ctx)
	outcome, err := store.openFeedRound(ctx, transaction, workflowID, now)
	if err != nil {
		return "", err
	}
	if _, err := transaction.Exec(ctx, `UPDATE indexer_feed_matches SET outcome=$2,settled_at=$3 WHERE workflow_id=$1 AND outcome='discovery_advanced' AND settled_at>$4`,
		workflowID.String(), outcome, now, now.Add(-feedMatchLifetime)); err != nil {
		return "", err
	}
	return outcome, transaction.Commit(ctx)
}
