package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) PersistSearch(ctx context.Context, search SearchContext, queryFingerprint []byte, evaluated []EvaluatedObservation, options SearchPersistenceOptions, now time.Time) (workflows.Workflow, error) {
	if !validSearchIndexerOutcomes(search.Indexers, options.IndexerOutcomes) {
		return workflows.Workflow{}, errors.New("search result does not cover its exact planned indexer set")
	}
	if options.PartialRetry != nil {
		planned := make([]uuid.UUID, 0, len(search.Indexers))
		for _, integration := range search.Indexers {
			planned = append(planned, integration.ID)
		}
		if options.PartialRetry.WorkflowID != search.Workflow.ID || options.PartialRetry.RoundID != search.SearchRoundID || !sameIndexerIDSet(options.PartialRetry.PlannedIndexerIDs, planned) {
			return workflows.Workflow{}, ErrSearchPartialRetryInvalid
		}
		plannedSet := make(map[uuid.UUID]bool, len(planned))
		for _, id := range planned {
			plannedSet[id] = true
		}
		for id := range options.PartialRetry.CompletedIndexers {
			if !plannedSet[id] {
				return workflows.Workflow{}, ErrSearchPartialRetryInvalid
			}
		}
		for id := range options.ReusedIndexerIDs {
			if !plannedSet[id] {
				return workflows.Workflow{}, ErrSearchPartialRetryInvalid
			}
		}
		expectedMode := "targeted"
		if options.RecoveryRescan {
			expectedMode = "recovery"
		}
		if options.PartialRetry.Mode != expectedMode {
			return workflows.Workflow{}, ErrSearchPartialRetryInvalid
		}
	}
	subtitlePolicy, err := subtitles.ParsePolicy(search.Policy)
	if err != nil {
		return workflows.Workflow{}, err
	}
	// Load soft ranking inputs (30-day indexer reliability and cached Danish
	// release-group shares) before starting the Serializable write transaction
	// so PersistSearch neither acquires relation-level SSI predicate locks on
	// altmount_jobs nor pins a second pool connection while holding the tx.
	rankOptions, err := loadIndexerReliability(ctx, store.Pool)
	if err != nil {
		return workflows.Workflow{}, err
	}
	danishRequired := slices.Contains(subtitlePolicy.Required, "da") || slices.Contains(subtitlePolicy.RequiredAudio, "da")
	danishAudioRequired := slices.Contains(subtitlePolicy.RequiredAudio, "da")
	if danishRequired {
		groups, groupErr := store.DanishGroupRecords(ctx)
		if groupErr != nil {
			return workflows.Workflow{}, groupErr
		}
		rankOptions.DanishGroupShare = groups.Shares(danishAudioRequired)
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return workflows.Workflow{}, err
	}
	defer transaction.Rollback(ctx)
	// Native results are admissible only for the exact commission/credential
	// snapshot that searched. Lock credentials before integrations, matching
	// credential replacement and commissioning lock order.
	for _, integration := range search.Indexers {
		if integration.Kind == "oldboys" {
			var stamp time.Time
			if err := transaction.QueryRow(ctx, `SELECT updated_at FROM oldboys_credentials WHERE singleton=true FOR SHARE`).Scan(&stamp); err != nil {
				return workflows.Workflow{}, err
			}
			var enabled bool
			var config []byte
			if err := transaction.QueryRow(ctx, `SELECT enabled,config FROM integration_instances WHERE id=$1 AND kind='oldboys' FOR SHARE`, integration.ID.String()).Scan(&enabled, &config); err != nil {
				return workflows.Workflow{}, err
			}
			var expected, actual map[string]any
			if json.Unmarshal(integration.Config, &expected) != nil || json.Unmarshal(config, &actual) != nil {
				return workflows.Workflow{}, ErrConcurrentModification
			}
			version, _ := actual["credentials_updated_at"].(string)
			configuredAt, parseErr := time.Parse(time.RFC3339Nano, version)
			if !enabled || parseErr != nil || !stamp.Equal(configuredAt) || !reflect.DeepEqual(expected, actual) {
				return workflows.Workflow{}, ErrConcurrentModification
			}
		}
	}
	if options.RecoveryRescan {
		var discoveryState, roundState string
		var persistedGeneration int64
		var workflowState workflows.State
		err := transaction.QueryRow(ctx, `SELECT discovery.state,discovery.rescan_generation,round.state,workflow.state
			FROM workflow_retry_discovery discovery
			JOIN acquisition_rounds round ON round.id=discovery.exhausted_round_id AND round.workflow_id=discovery.workflow_id
			JOIN workflows workflow ON workflow.id=discovery.workflow_id
			WHERE discovery.workflow_id=$1
			AND NOT EXISTS(SELECT 1 FROM altmount_jobs job WHERE job.workflow_id=workflow.id AND job.state IN ('intent','submitting','transport_unknown','queued','processing','streaming_ready','cancel_requested'))
			FOR UPDATE OF discovery,round,workflow`, search.Workflow.ID.String()).Scan(&discoveryState, &persistedGeneration, &roundState, &workflowState)
		if errors.Is(err, pgx.ErrNoRows) {
			return workflows.Workflow{}, ErrConcurrentModification
		}
		if err != nil {
			return workflows.Workflow{}, err
		}
		if discoveryState != "waiting" || persistedGeneration != options.RescanGeneration || roundState != "exhausted" || workflowState != workflows.StateWaiting {
			return workflows.Workflow{}, ErrConcurrentModification
		}
	} else {
		var roundText, roundBaseline string
		var roundPolicyVersion, currentRevision int64
		var currentState workflows.State
		err := transaction.QueryRow(ctx, `SELECT round.id::text,round.policy_version,round.upgrade_baseline_link_versions,
			workflow.state,workflow.revision
			FROM workflows workflow
			JOIN acquisition_rounds round ON round.workflow_id=workflow.id AND round.state='open'
			WHERE workflow.id=$1 FOR UPDATE OF workflow,round`, search.Workflow.ID.String()).Scan(&roundText, &roundPolicyVersion, &roundBaseline, &currentState, &currentRevision)
		if errors.Is(err, pgx.ErrNoRows) {
			return workflows.Workflow{}, ErrConcurrentModification
		}
		if err != nil {
			return workflows.Workflow{}, err
		}
		if search.OpenRound == nil || roundText != search.OpenRound.ID.String() || uint64(roundPolicyVersion) != search.PolicyVersion || currentState != search.Workflow.State || uint64(currentRevision) != search.Workflow.Revision {
			return workflows.Workflow{}, ErrConcurrentModification
		}
		var currentBaseline string
		if err := transaction.QueryRow(ctx, `SELECT COALESCE(string_agg(version.id::text,',' ORDER BY version.id),'') FROM workflows requested
			LEFT JOIN workflows published ON published.media_id=requested.media_id AND published.variant=requested.variant AND published.edition=requested.edition
			LEFT JOIN library_link_versions version ON version.workflow_id=published.id AND version.state='current'
			WHERE requested.id=$1`, search.Workflow.ID.String()).Scan(&currentBaseline); err != nil {
			return workflows.Workflow{}, err
		}
		if roundBaseline != currentBaseline {
			return workflows.Workflow{}, ErrConcurrentModification
		}
	}
	if options.Continuation {
		pending, err := store.hasPendingOwnerSearch(ctx, transaction, search.Workflow.ID, search.Workflow.Revision, uuid.UUID{})
		if err != nil {
			return workflows.Workflow{}, err
		}
		if pending {
			// An owner explicitly requested a fresh search after this
			// continuation was queued. Do not let the stale event reuse
			// completed-provider evidence and overwrite the owner's event.
			return workflows.Workflow{}, ErrConcurrentModification
		}
	}
	if options.PartialRetry != nil && len(options.PartialRetry.CompletedIndexers) > 0 {
		if err := store.validateSearchPartialEvidence(ctx, transaction, *options.PartialRetry); err != nil {
			return workflows.Workflow{}, err
		}
	}
	runID := uuid.NewV7()
	mode, runState := "targeted", "partial"
	if searchRunComplete(options.IndexerOutcomes) {
		runState = "complete"
	}
	if options.RecoveryRescan {
		mode = "recovery"
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$7)`, runID.String(), search.Workflow.ID.String(), mode, queryFingerprint, runState, int64(search.PolicyVersion), now.UTC()); err != nil {
		return workflows.Workflow{}, err
	}
	for _, outcome := range options.IndexerOutcomes {
		detail := strings.TrimSpace(outcome.Detail)
		detail = dbcore.TruncateText(detail, 300)
		var completedAt any
		if outcome.State != "planned" {
			completedAt = now.UTC()
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO search_run_indexers(search_run_id,indexer_instance_id,state,retry_at,detail,completed_at) VALUES($1,$2,$3,$4,NULLIF($5,''),$6)`, runID.String(), outcome.IndexerInstanceID.String(), outcome.State, outcome.RetryAt, detail, completedAt); err != nil {
			return workflows.Workflow{}, err
		}
	}
	observations := make([]releases.Observation, 0, len(evaluated))
	evaluations := make([]releases.Evaluation, 0, len(evaluated))
	candidateByObservation := map[uuid.UUID]uuid.UUID{}
	candidateSequenceByObservation := map[uuid.UUID]int64{}
	freshEvidence := map[uuid.UUID][]SearchCandidateEvidence{}
	for _, entry := range evaluated {
		observation := releases.SanitizeObservation(entry.Observation)
		evaluation := releases.SanitizeEvaluation(entry.Evaluation)
		sourceObservationID := observation.ID
		rawFields, _ := json.Marshal(observation.Fields)
		facts, _ := json.Marshal(observation.Facts)
		problems, _ := json.Marshal(observation.Problems)
		bodyHash, decodeErr := decodeHex(observation.BodyHash)
		if decodeErr != nil {
			bodyHash = sha256Bytes([]byte(observation.BodyHash))
		}
		var persistedObservationID uuid.UUID
		reusedID, reused, reuseErr := store.reusableObservation(ctx, transaction, search.Workflow.ID, observation.IndexerID, observation.NativeGUID, observation)
		if reuseErr != nil {
			return workflows.Workflow{}, reuseErr
		}
		storedCurrent := false
		if !reused && entry.Stored {
			if storedCurrent, err = storedObservationCurrent(ctx, transaction, observation); err != nil {
				return workflows.Workflow{}, err
			}
		}
		if reused {
			persistedObservationID = reusedID
		} else if storedCurrent {
			persistedObservationID = observation.ID
		} else {
			persistedObservationID, err = insertReleaseObservation(ctx, transaction, observation, bodyHash, rawFields, facts, problems)
			if err != nil {
				return workflows.Workflow{}, err
			}
		}
		candidateID := uuid.NewV7()
		var returned string
		var firstSeenSequence int64
		locatorReference := indexers.DownloadLocatorReference(observation.DownloadURL, observation.NativeGUID)
		if entry.Stored && entry.LocatorRef != "" {
			locatorReference = entry.LocatorRef
		}
		err = transaction.QueryRow(ctx, `INSERT INTO release_candidates(id,workflow_id,search_run_id,observation_id,indexer_instance_id,native_key,title,download_locator_ref,created_at,first_observed_at,last_observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$9,$9)
			ON CONFLICT(workflow_id,indexer_instance_id,native_key) DO UPDATE SET
				search_run_id=CASE WHEN $10 THEN release_candidates.search_run_id ELSE EXCLUDED.search_run_id END,
				observation_id=CASE WHEN $10 THEN release_candidates.observation_id ELSE EXCLUDED.observation_id END,
				title=CASE WHEN $10 THEN release_candidates.title ELSE EXCLUDED.title END,
				download_locator_ref=CASE WHEN $10 THEN release_candidates.download_locator_ref ELSE EXCLUDED.download_locator_ref END,
				last_observed_at=CASE WHEN $10 THEN release_candidates.last_observed_at ELSE GREATEST(release_candidates.last_observed_at,EXCLUDED.last_observed_at) END,
				observation_count=CASE WHEN $10 THEN release_candidates.observation_count ELSE release_candidates.observation_count+1 END
			RETURNING id::text,first_seen_sequence`, candidateID.String(), search.Workflow.ID.String(), runID.String(), persistedObservationID.String(), observation.IndexerID.String(), observation.NativeGUID, observation.Title, locatorReference, now.UTC(), entry.Reused).Scan(&returned, &firstSeenSequence)
		if err != nil {
			return workflows.Workflow{}, err
		}
		candidateID, _ = uuid.Parse(returned)
		candidateByObservation[sourceObservationID] = candidateID
		candidateSequenceByObservation[sourceObservationID] = firstSeenSequence
		if entry.ProviderResult {
			freshEvidence[observation.IndexerID] = appendUniqueCandidateEvidence(freshEvidence[observation.IndexerID], SearchCandidateEvidence{CandidateID: candidateID, ObservationID: persistedObservationID})
		}
		reasons, _ := json.Marshal(evaluation.Explanations)
		if _, err := transaction.Exec(ctx, `INSERT INTO candidate_decisions(workflow_id,candidate_id,policy_version,verdict,score,reasons,actor,decided_at) VALUES($1,$2,$3,$4,$5,$6,'policy',$7) ON CONFLICT(workflow_id,candidate_id,policy_version) DO UPDATE SET verdict=EXCLUDED.verdict,score=EXCLUDED.score,reasons=EXCLUDED.reasons,decided_at=EXCLUDED.decided_at`, search.Workflow.ID.String(), candidateID.String(), int64(search.PolicyVersion), evaluation.Verdict, evaluation.Score, string(reasons), now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
		observations = append(observations, observation)
		evaluations = append(evaluations, evaluation)
	}
	nextCompleted := map[uuid.UUID][]SearchCandidateEvidence{}
	if options.PartialRetry != nil {
		nextCompleted = cloneSearchPartialEvidence(options.PartialRetry.CompletedIndexers)
		for _, outcome := range options.IndexerOutcomes {
			if outcome.State != "succeeded" || options.ReusedIndexerIDs[outcome.IndexerInstanceID] {
				continue
			}
			nextCompleted[outcome.IndexerInstanceID] = append([]SearchCandidateEvidence(nil), freshEvidence[outcome.IndexerInstanceID]...)
		}
	}
	var ranked []releases.Evaluation
	if danishRequired {
		ranked = releases.RankForDanishSubtitlesWith(observations, evaluations, rankOptions)
	} else {
		ranked = releases.RankWith(observations, evaluations, rankOptions)
	}
	if options.RecoveryRescan {
		partialNext, err := store.persistRecoveryDiscovery(ctx, transaction, search, ranked, candidateByObservation, candidateSequenceByObservation, options, now)
		if err != nil {
			return workflows.Workflow{}, err
		}
		if options.PartialRetry != nil {
			if err := persistSearchPartialRetryState(ctx, transaction, *options.PartialRetry, nextCompleted, partialNext, now); err != nil {
				return workflows.Workflow{}, err
			}
		}
		if err := transaction.Commit(ctx); err != nil {
			return workflows.Workflow{}, err
		}
		return search.Workflow, nil
	}
	selectedEvaluation, to, selectionErr := selectRankedCandidate(ranked,
		func(evaluation releases.Evaluation) (bool, error) {
			candidate := candidateByObservation[evaluation.ObservationID]
			var alreadyAttempted bool
			if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflow_attempted_releases WHERE workflow_id=$1 AND candidate_id=$2)
				OR EXISTS(SELECT 1 FROM workflow_release_exclusions e JOIN acquisition_rounds r ON r.id=e.retrieval_round_id AND r.state='open'
				 JOIN release_candidates c ON c.id=$2 AND c.workflow_id=$1
				 WHERE e.workflow_id=$1 AND e.indexer_instance_id=c.indexer_instance_id AND e.retrieval_error_code IN ('newznab_http_401','newznab_http_403','oldboys_http_401','oldboys_http_403')) OR EXISTS(SELECT 1 FROM release_candidates c WHERE c.workflow_id=$1 AND c.id=$2 AND `+knownSubtitleFailureSQL("c")+`)`, search.Workflow.ID.String(), candidate.String()).Scan(&alreadyAttempted); err != nil {
				return false, err
			}
			return alreadyAttempted, nil
		},
		func(evaluation releases.Evaluation) bool {
			return search.OpenRound == nil || search.OpenRound.Ordinal <= 1 || candidateSequenceByObservation[evaluation.ObservationID] > search.OpenRound.NoveltyCutoffSequence
		})
	if selectionErr != nil {
		return workflows.Workflow{}, selectionErr
	}
	var selected *uuid.UUID
	if selectedEvaluation != nil {
		candidate := candidateByObservation[selectedEvaluation.ObservationID]
		selected = &candidate
	}
	var currentState workflows.State
	var revision int64
	if err := transaction.QueryRow(ctx, `SELECT state,revision FROM workflows WHERE id=$1 FOR UPDATE`, search.Workflow.ID.String()).Scan(&currentState, &revision); err != nil {
		return workflows.Workflow{}, err
	}
	if currentState != workflows.StateSearching {
		return workflows.Workflow{}, ErrConcurrentModification
	}
	if _, allowed := map[workflows.State]bool{workflows.StateCandidateSelected: true, workflows.StateWaiting: true, workflows.StateHeld: true, workflows.StateNeedsAttention: true}[to]; !allowed {
		return workflows.Workflow{}, workflows.ErrInvalidTransition
	}
	newRevision := revision + 1
	var selectedValue any
	if selected != nil {
		selectedValue = selected.String()
	}
	var attentionCode, attentionDetail any
	if to == workflows.StateHeld {
		// Held means at least one candidate was observed but none satisfied
		// the required release evidence. That is a recoverable, paced no-
		// selection outcome, not a terminal failure, so it schedules the same
		// bounded retry as waiting and records why the owner is seeing held.
		attentionDetail = "Releases were observed but none satisfied the required release evidence; a paced retry is scheduled."
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,selected_release_id=$3,revision=$4,updated_at=$5,attention_code=$7,attention_detail=$8 WHERE id=$1 AND revision=$6`, search.Workflow.ID.String(), to, selectedValue, newRevision, now.UTC(), revision, attentionCode, attentionDetail); err != nil {
		return workflows.Workflow{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,'targeted search evaluated','policy',$5)`, search.Workflow.ID.String(), newRevision, currentState, to, now.UTC()); err != nil {
		return workflows.Workflow{}, err
	}
	if selected != nil {
		if _, err := transaction.Exec(ctx, `INSERT INTO candidate_selections(workflow_id,candidate_id,selected_at,actor,reason) VALUES($1,$2,$3,'policy','highest eligible evidence score') ON CONFLICT(workflow_id) DO UPDATE SET candidate_id=EXCLUDED.candidate_id,selected_at=EXCLUDED.selected_at,actor=EXCLUDED.actor,reason=EXCLUDED.reason`, search.Workflow.ID.String(), selected.String(), now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
		payload, _ := json.Marshal(map[string]string{"workflow_id": search.Workflow.ID.String(), "candidate_id": selected.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'release.retrieve_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), search.Workflow.ID.String(), newRevision, string(payload), now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
	} else if to == workflows.StateWaiting || to == workflows.StateHeld {
		retryReason := "no eligible release yet"
		if to == workflows.StateHeld {
			retryReason = "observed releases were held by required evidence; retrying"
		}
		payload, _ := json.Marshal(map[string]string{"workflow_id": search.Workflow.ID.String(), "reason": retryReason})
		var roundRuns int
		if err := transaction.QueryRow(ctx, `SELECT count(*) FROM search_runs run JOIN acquisition_rounds round ON round.workflow_id=run.workflow_id AND round.state='open'
			WHERE run.workflow_id=$1 AND run.mode='targeted' AND run.state='complete' AND run.started_at>=round.opened_at`, search.Workflow.ID.String()).Scan(&roundRuns); err != nil {
			return workflows.Workflow{}, err
		}
		nextSearchAt := now.UTC().Add(noSelectionRetryDelay(roundRuns, recentRelease(search.Media.Year, now)))
		var priorSubmissions int
		if err := transaction.QueryRow(ctx, `SELECT count(*) FROM altmount_jobs WHERE workflow_id=$1`, search.Workflow.ID.String()).Scan(&priorSubmissions); err != nil {
			return workflows.Workflow{}, err
		}
		if priorSubmissions > 0 {
			nextSearchAt = retryDiscoveryAt(search.Workflow.ID, int64(newRevision), 0, now)
		}
		if !searchRunComplete(options.IndexerOutcomes) {
			retryReason = "Search incomplete: some indexers were deferred or failed; retrying."
			partialAt, err := incompleteRetryAfterStreak(ctx, transaction, search.Workflow.ID, incompleteSearchRetryAt(options.IndexerOutcomes, now), nextSearchAt)
			if err != nil {
				return workflows.Workflow{}, err
			}
			nextSearchAt = partialAt
			payload, _ = json.Marshal(map[string]any{"workflow_id": search.Workflow.ID.String(), "reason": retryReason, "partial_retry": true})
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'workflow.search_requested',$4,$5,$6) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), search.Workflow.ID.String(), newRevision, string(payload), now.UTC(), nextSearchAt); err != nil {
			return workflows.Workflow{}, err
		}
	}
	if err := saveRecentSearchAnswer(ctx, transaction, options.PartialRetry, nextCompleted, options.ReusedIndexerIDs, selected != nil && searchRunComplete(options.IndexerOutcomes), now); err != nil {
		return workflows.Workflow{}, err
	}
	if options.PartialRetry != nil {
		partialNext := selected == nil && (to == workflows.StateWaiting || to == workflows.StateHeld) && !searchRunComplete(options.IndexerOutcomes)
		if err := persistSearchPartialRetryState(ctx, transaction, *options.PartialRetry, nextCompleted, partialNext, now); err != nil {
			return workflows.Workflow{}, err
		}
	}
	if err := transaction.Commit(ctx); err != nil {
		return workflows.Workflow{}, err
	}
	search.Workflow.State = to
	search.Workflow.Revision = uint64(newRevision)
	search.Workflow.SelectedRelease = selected
	search.Workflow.UpdatedAt = now.UTC()
	return search.Workflow, nil
}
