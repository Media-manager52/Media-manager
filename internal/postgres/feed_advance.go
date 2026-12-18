package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/workflows"
)

// FeedAdvanceResult counts what one pass over the unsettled matches did.
type FeedAdvanceResult struct {
	SearchAdvanced    int
	SearchDue         int
	DiscoveryAdvanced int
	RoundsOpened      int
	NotApplicable     int
	Expired           int
}

// AdvanceFeedMatches brings the scheduled search of matched workflows forward,
// at most limit workflows per call. A workflow that was searched within quiet
// is left for a later call, so a burst of uploads for one title costs one
// search per quiet period, and old settled matches are removed. With
// openRounds a matched title whose round is used up also gets its next round
// opened when discovery holds an eligible release for it (openFeedRound).
func (store *Store) AdvanceFeedMatches(ctx context.Context, now time.Time, quiet time.Duration, limit int, openRounds bool) (FeedAdvanceResult, error) {
	var result FeedAdvanceResult
	now = now.UTC()
	tag, err := store.Pool.Exec(ctx, `UPDATE indexer_feed_matches SET outcome='expired',settled_at=$1 WHERE outcome='pending' AND seen_at<$2`, now, now.Add(-feedMatchLifetime))
	if err != nil {
		return result, err
	}
	result.Expired = int(tag.RowsAffected())
	if _, err := store.Pool.Exec(ctx, `DELETE FROM indexer_feed_matches WHERE seen_at<$1`, now.Add(-feedMatchRetention)); err != nil {
		return result, err
	}
	// A workflow whose unfinished search waits for its own short retry is
	// skipped until that retry is due (advanceFeedSearch leaves it alone), so
	// it cannot hold the oldest places in limit and starve newer matches.
	rows, err := store.Pool.Query(ctx, `SELECT hit.workflow_id::text FROM indexer_feed_matches hit
		WHERE hit.outcome='pending'
		  AND NOT EXISTS(SELECT 1 FROM search_runs run WHERE run.workflow_id=hit.workflow_id AND run.started_at>$1)
		  AND NOT EXISTS(SELECT 1 FROM workflows workflow JOIN outbox_events event ON event.aggregate_type='workflow' AND event.aggregate_id=workflow.id AND event.aggregate_revision=workflow.revision
			WHERE workflow.id=hit.workflow_id AND event.event_type='workflow.search_requested' AND event.completed_at IS NULL
			  AND event.payload ? 'partial_retry' AND event.available_at>$3 AND (event.lease_until IS NULL OR event.lease_until<$3))
		GROUP BY hit.workflow_id ORDER BY min(hit.seen_at),hit.workflow_id LIMIT $2`, now.Add(-quiet), limit, now)
	if err != nil {
		return result, err
	}
	var due []uuid.UUID
	for rows.Next() {
		var idText string
		if err := rows.Scan(&idText); err != nil {
			rows.Close()
			return result, err
		}
		if id, parseErr := uuid.Parse(idText); parseErr == nil {
			due = append(due, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return result, err
	}
	for _, workflowID := range due {
		outcome, err := store.advanceFeedWorkflow(ctx, workflowID, now, quiet, openRounds)
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			// A concurrent change to this workflow: its matches stay pending
			// and the next pass decides again.
			continue
		}
		result.count(outcome)
	}
	if !openRounds {
		return result, nil
	}
	found, err := store.feedDiscoveriesWithARelease(ctx, now, limit)
	if err != nil {
		return result, err
	}
	for _, workflowID := range found {
		outcome, err := store.openFoundFeedRound(ctx, workflowID, now)
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			continue
		}
		result.count(outcome)
	}
	return result, nil
}

func (result *FeedAdvanceResult) count(outcome string) {
	switch outcome {
	case "search_advanced":
		result.SearchAdvanced++
	case "search_due":
		result.SearchDue++
	case "discovery_advanced":
		result.DiscoveryAdvanced++
	case "round_opened":
		result.RoundsOpened++
	case "not_applicable":
		result.NotApplicable++
	}
}

// advanceFeedWorkflow settles the pending matches of one workflow. It returns
// "" when they stay pending.
func (store *Store) advanceFeedWorkflow(ctx context.Context, workflowID uuid.UUID, now time.Time, quiet time.Duration, openRounds bool) (string, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return "", err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	if err := transaction.QueryRow(ctx, `SELECT state,revision FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision); errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	outcome := ""
	switch {
	case state != workflows.StateWaiting && state != workflows.StateHeld && state != workflows.StateMonitored:
		// Searching, downloading, done or with the owner: nothing to bring forward.
		outcome = "not_applicable"
	default:
		var searchedRecently bool
		if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM search_runs WHERE workflow_id=$1 AND started_at>$2)`, workflowID.String(), now.Add(-quiet)).Scan(&searchedRecently); err != nil {
			return "", err
		}
		if searchedRecently {
			return "", nil
		}
		outcome, err = advanceFeedSearch(ctx, transaction, workflowID, revision, state, now)
		if err != nil {
			return "", err
		}
		if outcome == "not_applicable" && openRounds && state == workflows.StateWaiting {
			// No search and no discovery to bring forward. Discovery may
			// already hold a release that waits for a new round.
			outcome, err = store.openFeedRound(ctx, transaction, workflowID, now)
			if err != nil {
				return "", err
			}
		}
	}
	if outcome == "" {
		return "", nil
	}
	if _, err := transaction.Exec(ctx, `UPDATE indexer_feed_matches SET outcome=$2,settled_at=$3 WHERE workflow_id=$1 AND outcome='pending'`, workflowID.String(), outcome, now); err != nil {
		return "", err
	}
	return outcome, transaction.Commit(ctx)
}

// advanceFeedSearch brings forward whichever search the workflow already has
// scheduled: its targeted search, or the paced discovery of an exhausted round.
func advanceFeedSearch(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, revision int64, state workflows.State, now time.Time) (string, error) {
	var scheduled, partial, leased bool
	var availableAt time.Time
	err := transaction.QueryRow(ctx, `SELECT true,payload ? 'partial_retry',lease_until IS NOT NULL AND lease_until>=$3,available_at FROM outbox_events
		WHERE aggregate_type='workflow' AND aggregate_id=$1 AND aggregate_revision=$2 AND event_type='workflow.search_requested' AND completed_at IS NULL
		FOR UPDATE`, workflowID.String(), revision, now).Scan(&scheduled, &partial, &leased, &availableAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if scheduled {
		if leased || !availableAt.After(now) {
			return "search_due", nil
		}
		if partial {
			// The rest of an unfinished search: it keeps its own short
			// schedule and its saved answers. The search after it is advanced.
			return "", nil
		}
		if _, err := transaction.Exec(ctx, `UPDATE outbox_events SET available_at=$3
			WHERE aggregate_type='workflow' AND aggregate_id=$1 AND aggregate_revision=$2 AND event_type='workflow.search_requested' AND completed_at IS NULL`, workflowID.String(), revision, now); err != nil {
			return "", err
		}
		return "search_advanced", nil
	}
	if state != workflows.StateWaiting {
		return "not_applicable", nil
	}
	err = advanceWorkflowDiscovery(ctx, transaction, workflowID, now, "worker", "feed_match")
	var refusal ActionRefusal
	if errors.As(err, &refusal) {
		// No exhausted round is waiting for discovery (for example: the owner
		// is already offered a new release, or discovery is paused).
		return "not_applicable", nil
	}
	if err != nil {
		return "", err
	}
	return "discovery_advanced", nil
}
