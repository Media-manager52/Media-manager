package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

const (
	retryDiscoveryBaseInterval   = 24 * time.Hour
	retryDiscoverySafetyInterval = 30 * 24 * time.Hour
)

type AcquisitionRound struct {
	ID                    uuid.UUID
	Ordinal               int
	State                 string
	AttemptLimit          int
	NoveltyCutoffSequence int64
	PolicyVersion         uint64
	Policy                json.RawMessage
	UpgradeBaseline       string
}

type acquisitionFailureResult struct {
	RetryQueued    bool
	RoundExhausted bool
}

func (store *Store) insertInitialAcquisitionRound(ctx context.Context, transaction pgx.Tx, workflowID, mediaID, profileID uuid.UUID, variant string, now time.Time) error {
	roundID := uuid.NewV7()
	command, err := transaction.Exec(ctx, `INSERT INTO acquisition_rounds(id,workflow_id,round_ordinal,state,attempt_limit_snapshot,novelty_cutoff_sequence,policy_version,policy_snapshot,upgrade_baseline_link_versions,opened_at)
		SELECT $1,$2,1,'open',$7,0,profile.policy_version,profile.policy,
		COALESCE((SELECT string_agg(version.id::text,',' ORDER BY version.id) FROM library_link_versions version
		 JOIN workflows published ON published.id=version.workflow_id
		 WHERE published.media_id=$3 AND published.variant=$5 AND version.state='current'
		   AND published.edition=(SELECT edition FROM workflows WHERE id=$2)),''),$6
		FROM quality_profiles profile WHERE profile.id=$4`, roundID.String(), workflowID.String(), mediaID.String(), profileID.String(), variant, now.UTC(), store.AcquisitionLimits().AttemptsPerRound)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	return nil
}

// retryDiscoveryAt schedules the rescan of a title whose round is used up: a
// day after the round closed, a week after the first complete rescan without a
// new release, then monthly. A new upload of the title is seen by the
// newest-uploads reader, which brings the rescan forward at once; these rescans
// are the safety net for what the reader cannot see.
func retryDiscoveryAt(workflowID uuid.UUID, generation int64, completeNoNewScans int, now time.Time) time.Time {
	interval := retryDiscoveryBaseInterval
	switch {
	case completeNoNewScans >= 2:
		interval = retryDiscoverySafetyInterval
	case completeNoNewScans == 1:
		interval = 7 * 24 * time.Hour
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", workflowID.String(), generation)))
	// Stable range [-0.20,+0.20] in one-basis-point increments.
	jitterBasisPoints := int64(binary.BigEndian.Uint64(digest[:8])%4001) - 2000
	jitter := time.Duration(int64(interval) * jitterBasisPoints / 10_000)
	return now.UTC().Add(interval + jitter)
}

func (store *Store) ValidateRecoveryDiscovery(ctx context.Context, workflowID uuid.UUID, generation int64) error {
	var valid bool
	if err := store.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM workflow_retry_discovery discovery
		JOIN acquisition_rounds round ON round.id=discovery.exhausted_round_id AND round.workflow_id=discovery.workflow_id
		JOIN workflows workflow ON workflow.id=discovery.workflow_id
		WHERE discovery.workflow_id=$1 AND discovery.state='waiting' AND discovery.rescan_generation=$2
		AND round.state='exhausted' AND workflow.state='waiting'
		AND NOT EXISTS(SELECT 1 FROM acquisition_rounds open_round WHERE open_round.workflow_id=workflow.id AND open_round.state='open')
		AND NOT EXISTS(SELECT 1 FROM altmount_jobs job WHERE job.workflow_id=workflow.id AND job.state IN ('intent','submitting','transport_unknown','queued','processing','streaming_ready','cancel_requested'))
	)`, workflowID.String(), generation).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return ErrConcurrentModification
	}
	return nil
}

// RecoveryIndexerFilter returns the unfinished provider set for a partial
// discovery scan. A nil filter means this generation must query every enabled,
// commissioned indexer. The generation guard is repeated inside the Newznab
// client immediately before network I/O.
func (store *Store) RecoveryIndexerFilter(ctx context.Context, workflowID uuid.UUID, generation int64) (map[string]bool, error) {
	var constrained bool
	var values []string
	err := store.Pool.QueryRow(ctx, `SELECT pending_indexer_ids IS NOT NULL,COALESCE(pending_indexer_ids::text[],ARRAY[]::text[])
		FROM workflow_retry_discovery
		WHERE workflow_id=$1 AND state='waiting' AND rescan_generation=$2`, workflowID.String(), generation).Scan(&constrained, &values)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrConcurrentModification
	}
	if err != nil {
		return nil, err
	}
	if !constrained {
		return nil, nil
	}
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[value] = true
	}
	return result, nil
}

func (store *Store) ensureOpenAcquisitionRound(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, now time.Time) (AcquisitionRound, error) {
	var result AcquisitionRound
	var idText string
	var policyVersion int64
	err := transaction.QueryRow(ctx, `SELECT round.id::text,round.round_ordinal,round.state,round.attempt_limit_snapshot,round.novelty_cutoff_sequence,round.policy_version,round.policy_snapshot,round.upgrade_baseline_link_versions
		FROM acquisition_rounds round WHERE round.workflow_id=$1 AND round.state='open' FOR UPDATE`, workflowID.String()).Scan(&idText, &result.Ordinal, &result.State, &result.AttemptLimit, &result.NoveltyCutoffSequence, &policyVersion, &result.Policy, &result.UpgradeBaseline)
	if err == nil {
		result.ID, _ = uuid.Parse(idText)
		result.PolicyVersion = uint64(policyVersion)
		return result, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return AcquisitionRound{}, err
	}
	var existingRounds int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM acquisition_rounds WHERE workflow_id=$1`, workflowID.String()).Scan(&existingRounds); err != nil {
		return AcquisitionRound{}, err
	}
	if existingRounds != 0 {
		return AcquisitionRound{}, errors.New("the next acquisition round requires owner approval")
	}
	var currentPolicy int64
	if err := transaction.QueryRow(ctx, `SELECT profile.policy_version,profile.policy FROM workflows workflow JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id WHERE workflow.id=$1`, workflowID.String()).Scan(&currentPolicy, &result.Policy); err != nil {
		return AcquisitionRound{}, err
	}
	err = transaction.QueryRow(ctx, `SELECT COALESCE(string_agg(version.id::text,',' ORDER BY version.id),'') FROM workflows requested
		LEFT JOIN workflows published ON published.media_id=requested.media_id AND published.variant=requested.variant AND published.edition=requested.edition
		LEFT JOIN library_link_versions version ON version.workflow_id=published.id AND version.state='current'
		WHERE requested.id=$1`, workflowID.String()).Scan(&result.UpgradeBaseline)
	if err != nil {
		return AcquisitionRound{}, err
	}
	result.ID, result.Ordinal, result.State, result.AttemptLimit, result.PolicyVersion = uuid.NewV7(), 1, "open", store.AcquisitionLimits().AttemptsPerRound, uint64(currentPolicy)
	if _, err := transaction.Exec(ctx, `INSERT INTO acquisition_rounds(id,workflow_id,round_ordinal,state,attempt_limit_snapshot,novelty_cutoff_sequence,policy_version,policy_snapshot,upgrade_baseline_link_versions,opened_at)
		VALUES($1,$2,1,'open',$3,0,$4,$5,$6,$7)`, result.ID.String(), workflowID.String(), result.AttemptLimit, currentPolicy, result.Policy, result.UpgradeBaseline, now.UTC()); err != nil {
		return AcquisitionRound{}, err
	}
	return result, nil
}
