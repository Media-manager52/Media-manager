package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

type SubtitleVerificationRecord struct {
	ID                 uuid.UUID       `json:"id"`
	WorkflowID         uuid.UUID       `json:"workflow_id"`
	AltMountJobID      uuid.UUID       `json:"altmount_job_id"`
	CandidateID        uuid.UUID       `json:"candidate_id"`
	MediaTitle         string          `json:"media_title"`
	ReleaseTitle       string          `json:"release_title"`
	AttemptGeneration  int             `json:"attempt_generation"`
	Status             string          `json:"status"`
	RequiredLanguages  []string        `json:"required_languages"`
	PreferredLanguages []string        `json:"preferred_languages"`
	ObservedLanguages  []string        `json:"observed_languages"`
	Evidence           json.RawMessage `json:"evidence"`
	FailureReasons     json.RawMessage `json:"failure_reasons"`
	RetryState         string          `json:"retry_state"`
	CanReverify        bool            `json:"can_reverify"`
	CreatedAt          time.Time       `json:"created_at"`
}

// SubtitlePolicyForJob returns the effective subtitle policy for output
// verification: the acquisition round snapshot that selected the release, with
// every language the profile currently requires added. A policy tightening
// therefore applies to a job already in flight (fail closed), while a loosening
// or a quality-rule edit stays scoped to the attempt that started under it.
func (store *Store) SubtitlePolicyForJob(ctx context.Context, jobID uuid.UUID) (subtitles.Policy, error) {
	var roundPolicy, profilePolicy []byte
	var originalLanguage string
	err := store.Pool.QueryRow(ctx, `SELECT round.policy_snapshot,profile.policy,COALESCE((SELECT data->>'original_language' FROM media_metadata WHERE media_id=workflow.media_id),'')
		FROM altmount_jobs job
		JOIN acquisition_rounds round ON round.id=job.round_id AND round.workflow_id=job.workflow_id
		JOIN workflows workflow ON workflow.id=job.workflow_id
		JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
		WHERE job.id=$1`, jobID.String()).Scan(&roundPolicy, &profilePolicy, &originalLanguage)
	if errors.Is(err, pgx.ErrNoRows) {
		return subtitles.Policy{}, ErrNotFound
	}
	if err != nil {
		return subtitles.Policy{}, err
	}
	snapshot, err := subtitles.ParsePolicy(roundPolicy)
	if err != nil {
		return subtitles.Policy{}, err
	}
	live, err := subtitles.ParsePolicy(profilePolicy)
	if err != nil {
		return subtitles.Policy{}, err
	}
	return mergeRequiredSubtitles(snapshot, live).WithOriginalLanguage(originalLanguage), nil
}

// mergeRequiredSubtitles keeps the attempt's preferences but requires the union
// of the attempt and live required languages. The live profile can only add
// requirements here, never remove one the attempt started with.
func mergeRequiredSubtitles(snapshot, live subtitles.Policy) subtitles.Policy {
	required := append([]string(nil), snapshot.Required...)
	seen := make(map[string]struct{}, len(required)+len(live.Required))
	for _, language := range required {
		seen[language] = struct{}{}
	}
	for _, language := range live.Required {
		if _, exists := seen[language]; exists {
			continue
		}
		seen[language] = struct{}{}
		required = append(required, language)
	}
	sort.Strings(required)
	audio := append([]string(nil), snapshot.RequiredAudio...)
	for _, language := range live.RequiredAudio {
		if !slices.Contains(audio, language) {
			audio = append(audio, language)
		}
	}
	sort.Strings(audio)
	return subtitles.Policy{Required: required, Preferred: append([]string(nil), snapshot.Preferred...), RequiredAudio: audio}
}

func (store *Store) RecordSubtitleVerification(ctx context.Context, job AltMountJobContext, inventoryID uuid.UUID, verification subtitles.Verification, now time.Time) (SubtitleVerificationRecord, error) {
	if verification.Status != "verified" && verification.Status != "unverified" || job.AttemptGeneration < 1 {
		return SubtitleVerificationRecord{}, errors.New("invalid subtitle verification")
	}
	// pgx encodes a nil slice as SQL NULL, while verification language arrays
	// are deliberately NOT NULL. Preserve the semantic empty set explicitly.
	verification.RequiredLanguages = append([]string{}, verification.RequiredLanguages...)
	verification.PreferredLanguages = append([]string{}, verification.PreferredLanguages...)
	verification.ObservedLanguages = append([]string{}, verification.ObservedLanguages...)
	evidence, err := json.Marshal(verification)
	if err != nil {
		return SubtitleVerificationRecord{}, err
	}
	failureReasons, _ := json.Marshal(verification.FailureReasons)
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return SubtitleVerificationRecord{}, err
	}
	defer transaction.Rollback(ctx)
	if existing, existingErr := subtitleVerificationByJob(ctx, transaction, job.JobID); existingErr == nil {
		return existing, transaction.Commit(ctx)
	} else if !errors.Is(existingErr, pgx.ErrNoRows) {
		return SubtitleVerificationRecord{}, existingErr
	}
	var workflowState workflows.State
	var workflowRevision int64
	var currentAttempt *string
	var jobRevision int64
	var roundSlot, roundAttemptLimit int
	var candidateText, indexerText, nativeKey, releaseTitle, mediaTitle string
	err = transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,workflow.grab_attempt_id::text,job.revision,job.round_slot,round.attempt_limit_snapshot,job.candidate_id::text,candidate.indexer_instance_id::text,candidate.native_key,candidate.title,media.title
		FROM altmount_jobs job
		JOIN workflows workflow ON workflow.id=job.workflow_id
		JOIN acquisition_rounds round ON round.id=job.round_id AND round.workflow_id=workflow.id
		JOIN release_candidates candidate ON candidate.id=job.candidate_id AND candidate.workflow_id=workflow.id
		JOIN media_items media ON media.id=workflow.media_id
		WHERE job.id=$1 AND job.workflow_id=$2 FOR UPDATE OF job,workflow,round`, job.JobID.String(), job.Workflow.ID.String()).Scan(&workflowState, &workflowRevision, &currentAttempt, &jobRevision, &roundSlot, &roundAttemptLimit, &candidateText, &indexerText, &nativeKey, &releaseTitle, &mediaTitle)
	if err != nil {
		return SubtitleVerificationRecord{}, err
	}
	if currentAttempt == nil || *currentAttempt != job.JobID.String() || uint64(jobRevision) != job.JobRevision || candidateText != job.CandidateID.String() {
		return SubtitleVerificationRecord{}, ErrConcurrentModification
	}
	var inventoryCurrent bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_output_inventories WHERE id=$1 AND job_id=$2)`, inventoryID.String(), job.JobID.String()).Scan(&inventoryCurrent); err != nil {
		return SubtitleVerificationRecord{}, err
	}
	if !inventoryCurrent {
		return SubtitleVerificationRecord{}, ErrConcurrentModification
	}
	verificationID := uuid.NewV7()
	retryState := "not_needed"
	if verification.Status == "unverified" {
		if roundSlot < roundAttemptLimit {
			retryState = "queued"
		} else {
			retryState = "exhausted"
		}
	}
	var verifiedAt any
	if verification.Status == "verified" {
		verifiedAt = now.UTC()
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO subtitle_verifications(id,workflow_id,altmount_job_id,candidate_id,inventory_id,attempt_generation,status,required_languages,preferred_languages,observed_languages,evidence,failure_reasons,retry_state,verified_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, verificationID.String(), job.Workflow.ID.String(), job.JobID.String(), job.CandidateID.String(), inventoryID.String(), job.AttemptGeneration, verification.Status, verification.RequiredLanguages, verification.PreferredLanguages, verification.ObservedLanguages, evidence, failureReasons, retryState, verifiedAt, now.UTC()); err != nil {
		return SubtitleVerificationRecord{}, err
	}
	if verification.Status == "verified" {
		if _, err := transaction.Exec(ctx, `UPDATE subtitle_verifications SET retry_state='succeeded' WHERE workflow_id=$1 AND id<>$2 AND retry_state='queued'`, job.Workflow.ID.String(), verificationID.String()); err != nil {
			return SubtitleVerificationRecord{}, err
		}
	}
	for _, video := range verification.Videos {
		mediaInfo, marshalErr := json.Marshal(video.MediaInfo)
		if marshalErr != nil {
			return SubtitleVerificationRecord{}, marshalErr
		}
		command, updateErr := transaction.Exec(ctx, `UPDATE altmount_output_assets SET media_info=$3 WHERE id=$1 AND inventory_id=$2`, video.AssetID.String(), inventoryID.String(), mediaInfo)
		if updateErr != nil || command.RowsAffected() != 1 {
			if updateErr != nil {
				return SubtitleVerificationRecord{}, updateErr
			}
			return SubtitleVerificationRecord{}, ErrConcurrentModification
		}
	}
	for _, companion := range verification.Companions {
		command, err := transaction.Exec(ctx, `INSERT INTO subtitle_verification_companions(verification_id,video_asset_id,subtitle_asset_id,language,raw_language,forced,hearing_impaired,relative_path)
			SELECT $1,$2,$3,$4,$5,$6,$7,$8
			WHERE EXISTS(SELECT 1 FROM altmount_output_assets WHERE id=$2 AND inventory_id=$9)
			  AND EXISTS(SELECT 1 FROM altmount_output_assets WHERE id=$3 AND inventory_id=$9)`, verificationID.String(), companion.VideoAssetID.String(), companion.SubtitleAssetID.String(), companion.Language, companion.RawLanguage, companion.Forced, companion.HearingImpaired, companion.RelativePath, inventoryID.String())
		if err != nil {
			return SubtitleVerificationRecord{}, err
		}
		if command.RowsAffected() != 1 {
			return SubtitleVerificationRecord{}, ErrConcurrentModification
		}
	}
	if verification.Status == "unverified" {
		detail := strings.Join(verification.FailureReasons, "; ")
		if detail == "" {
			detail = "required subtitle evidence could not be verified"
		}
		if len(detail) > 1000 {
			detail = dbcore.TruncateText(detail, 1000)
		}
		result, failureErr := store.recordAttributableAcquisitionFailure(ctx, transaction, job, &verificationID, "subtitle_verification", "subtitle_requirements_unverified", detail, now)
		if failureErr != nil {
			return SubtitleVerificationRecord{}, failureErr
		}
		if result.RetryQueued != (retryState == "queued") || result.RoundExhausted != (retryState == "exhausted") {
			return SubtitleVerificationRecord{}, ErrConcurrentModification
		}
	}
	if err := transaction.Commit(ctx); err != nil {
		return SubtitleVerificationRecord{}, err
	}
	return SubtitleVerificationRecord{ID: verificationID, WorkflowID: job.Workflow.ID, AltMountJobID: job.JobID, CandidateID: job.CandidateID, MediaTitle: mediaTitle, ReleaseTitle: releaseTitle, AttemptGeneration: job.AttemptGeneration, Status: verification.Status, RequiredLanguages: verification.RequiredLanguages, PreferredLanguages: verification.PreferredLanguages, ObservedLanguages: verification.ObservedLanguages, Evidence: evidence, FailureReasons: failureReasons, RetryState: retryState, CreatedAt: now.UTC()}, nil
}

func subtitleVerificationByJob(ctx context.Context, transaction pgx.Tx, jobID uuid.UUID) (SubtitleVerificationRecord, error) {
	var item SubtitleVerificationRecord
	var idText, workflowText, jobText, candidateText string
	var evidence, reasons []byte
	err := transaction.QueryRow(ctx, `SELECT verification.id::text,verification.workflow_id::text,verification.altmount_job_id::text,verification.candidate_id::text,media.title,candidate.title,verification.attempt_generation,verification.status,verification.required_languages,verification.preferred_languages,verification.observed_languages,verification.evidence,verification.failure_reasons,verification.retry_state,verification.created_at
		FROM subtitle_verifications verification JOIN workflows workflow ON workflow.id=verification.workflow_id JOIN media_items media ON media.id=workflow.media_id JOIN release_candidates candidate ON candidate.id=verification.candidate_id WHERE verification.altmount_job_id=$1`, jobID.String()).Scan(&idText, &workflowText, &jobText, &candidateText, &item.MediaTitle, &item.ReleaseTitle, &item.AttemptGeneration, &item.Status, &item.RequiredLanguages, &item.PreferredLanguages, &item.ObservedLanguages, &evidence, &reasons, &item.RetryState, &item.CreatedAt)
	if err != nil {
		return SubtitleVerificationRecord{}, err
	}
	item.ID, _ = uuid.Parse(idText)
	item.WorkflowID, _ = uuid.Parse(workflowText)
	item.AltMountJobID, _ = uuid.Parse(jobText)
	item.CandidateID, _ = uuid.Parse(candidateText)
	item.Evidence = append(json.RawMessage(nil), evidence...)
	item.FailureReasons = append(json.RawMessage(nil), reasons...)
	return item, nil
}

// retainedSubtitleReverifySQL is the read-side eligibility predicate for one
// unverified retained output the owner can re-check. The aliases are workflow,
// verification, job and media. RequestRetainedSubtitleReverification re-checks
// the same facts under lock; the verification list and the workflow summary
// share this string so the offered action can never drift from the write path.
const retainedSubtitleReverifySQL = `verification.status='unverified' AND workflow.state='waiting' AND workflow.attention_code='round_exhausted_waiting_new_identity' AND job.state='needs_attention' AND job.error_code='subtitle_requirements_unverified'
		AND job.workflow_id=verification.workflow_id
		AND EXISTS(SELECT 1 FROM workflow_retry_discovery discovery WHERE discovery.workflow_id=workflow.id AND discovery.state IN ('waiting','ready'))
		AND NOT EXISTS(SELECT 1 FROM altmount_jobs active_job WHERE active_job.workflow_id=workflow.id AND active_job.state IN ('intent','submitting','transport_unknown','queued','processing','streaming_ready','cancel_requested'))
		AND EXISTS(SELECT 1 FROM altmount_output_inventories inventory JOIN altmount_output_assets asset ON asset.inventory_id=inventory.id WHERE inventory.id=verification.inventory_id AND inventory.job_id=job.id)
		AND (media.kind<>'series' OR EXISTS(
			SELECT 1 FROM pack_expectation_sets expectation
			JOIN pack_evaluations evaluation ON evaluation.expectation_id=expectation.id AND evaluation.inventory_id=verification.inventory_id AND evaluation.evaluator_version=2 AND evaluation.verdict='verified'
			JOIN pack_content_groups content_group ON content_group.evaluation_id=evaluation.id
			JOIN pack_group_assets group_asset ON group_asset.group_id=content_group.id
			WHERE expectation.workflow_id=workflow.id
		))
		AND NOT EXISTS(SELECT 1 FROM library_link_versions WHERE workflow_id=workflow.id AND altmount_job_id=job.id)
		AND NOT EXISTS(SELECT 1 FROM audit_events WHERE action='subtitle.output_reverification_requested' AND aggregate_type='subtitle_verification' AND aggregate_id=verification.id)`

// ListSubtitleVerifications returns the newest results first, optionally for
// one workflow.
func (store *Store) ListSubtitleVerifications(ctx context.Context, limit int, workflowID *uuid.UUID) ([]SubtitleVerificationRecord, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	var workflowText any
	if workflowID != nil {
		workflowText = workflowID.String()
	}
	rows, err := store.Pool.Query(ctx, `SELECT verification.id::text,verification.workflow_id::text,verification.altmount_job_id::text,verification.candidate_id::text,media.title,candidate.title,verification.attempt_generation,verification.status,verification.required_languages,verification.preferred_languages,verification.observed_languages,verification.evidence,verification.failure_reasons,verification.retry_state,
		`+retainedSubtitleReverifySQL+`,verification.created_at
		FROM subtitle_verifications verification JOIN workflows workflow ON workflow.id=verification.workflow_id JOIN altmount_jobs job ON job.id=verification.altmount_job_id JOIN media_items media ON media.id=workflow.media_id JOIN release_candidates candidate ON candidate.id=verification.candidate_id WHERE $2::uuid IS NULL OR verification.workflow_id=$2::uuid ORDER BY verification.created_at DESC LIMIT $1`, limit, workflowText)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SubtitleVerificationRecord{}
	for rows.Next() {
		var item SubtitleVerificationRecord
		var idText, workflowText, jobText, candidateText string
		var evidence, reasons []byte
		if err := rows.Scan(&idText, &workflowText, &jobText, &candidateText, &item.MediaTitle, &item.ReleaseTitle, &item.AttemptGeneration, &item.Status, &item.RequiredLanguages, &item.PreferredLanguages, &item.ObservedLanguages, &evidence, &reasons, &item.RetryState, &item.CanReverify, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.WorkflowID, _ = uuid.Parse(workflowText)
		item.AltMountJobID, _ = uuid.Parse(jobText)
		item.CandidateID, _ = uuid.Parse(candidateText)
		item.Evidence = append(json.RawMessage(nil), evidence...)
		item.FailureReasons = append(json.RawMessage(nil), reasons...)
		result = append(result, item)
	}
	return result, rows.Err()
}
