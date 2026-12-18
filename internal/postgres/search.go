package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

type SearchContext struct {
	Workflow            workflows.Workflow
	Variant             string
	Media               catalog.MediaItem
	PolicyVersion       uint64
	Policy              json.RawMessage
	CurrentRelease      *releases.Observation
	CurrentLinkVersions string
	Indexers            []Integration
	Blocks              []ReleaseBlock
	Exclusions          []WorkflowReleaseExclusion
	OpenRound           *AcquisitionRound
	// SearchRoundID is the open round for targeted searches or the exhausted
	// discovery round for recovery. It scopes durable partial-retry evidence.
	SearchRoundID uuid.UUID
	// Complete searches rotate query titles; partial coverage retries keep the
	// same title instead of skipping an alias before every provider saw it.
	CompleteSearches uint64
	EpisodeNumbering packs.EpisodeNumbering
	// SeasonLastEpisode is the last episode of the workflow's frozen season
	// expectation, or 0 when none is known.
	SeasonLastEpisode int
	// ProfilePolicyVersion is the quality profile's current version. It can
	// differ from PolicyVersion, which follows the open round's snapshot.
	ProfilePolicyVersion uint64
	// RoundPolicyCurrent is true when the open round runs under the profile's
	// current rules: the same version, or an identical frozen policy after an
	// edit that left the rules alone (a rename or a default change).
	RoundPolicyCurrent bool
	// RepairBrokenTitles are release titles whose published files lost their
	// Usenet articles; this workflow acquires their replacement (AltMount
	// repair). Search rejects these exact titles and does not require the
	// replacement to improve on the broken publication.
	RepairBrokenTitles []string
	// Edition is the workflow's library edition ("standard" or "4k"). A 4K
	// edition accepts only 2160p releases.
	Edition string
	// FourKEditionExists reports, for a standard workflow, that the same movie
	// or season is also kept in a 4K edition. The standard copy is then kept
	// at 1080p or lower instead of becoming a second 4K copy.
	FourKEditionExists bool
}

type SearchIndexerOutcome struct {
	IndexerInstanceID uuid.UUID
	State             string
	RetryAt           *time.Time
	Detail            string
}

type SearchPersistenceOptions struct {
	RecoveryRescan   bool
	RescanGeneration int64
	IndexerOutcomes  []SearchIndexerOutcome
	// PartialRetry is the durable chain for this search. It is nil for direct
	// repository callers that do not have a search round/intent.
	PartialRetry *SearchPartialRetry
	// ReusedIndexerIDs marks completed providers whose evidence was loaded
	// instead of queried during this attempt.
	ReusedIndexerIDs map[uuid.UUID]bool
	// Continuation is true only for a targeted automatic incomplete-run event.
	// Recovery discovery uses RescanGeneration instead; it must not treat a
	// waiting workflow's paced search event as an owner supersede.
	Continuation bool
}

type WorkflowReleaseExclusion struct {
	CandidateID        uuid.UUID
	IndexerInstanceID  uuid.UUID
	NativeKey          string
	FailureKind        string
	Reason             string
	ReleaseTitle       string
	SubtitleUnverified bool
}

func (item WorkflowReleaseExclusion) Matches(indexerID uuid.UUID, nativeKey string) bool {
	return item.IndexerInstanceID == indexerID && item.NativeKey == nativeKey
}

// A completed subtitle inspection also applies to exact-title cross-posts.
// Retrieval and infrastructure failures retain their provider/native scope.
func (item WorkflowReleaseExclusion) MatchesTitle(title string) bool {
	return (item.FailureKind == "subtitle_verification" || item.FailureKind == "movie_primary_ambiguous") && item.SubtitleUnverified &&
		strings.TrimSpace(item.ReleaseTitle) != "" && strings.EqualFold(strings.TrimSpace(item.ReleaseTitle), strings.TrimSpace(title))
}

type EvaluatedObservation struct {
	Observation releases.Observation
	Evaluation  releases.Evaluation
	// ProviderResult is true only for observations returned by a provider in
	// this execution. Held-candidate re-evaluations must never be recorded as
	// fresh provider coverage.
	ProviderResult bool
	// Reused is true for evidence carried from an earlier successful provider
	// in the same partial-retry chain. Reused evidence must not move the
	// candidate's observation pointer or inflate its observation count.
	Reused bool
	// Stored is true when Observation.ID already names a stored
	// release_observations row: a shared season answer stored the provider's
	// result once for every episode of the season.
	Stored bool
	// LocatorRef is the download locator reference the provider returned with
	// a Stored observation (stored observations do not carry the download URL).
	LocatorRef string
}

func (store *Store) LoadSearchContext(ctx context.Context, workflowID uuid.UUID) (SearchContext, error) {
	var result SearchContext
	var workflowText, mediaText, rootText, profileText string
	var selectedText, attemptText, clientText *string
	var workflowRevision, mediaRevision, policyVersion int64
	var year *int16
	var policy []byte
	err := store.Pool.QueryRow(ctx, `SELECT w.id::text,w.media_id::text,w.state,w.root_id::text,w.quality_profile_id::text,w.download_client_id::text,w.selected_release_id::text,w.grab_attempt_id::text,w.revision,w.created_at,w.updated_at,w.variant,m.kind,m.title,m.year,m.revision,m.created_at,m.updated_at,p.policy_version,p.policy,w.edition,
		w.edition='standard' AND EXISTS(SELECT 1 FROM workflows other WHERE other.media_id=w.media_id AND other.edition='4k' AND (other.terminal_at IS NULL OR other.state='plex_confirmed')
			AND (other.variant=w.variant OR (other.variant LIKE 'season:%' AND w.variant LIKE 'season:%' AND left(other.variant,9)=left(w.variant,9))))
		FROM workflows w JOIN media_items m ON m.id=w.media_id JOIN quality_profiles p ON p.id=w.quality_profile_id WHERE w.id=$1`, workflowID.String()).Scan(&workflowText, &mediaText, &result.Workflow.State, &rootText, &profileText, &clientText, &selectedText, &attemptText, &workflowRevision, &result.Workflow.CreatedAt, &result.Workflow.UpdatedAt, &result.Variant, &result.Media.Kind, &result.Media.Title, &year, &mediaRevision, &result.Media.CreatedAt, &result.Media.UpdatedAt, &policyVersion, &policy, &result.Edition, &result.FourKEditionExists)
	if errors.Is(err, pgx.ErrNoRows) {
		return SearchContext{}, ErrNotFound
	}
	if err != nil {
		return SearchContext{}, err
	}
	result.Workflow.ID, _ = uuid.Parse(workflowText)
	result.Workflow.MediaID, _ = uuid.Parse(mediaText)
	result.Workflow.RootID, _ = uuid.Parse(rootText)
	result.Workflow.QualityProfileID, _ = uuid.Parse(profileText)
	result.Workflow.Revision = uint64(workflowRevision)
	if clientText != nil {
		result.Workflow.DownloadClientID, _ = uuid.Parse(*clientText)
	}
	if selectedText != nil {
		parsed, parseErr := uuid.Parse(*selectedText)
		if parseErr != nil {
			return SearchContext{}, parseErr
		}
		result.Workflow.SelectedRelease = &parsed
	}
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return SearchContext{}, parseErr
		}
		result.Workflow.GrabAttemptID = &parsed
	}
	result.Media.ID = result.Workflow.MediaID
	result.Media.Revision = uint64(mediaRevision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.PolicyVersion = uint64(policyVersion)
	result.ProfilePolicyVersion = uint64(policyVersion)
	result.Policy = append(json.RawMessage(nil), policy...)
	result.Media.Identities, err = store.Identities(ctx, result.Media.ID)
	if err != nil {
		return SearchContext{}, err
	}
	result.Media.Metadata, err = store.metadata(ctx, result.Media.ID)
	if err != nil {
		return SearchContext{}, err
	}
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM search_runs WHERE workflow_id=$1 AND state='complete'`, workflowID.String()).Scan(&result.CompleteSearches); err != nil {
		return SearchContext{}, err
	}
	if result.Media.Kind == catalog.KindSeries {
		result.EpisodeNumbering, err = store.WorkflowEpisodeNumbering(ctx, workflowID)
		if err != nil {
			return SearchContext{}, err
		}
		result.SeasonLastEpisode, err = seasonLastEpisode(ctx, store.Pool, workflowID)
		if err != nil {
			return SearchContext{}, err
		}
	}
	var currentObservation releases.Observation
	var currentObservationText, currentIndexerText, currentWorkflowText string
	var currentFacts []byte
	err = store.Pool.QueryRow(ctx, `SELECT observation.id::text,observation.indexer_instance_id::text,observation.native_guid,observation.title,observation.normalized_facts,current_workflow.id::text
		FROM library_link_versions version
		JOIN workflows current_workflow ON current_workflow.id=version.workflow_id
		JOIN release_candidates candidate ON candidate.id=current_workflow.selected_release_id
		JOIN release_observations observation ON observation.id=candidate.observation_id
		WHERE current_workflow.media_id=$1 AND current_workflow.variant=$2 AND current_workflow.edition=$3 AND version.state='current'
		ORDER BY version.verified_at DESC,version.id LIMIT 1`, result.Media.ID.String(), result.Variant, result.Edition).Scan(&currentObservationText, &currentIndexerText, &currentObservation.NativeGUID, &currentObservation.Title, &currentFacts, &currentWorkflowText)
	if err == nil {
		currentObservation.ID, _ = uuid.Parse(currentObservationText)
		currentObservation.IndexerID, _ = uuid.Parse(currentIndexerText)
		if err := json.Unmarshal(currentFacts, &currentObservation.Facts); err != nil {
			var legacyEmpty map[string]any
			if objectErr := json.Unmarshal(currentFacts, &legacyEmpty); objectErr != nil || len(legacyEmpty) != 0 {
				return SearchContext{}, err
			}
		}
		var observedLanguages, audioLanguages []string
		languageErr := store.Pool.QueryRow(ctx, `SELECT observed_languages,
			COALESCE((SELECT array_agg(DISTINCT track->>'canonical_language') FROM jsonb_array_elements(COALESCE(evidence->'videos','[]'::jsonb)) video,
				jsonb_array_elements(COALESCE(video->'media_info'->'audio_tracks','[]'::jsonb)) track WHERE COALESCE(track->>'canonical_language','')<>''),'{}')
			FROM subtitle_verifications WHERE workflow_id=$1 AND status='verified' ORDER BY attempt_generation DESC LIMIT 1`, currentWorkflowText).Scan(&observedLanguages, &audioLanguages)
		if languageErr != nil && !errors.Is(languageErr, pgx.ErrNoRows) {
			return SearchContext{}, languageErr
		}
		if languageErr == nil {
			// Verified output inspection is the truth about the published
			// release, including "no subtitles": it replaces any title-inferred
			// language so a newly required language is judged as missing.
			if len(observedLanguages) == 0 {
				observedLanguages = []string{releases.NoSubtitleLanguageObserved}
			}
			currentObservation.Facts = upsertReleaseFact(currentObservation.Facts, releases.Fact{Name: "subtitle_languages", Values: observedLanguages, State: releases.FactObserved})
			if len(audioLanguages) > 0 {
				currentObservation.Facts = upsertReleaseFact(currentObservation.Facts, releases.Fact{Name: "audio_languages", Values: audioLanguages, State: releases.FactObserved})
			}
		}
		result.CurrentRelease = &currentObservation
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return SearchContext{}, err
	}
	if err := store.Pool.QueryRow(ctx, `SELECT COALESCE(string_agg(version.id::text,',' ORDER BY version.id),'')
		FROM workflows published JOIN library_link_versions version ON version.workflow_id=published.id AND version.state='current'
		WHERE published.media_id=$1 AND published.variant=$2 AND published.edition=$3`, result.Media.ID.String(), result.Variant, result.Edition).Scan(&result.CurrentLinkVersions); err != nil {
		return SearchContext{}, err
	}
	all, err := store.ListIntegrations(ctx)
	if err != nil {
		return SearchContext{}, err
	}
	for _, integration := range all {
		var config struct {
			ModeVerified bool `json:"mode_verified"`
		}
		if (integration.Kind == "newznab" || integration.Kind == "oldboys" && OldBoysMediaAllowed(result.Media)) && integration.Enabled && json.Unmarshal(integration.Config, &config) == nil && config.ModeVerified {
			result.Indexers = append(result.Indexers, integration)
		}
	}
	result.Blocks, err = store.ListActiveReleaseBlocks(ctx, result.Media.ID, result.Variant, time.Now().UTC())
	if err != nil {
		return SearchContext{}, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT exclusion.candidate_id::text,exclusion.indexer_instance_id::text,exclusion.native_key,exclusion.failure_kind,exclusion.reason,candidate.title,COALESCE(verification.status='unverified',false)
		FROM workflow_release_exclusions exclusion JOIN release_candidates candidate ON candidate.id=exclusion.candidate_id AND candidate.workflow_id=exclusion.workflow_id
		LEFT JOIN subtitle_verifications verification ON
		 (verification.id=exclusion.verification_id OR (exclusion.failure_kind='movie_primary_ambiguous' AND verification.candidate_id=candidate.id))
		 AND verification.workflow_id=exclusion.workflow_id
		WHERE exclusion.workflow_id=$1 ORDER BY exclusion.created_at`, result.Workflow.ID.String())
	if err != nil {
		return SearchContext{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item WorkflowReleaseExclusion
		var candidateText, indexerText string
		if err := rows.Scan(&candidateText, &indexerText, &item.NativeKey, &item.FailureKind, &item.Reason, &item.ReleaseTitle, &item.SubtitleUnverified); err != nil {
			return SearchContext{}, err
		}
		item.CandidateID, _ = uuid.Parse(candidateText)
		item.IndexerInstanceID, _ = uuid.Parse(indexerText)
		result.Exclusions = append(result.Exclusions, item)
	}
	if err := rows.Err(); err != nil {
		return SearchContext{}, err
	}
	var round AcquisitionRound
	var roundText string
	var roundPolicyVersion int64
	err = store.Pool.QueryRow(ctx, `SELECT round.id::text,round.round_ordinal,round.state,round.attempt_limit_snapshot,round.novelty_cutoff_sequence,round.policy_version,round.policy_snapshot,round.upgrade_baseline_link_versions,
		`+roundPolicyCurrentSQL("round", "profile")+`
		FROM acquisition_rounds round JOIN workflows workflow ON workflow.id=round.workflow_id JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
		WHERE round.workflow_id=$1 AND round.state='open'`, result.Workflow.ID.String()).Scan(&roundText, &round.Ordinal, &round.State, &round.AttemptLimit, &round.NoveltyCutoffSequence, &roundPolicyVersion, &round.Policy, &round.UpgradeBaseline, &result.RoundPolicyCurrent)
	if err == nil {
		round.ID, _ = uuid.Parse(roundText)
		round.PolicyVersion = uint64(roundPolicyVersion)
		result.OpenRound = &round
		result.SearchRoundID = round.ID
		result.PolicyVersion = round.PolicyVersion
		result.Policy = append(json.RawMessage(nil), round.Policy...)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return SearchContext{}, err
	} else {
		var discoveryRoundText string
		err = store.Pool.QueryRow(ctx, `SELECT round.id::text,round.policy_version,round.policy_snapshot
			FROM workflow_retry_discovery discovery
			JOIN acquisition_rounds round ON round.id=discovery.exhausted_round_id AND round.workflow_id=discovery.workflow_id
			WHERE discovery.workflow_id=$1 AND discovery.state IN ('waiting','ready') AND round.state='exhausted'`, result.Workflow.ID.String()).Scan(&discoveryRoundText, &roundPolicyVersion, &result.Policy)
		if err == nil {
			result.SearchRoundID, _ = uuid.Parse(discoveryRoundText)
			result.PolicyVersion = uint64(roundPolicyVersion)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return SearchContext{}, err
		}
	}
	if result.RepairBrokenTitles, err = store.RepairBrokenReleaseTitles(ctx, result.Workflow.ID); err != nil {
		return SearchContext{}, err
	}
	return result, nil
}
