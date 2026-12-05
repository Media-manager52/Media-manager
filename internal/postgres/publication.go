package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

type PublicationAsset struct {
	ID           uuid.UUID
	RelativePath string
	Size         int64
	Episodes     []packs.ExpectedEpisode
	Companions   []PublicationCompanion
}

type PublicationCompanion struct {
	AssetID         uuid.UUID
	RelativePath    string
	Language        string
	Forced          *bool
	HearingImpaired *bool
}

type PublicationContext struct {
	Workflow              workflows.Workflow
	Media                 catalog.MediaItem
	Root                  LibraryRoot
	AltMount              Integration
	InventoryRootRelative string
	Assets                []PublicationAsset
	Technical             []string
	ReleaseToken          string
}

type PublicationVersion struct {
	ID                  uuid.UUID
	AssetID             uuid.UUID
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
	State               string
	Generation          int
}

type PublicationPlan struct {
	AssetID             uuid.UUID
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
	Companions          []PublicationCompanionPlan
}

type PublicationCompanionPlan struct {
	AssetID             uuid.UUID
	Language            string
	Forced              *bool
	HearingImpaired     *bool
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
}

func (store *Store) LoadPublicationContext(ctx context.Context, workflowID, jobID uuid.UUID) (PublicationContext, error) {
	workflow, err := store.GetWorkflow(ctx, workflowID)
	if err != nil {
		return PublicationContext{}, err
	}
	if workflow.State == workflows.StatePlexScanning || workflow.State == workflows.StatePlexConfirmed {
		return PublicationContext{Workflow: workflow}, nil
	}
	if workflow.State != workflows.StateImportComplete && workflow.State != workflows.StateVerifying && workflow.State != workflows.StatePublishing {
		return PublicationContext{}, ErrConcurrentModification
	}
	if workflow.GrabAttemptID == nil || *workflow.GrabAttemptID != jobID {
		return PublicationContext{}, ErrConcurrentModification
	}
	if workflow.SelectedRelease == nil {
		return PublicationContext{}, errors.New("publication has no selected release identity")
	}
	var currentJob bool
	if err := store.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM altmount_jobs job
		JOIN workflows workflow ON workflow.id=job.workflow_id
		WHERE job.id=$1 AND job.workflow_id=$2 AND job.candidate_id=workflow.selected_release_id AND job.state='import_complete'
	)`, jobID.String(), workflowID.String()).Scan(&currentJob); err != nil {
		return PublicationContext{}, err
	}
	if !currentJob {
		return PublicationContext{}, ErrConcurrentModification
	}
	var result PublicationContext
	result.Workflow = workflow
	var mediaID string
	var year *int16
	var revision int64
	err = store.Pool.QueryRow(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE id=$1`, workflow.MediaID.String()).Scan(&mediaID, &result.Media.Kind, &result.Media.Title, &year, &revision, &result.Media.CreatedAt, &result.Media.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicationContext{}, ErrNotFound
	}
	if err != nil {
		return PublicationContext{}, err
	}
	result.Media.ID, _ = uuid.Parse(mediaID)
	result.Media.Revision = uint64(revision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.Media.Identities, err = store.identities(ctx, result.Media.ID)
	if err != nil {
		return PublicationContext{}, err
	}
	result.ReleaseToken = releaseToken(*workflow.SelectedRelease)
	var factsBody []byte
	if factErr := store.Pool.QueryRow(ctx, `SELECT observation.normalized_facts FROM release_candidates candidate JOIN release_observations observation ON observation.id=candidate.observation_id WHERE candidate.id=$1`, workflow.SelectedRelease.String()).Scan(&factsBody); factErr == nil {
		var facts []releases.Fact
		if json.Unmarshal(factsBody, &facts) == nil {
			for _, fact := range facts {
				if fact.State == releases.FactConflicting || fact.State == releases.FactUnknown {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(fact.Name)) {
				case "resolution", "source", "video_codec", "dynamic_range", "audio_codec":
					result.Technical = append(result.Technical, fact.Values...)
				}
			}
		}
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return PublicationContext{}, err
	}
	for _, root := range roots {
		if root.ID == workflow.RootID && root.Enabled {
			result.Root = root
			break
		}
	}
	if result.Root.ID == (uuid.UUID{}) || result.Root.PlexInstanceID == nil || result.Root.PlexLibraryID == "" {
		return PublicationContext{}, errors.New("library root has no enabled Plex mapping")
	}
	result.AltMount, err = store.Integration(ctx, workflow.DownloadClientID)
	if err != nil {
		return PublicationContext{}, err
	}
	if result.AltMount.Kind != "altmount" || !result.AltMount.Enabled {
		return PublicationContext{}, errors.New("workflow does not use an enabled AltMount client")
	}
	var inventoryID string
	err = store.Pool.QueryRow(ctx, `SELECT inventory.id::text,inventory.root_relative
		FROM altmount_output_inventories inventory
		WHERE inventory.job_id=$1
		ORDER BY inventory.generation DESC,inventory.frozen_at DESC,inventory.id DESC LIMIT 1`, jobID.String()).Scan(&inventoryID, &result.InventoryRootRelative)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicationContext{}, ErrNotFound
	}
	if err != nil {
		return PublicationContext{}, err
	}
	var verificationID string
	var verificationStatus string
	if err := store.Pool.QueryRow(ctx, `SELECT id::text,status FROM subtitle_verifications WHERE altmount_job_id=$1 AND inventory_id=$2`, jobID.String(), inventoryID).Scan(&verificationID, &verificationStatus); err != nil {
		return PublicationContext{}, err
	}
	if verificationStatus != "verified" {
		return PublicationContext{}, errors.New("AltMount output subtitle requirements are not verified")
	}
	if result.Media.Kind == catalog.KindMovie {
		// Publish the file actually inspected, not a new largest-file guess over
		// the inventory (which may also contain sizeable, unverified extras).
		rows, queryErr := store.Pool.Query(ctx, `SELECT asset.id::text,asset.relative_path,asset.size_bytes FROM altmount_output_assets asset
			WHERE asset.inventory_id=$1 AND EXISTS(
			 SELECT 1 FROM subtitle_verifications verification,jsonb_array_elements(verification.evidence->'videos') video
			 WHERE verification.id=$2 AND verification.status='verified' AND verification.inventory_id=asset.inventory_id
			 AND video->>'asset_id'=asset.id::text AND video->>'relative_path'=asset.relative_path)
			ORDER BY asset.size_bytes DESC,asset.relative_path`, inventoryID, verificationID)
		if queryErr != nil {
			return PublicationContext{}, queryErr
		}
		defer rows.Close()
		for rows.Next() {
			var asset PublicationAsset
			var idText string
			if err := rows.Scan(&idText, &asset.RelativePath, &asset.Size); err != nil {
				return PublicationContext{}, err
			}
			asset.ID, _ = uuid.Parse(idText)
			if playablePublicationAsset(asset.RelativePath) && !packs.IsSample(asset.RelativePath) {
				result.Assets = append(result.Assets, asset)
			}
		}
		if err := rows.Err(); err != nil {
			return PublicationContext{}, err
		}
		if len(result.Assets) != 1 {
			return PublicationContext{}, errors.New("movie verification does not identify exactly one playable media asset")
		}
		result.Assets = result.Assets[:1]
		if err := store.loadPublicationCompanions(ctx, verificationID, &result); err != nil {
			return PublicationContext{}, err
		}
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT group_row.id,asset.id::text,asset.relative_path,asset.size_bytes,episode.season,episode.episode,COALESCE(expected.provider_episode_id,''),COALESCE(expected.title,'')
		FROM pack_evaluations evaluation
		JOIN pack_content_groups group_row ON group_row.evaluation_id=evaluation.id
		JOIN pack_group_assets group_asset ON group_asset.group_id=group_row.id
		JOIN altmount_output_assets asset ON asset.id=group_asset.asset_id
		JOIN pack_group_episodes episode ON episode.group_id=group_row.id
		LEFT JOIN pack_expected_episodes expected ON expected.expectation_id=evaluation.expectation_id AND expected.season=episode.season AND expected.episode=episode.episode
		WHERE evaluation.inventory_id=$1 AND evaluation.verdict='verified'
		ORDER BY group_row.ordinal,asset.relative_path,episode.season,episode.episode`, inventoryID)
	if err != nil {
		return PublicationContext{}, err
	}
	defer rows.Close()
	groupIndex := make(map[string]int)
	for rows.Next() {
		var groupID, assetID, relativePath, providerEpisodeID, title string
		var size int64
		var season, episode int16
		if err := rows.Scan(&groupID, &assetID, &relativePath, &size, &season, &episode, &providerEpisodeID, &title); err != nil {
			return PublicationContext{}, err
		}
		key := groupID + "\x00" + assetID
		index, exists := groupIndex[key]
		if !exists {
			parsed, parseErr := uuid.Parse(assetID)
			if parseErr != nil {
				return PublicationContext{}, parseErr
			}
			index = len(result.Assets)
			groupIndex[key] = index
			result.Assets = append(result.Assets, PublicationAsset{ID: parsed, RelativePath: relativePath, Size: size})
		}
		result.Assets[index].Episodes = append(result.Assets[index].Episodes, packs.ExpectedEpisode{Key: packs.EpisodeKey{Season: uint16(season), Episode: uint16(episode)}, ProviderEpisodeID: providerEpisodeID, Title: title})
	}
	if err := rows.Err(); err != nil {
		return PublicationContext{}, err
	}
	if len(result.Assets) == 0 {
		return PublicationContext{}, errors.New("verified season pack has no content groups")
	}
	if err := store.loadPublicationCompanions(ctx, verificationID, &result); err != nil {
		return PublicationContext{}, err
	}
	return result, nil
}

func (store *Store) loadPublicationCompanions(ctx context.Context, verificationID string, result *PublicationContext) error {
	byVideo := make(map[uuid.UUID]int, len(result.Assets))
	for index, asset := range result.Assets {
		byVideo[asset.ID] = index
	}
	rows, err := store.Pool.Query(ctx, `SELECT companion.video_asset_id::text,companion.subtitle_asset_id::text,companion.relative_path,companion.language,companion.forced,companion.hearing_impaired FROM subtitle_verification_companions companion WHERE companion.verification_id=$1 ORDER BY companion.relative_path`, verificationID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var videoText, assetText string
		var item PublicationCompanion
		if err := rows.Scan(&videoText, &assetText, &item.RelativePath, &item.Language, &item.Forced, &item.HearingImpaired); err != nil {
			return err
		}
		videoID, _ := uuid.Parse(videoText)
		index, exists := byVideo[videoID]
		if !exists {
			return errors.New("verified subtitle companion has no selected video")
		}
		item.AssetID, _ = uuid.Parse(assetText)
		result.Assets[index].Companions = append(result.Assets[index].Companions, item)
	}
	return rows.Err()
}

func (store *Store) PreparePublication(ctx context.Context, workflowID, jobID uuid.UUID, plans []PublicationPlan, now time.Time) ([]PublicationVersion, error) {
	if len(plans) == 0 {
		return nil, errors.New("publication plan is empty")
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var rootID string
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,root_id::text,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &rootID, &attemptText); err != nil {
		return nil, err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return nil, ErrConcurrentModification
	}
	if state == workflows.StateImportComplete {
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='verifying',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
			return nil, err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'import_complete','verifying','building a contained library publication plan','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
			return nil, err
		}
		revision++
		state = workflows.StateVerifying
	}
	if state != workflows.StateVerifying && state != workflows.StatePublishing {
		return nil, ErrConcurrentModification
	}
	versions := make([]PublicationVersion, 0, len(plans))
	for _, plan := range plans {
		linkID := uuid.NewV7()
		var linkText string
		if err := transaction.QueryRow(ctx, `INSERT INTO library_links(id,root_id,destination_relative,created_at) VALUES($1,$2,$3,$4)
			ON CONFLICT(root_id,destination_relative) DO UPDATE SET destination_relative=EXCLUDED.destination_relative RETURNING id::text`, linkID.String(), rootID, plan.DestinationRelative, now.UTC()).Scan(&linkText); err != nil {
			return nil, err
		}
		linkID, _ = uuid.Parse(linkText)
		var existing PublicationVersion
		var existingText, existingSource, existingTarget, existingDestination string
		err := transaction.QueryRow(ctx, `SELECT version.id::text,version.state,version.generation,version.source_relative,version.plex_visible_target,link.destination_relative
			FROM library_link_versions version JOIN library_links link ON link.id=version.library_link_id
			WHERE version.workflow_id=$1 AND version.altmount_job_id=$2 AND version.source_asset_id=$3`, workflowID.String(), jobID.String(), plan.AssetID.String()).Scan(&existingText, &existing.State, &existing.Generation, &existingSource, &existingTarget, &existingDestination)
		if err == nil {
			if existingSource != plan.SourceRelative || existingTarget != plan.PlexVisibleTarget || existingDestination != plan.DestinationRelative {
				return nil, errors.New("persisted publication plan differs from the retry plan")
			}
			existing.ID, _ = uuid.Parse(existingText)
			existing.AssetID = plan.AssetID
			existing.DestinationRelative = plan.DestinationRelative
			existing.SourceRelative = plan.SourceRelative
			existing.PlexVisibleTarget = plan.PlexVisibleTarget
			if err := preparePublicationCompanions(ctx, transaction, existing.ID, plan.Companions); err != nil {
				return nil, err
			}
			versions = append(versions, existing)
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		var generation int
		if err := transaction.QueryRow(ctx, `SELECT COALESCE(MAX(generation),0)+1 FROM library_link_versions WHERE library_link_id=$1`, linkID.String()).Scan(&generation); err != nil {
			return nil, err
		}
		versionID := uuid.NewV7()
		if _, err := transaction.Exec(ctx, `INSERT INTO library_link_versions(id,library_link_id,workflow_id,source_asset_id,altmount_job_id,generation,source_relative,plex_visible_target,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'planned')`, versionID.String(), linkID.String(), workflowID.String(), plan.AssetID.String(), jobID.String(), generation, plan.SourceRelative, plan.PlexVisibleTarget); err != nil {
			return nil, err
		}
		if err := preparePublicationCompanions(ctx, transaction, versionID, plan.Companions); err != nil {
			return nil, err
		}
		versions = append(versions, PublicationVersion{ID: versionID, AssetID: plan.AssetID, DestinationRelative: plan.DestinationRelative, SourceRelative: plan.SourceRelative, PlexVisibleTarget: plan.PlexVisibleTarget, State: "planned", Generation: generation})
	}
	if err := transaction.Commit(ctx); err != nil {
		return nil, err
	}
	return versions, nil
}

func preparePublicationCompanions(ctx context.Context, transaction pgx.Tx, versionID uuid.UUID, plans []PublicationCompanionPlan) error {
	for _, plan := range plans {
		var existingSource, existingDestination, existingTarget, existingLanguage string
		var existingForced, existingHearing *bool
		err := transaction.QueryRow(ctx, `SELECT source_relative,destination_relative,plex_visible_target,language,forced,hearing_impaired FROM library_link_companions WHERE link_version_id=$1 AND source_asset_id=$2`, versionID.String(), plan.AssetID.String()).Scan(&existingSource, &existingDestination, &existingTarget, &existingLanguage, &existingForced, &existingHearing)
		if err == nil {
			if existingSource != plan.SourceRelative || existingDestination != plan.DestinationRelative || existingTarget != plan.PlexVisibleTarget || existingLanguage != plan.Language || !sameOptionalBool(existingForced, plan.Forced) || !sameOptionalBool(existingHearing, plan.HearingImpaired) {
				return errors.New("persisted subtitle companion plan differs from the retry plan")
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO library_link_companions(id,link_version_id,source_asset_id,language,forced,hearing_impaired,source_relative,destination_relative,plex_visible_target,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'planned')`, uuid.NewV7().String(), versionID.String(), plan.AssetID.String(), plan.Language, plan.Forced, plan.HearingImpaired, plan.SourceRelative, plan.DestinationRelative, plan.PlexVisibleTarget); err != nil {
			return err
		}
	}
	var count int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM library_link_companions WHERE link_version_id=$1`, versionID.String()).Scan(&count); err != nil {
		return err
	}
	if count != len(plans) {
		return errors.New("persisted subtitle companion set differs from the retry plan")
	}
	return nil
}

func sameOptionalBool(left, right *bool) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func (store *Store) MarkPublicationPublishing(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &attemptText); err != nil {
		return err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return ErrConcurrentModification
	}
	if state == workflows.StatePublishing {
		return transaction.Commit(ctx)
	}
	if state != workflows.StateVerifying {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='publishing' WHERE workflow_id=$1 AND altmount_job_id=$2 AND state='planned'`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='publishing' FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state='planned'`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='publishing',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'verifying','publishing','publication preflight passed','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// plexConfirmationWindow is how long one scan request may poll Plex for exact
// identity and path confirmation before it times out.
const plexConfirmationWindow = 20 * time.Minute

func (store *Store) CompletePublication(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) (uuid.UUID, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var plexInstanceID *string
	var plexLibraryID string
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,workflow.grab_attempt_id::text,root.plex_instance_id::text,COALESCE(root.plex_library_id,'') FROM workflows workflow JOIN library_roots root ON root.id=workflow.root_id WHERE workflow.id=$1 FOR UPDATE OF workflow`, workflowID.String()).Scan(&state, &revision, &attemptText, &plexInstanceID, &plexLibraryID); err != nil {
		return uuid.UUID{}, err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return uuid.UUID{}, ErrConcurrentModification
	}
	if state == workflows.StatePlexScanning {
		var existing string
		if err := transaction.QueryRow(ctx, `SELECT id::text FROM plex_scan_requests WHERE workflow_id=$1 AND altmount_job_id=$2 ORDER BY requested_at DESC LIMIT 1`, workflowID.String(), jobID.String()).Scan(&existing); err != nil {
			return uuid.UUID{}, err
		}
		parsed, _ := uuid.Parse(existing)
		return parsed, transaction.Commit(ctx)
	}
	if state != workflows.StatePublishing || plexInstanceID == nil || plexLibraryID == "" {
		return uuid.UUID{}, ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='verified',verified_at=$3 WHERE workflow_id=$1 AND altmount_job_id=$2 AND state IN ('planned','publishing')`, workflowID.String(), jobID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='verified',verified_at=$3 FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state IN ('planned','publishing')`, workflowID.String(), jobID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	scanID := uuid.NewV7()
	deadline := now.UTC().Add(plexConfirmationWindow)
	if _, err := transaction.Exec(ctx, `INSERT INTO plex_scan_requests(id,workflow_id,altmount_job_id,plex_instance_id,plex_library_id,import_generation,state,revision,poll_attempts,requested_at,deadline_at) VALUES($1,$2,$3,$4,$5,$6,'planned',1,0,$7,$8)`, scanID.String(), workflowID.String(), jobID.String(), *plexInstanceID, plexLibraryID, revision+1, now.UTC(), deadline); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='plex_scanning',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'publishing','plex_scanning','library links verified; requesting Plex scan','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scanID.String(), "workflow_id": workflowID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,1,'plex.scan_requested',$3,$4,$4)`, uuid.NewV7().String(), scanID.String(), string(payload), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	return scanID, transaction.Commit(ctx)
}

func (store *Store) FailPublication(ctx context.Context, workflowID, jobID uuid.UUID, detail string, now time.Time) error {
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &attemptText); err != nil {
		return err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return transaction.Commit(ctx)
	}
	if state == workflows.StateNeedsAttention {
		return transaction.Commit(ctx)
	}
	if state != workflows.StateImportComplete && state != workflows.StateVerifying && state != workflows.StatePublishing {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='quarantined' WHERE workflow_id=$1 AND altmount_job_id=$2 AND state IN ('planned','publishing')`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='quarantined' FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state IN ('planned','publishing')`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',revision=revision+1,updated_at=$2,attention_code='publication_failed',attention_detail=$3 WHERE id=$1`, workflowID.String(), now.UTC(), detail); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'needs_attention',$4,'worker',$5)`, workflowID.String(), revision+1, state, detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func playablePublicationAsset(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mp4", ".m4v", ".avi", ".ts":
		return true
	}
	return false
}

// releaseToken derives the durable, deterministic filename token for a
// selected release. It embeds the full release UUID because the leading bytes
// of a UUIDv7 are a timestamp: truncating them would make two releases selected
// around the same time share a token and collide during an upgrade.
func releaseToken(releaseID uuid.UUID) string {
	return "MM-" + strings.ReplaceAll(releaseID.String(), "-", "")
}
