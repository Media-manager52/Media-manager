package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) persistRecoveryDiscovery(ctx context.Context, transaction pgx.Tx, search SearchContext, ranked []releases.Evaluation, candidates map[uuid.UUID]uuid.UUID, sequences map[uuid.UUID]int64, options SearchPersistenceOptions, now time.Time) (bool, error) {
	var exhaustedRoundText, state string
	var generation, cutoff, completeNoNew int64
	err := transaction.QueryRow(ctx, `SELECT discovery.exhausted_round_id::text,discovery.state,discovery.rescan_generation,round.novelty_cutoff_sequence,discovery.complete_no_new_scans
		FROM workflow_retry_discovery discovery
		JOIN acquisition_rounds round ON round.id=discovery.exhausted_round_id AND round.workflow_id=discovery.workflow_id
		WHERE discovery.workflow_id=$1 FOR UPDATE OF discovery,round`, search.Workflow.ID.String()).Scan(&exhaustedRoundText, &state, &generation, &cutoff, &completeNoNew)
	if errors.Is(err, pgx.ErrNoRows) || state != "waiting" || generation != options.RescanGeneration {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if search.Workflow.State != workflows.StateWaiting {
		return false, ErrConcurrentModification
	}
	var readyCandidate *uuid.UUID
	var readySequence int64
	for _, evaluation := range ranked {
		if evaluation.Verdict != releases.VerdictEligible {
			continue
		}
		candidate := candidates[evaluation.ObservationID]
		sequence := sequences[evaluation.ObservationID]
		if sequence <= cutoff {
			continue
		}
		var disqualified bool
		if err := transaction.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM workflow_attempted_releases attempted WHERE attempted.workflow_id=$1 AND attempted.candidate_id=$2
			UNION ALL
			SELECT 1 FROM workflow_release_exclusions exclusion JOIN release_candidates candidate ON candidate.workflow_id=exclusion.workflow_id AND candidate.indexer_instance_id=exclusion.indexer_instance_id AND candidate.native_key=exclusion.native_key WHERE exclusion.workflow_id=$1 AND candidate.id=$2
		)`, search.Workflow.ID.String(), candidate.String()).Scan(&disqualified); err != nil {
			return false, err
		}
		if disqualified {
			continue
		}
		readyCandidate, readySequence = &candidate, sequence
		break
	}
	if readyCandidate != nil {
		command, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='ready',next_rescan_at=NULL,last_scan_at=$2,last_scan_complete=$3,complete_no_new_scans=0,pending_indexer_ids=NULL,ready_candidate_id=$4,ready_first_seen_sequence=$5,updated_at=$2
			WHERE workflow_id=$1 AND state='waiting' AND rescan_generation=$6`, search.Workflow.ID.String(), now.UTC(), searchRunComplete(options.IndexerOutcomes), readyCandidate.String(), readySequence, generation)
		if err != nil {
			return false, err
		}
		if command.RowsAffected() != 1 {
			return false, ErrConcurrentModification
		}
		return false, nil
	}
	complete := searchRunComplete(options.IndexerOutcomes)
	pendingIndexerIDs := []string{}
	for _, outcome := range options.IndexerOutcomes {
		if outcome.State != "succeeded" {
			pendingIndexerIDs = append(pendingIndexerIDs, outcome.IndexerInstanceID.String())
		}
	}
	if complete {
		completeNoNew++
		pendingIndexerIDs = nil
	}
	nextGeneration := generation + 1
	next := retryDiscoveryAt(search.Workflow.ID, nextGeneration, int(completeNoNew), now)
	if !complete {
		var earliestRetryAt *time.Time
		for _, outcome := range options.IndexerOutcomes {
			if outcome.State == "succeeded" || outcome.RetryAt == nil || !outcome.RetryAt.After(now) {
				continue
			}
			scheduled := outcome.RetryAt.UTC()
			if earliestRetryAt == nil || scheduled.Before(*earliestRetryAt) {
				earliestRetryAt = &scheduled
			}
		}
		if earliestRetryAt != nil {
			next = recoveryPartialRetryAt(*earliestRetryAt, now)
		}
	}
	command, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET rescan_generation=$2,next_rescan_at=$3,last_scan_at=$4,last_scan_complete=$5,complete_no_new_scans=$6,pending_indexer_ids=$7,updated_at=$4
		WHERE workflow_id=$1 AND state='waiting' AND rescan_generation=$8`, search.Workflow.ID.String(), nextGeneration, next.UTC(), now.UTC(), complete, completeNoNew, pendingIndexerIDs, generation)
	if err != nil {
		return false, err
	}
	if command.RowsAffected() != 1 {
		return false, ErrConcurrentModification
	}
	payload, _ := json.Marshal(map[string]any{"workflow_id": search.Workflow.ID.String(), "rescan_generation": nextGeneration, "partial_retry": !complete})
	_, err = transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		VALUES($1,'workflow_retry_discovery',$2,$3,'workflow.discovery_rescan_requested',$4,$5,$6) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), search.Workflow.ID.String(), nextGeneration, payload, now.UTC(), next.UTC())
	return !complete, err
}

// hasPendingOwnerSearch reports whether a normal (unmarked) search event for
// this exact workflow revision is still outstanding. A continuation is allowed
// to recover only its own interrupted execution; it must not race an explicit
// owner search that advanced the workflow revision and queued a fresh event.
func (store *Store) HasPendingOwnerSearch(ctx context.Context, workflowID uuid.UUID, revision uint64, excludeEventID uuid.UUID) (bool, error) {
	return store.hasPendingOwnerSearch(ctx, store.Pool, workflowID, revision, excludeEventID)
}

type pendingOwnerSearchQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (store *Store) hasPendingOwnerSearch(ctx context.Context, queryer pendingOwnerSearchQueryer, workflowID uuid.UUID, revision uint64, excludeEventID uuid.UUID) (bool, error) {
	var pending bool
	err := queryer.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM outbox_events
		WHERE aggregate_type='workflow' AND aggregate_id=$1
		  AND event_type='workflow.search_requested' AND aggregate_revision=$2
		  AND completed_at IS NULL
		  AND ($3::uuid IS NULL OR id<>$3)
		  AND COALESCE(payload->>'partial_retry','false') <> 'true'
	)`, workflowID.String(), int64(revision), excludeEventID.String()).Scan(&pending)
	return pending, err
}
