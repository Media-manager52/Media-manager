package postgres

import (
	"context"
	"crypto/sha256"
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
	"github.com/media-manager/media-manager/internal/workflows"
)

// PlexConfirmation records one verified Plex item path and identity for a scan.
type PlexConfirmation struct {
	RatingKey    string
	Path         string
	ProviderGUID string
	ConfirmedAt  time.Time
}

type PlexVersion struct {
	VersionID           uuid.UUID
	DestinationRelative string
	PlexVisiblePath     string
	Episodes            []packs.EpisodeKey
}

type PlexScanContext struct {
	ID           uuid.UUID
	State        string
	Revision     uint64
	PollAttempts int
	RequestedAt  time.Time
	DeadlineAt   time.Time
	Workflow     workflows.Workflow
	Media        catalog.MediaItem
	Root         LibraryRoot
	Integration  Integration
	Versions     []PlexVersion
}

func (store *Store) LoadPlexScan(ctx context.Context, scanID uuid.UUID) (PlexScanContext, error) {
	var result PlexScanContext
	var scanIDText, workflowID, mediaID, rootID, profileID, clientID, integrationID string
	var workflowRevision, scanRevision, mediaRevision int64
	var year *int16
	var config []byte
	err := store.Pool.QueryRow(ctx, `SELECT scan.id::text,scan.state,scan.revision,scan.poll_attempts,scan.requested_at,scan.deadline_at,
		workflow.id::text,workflow.state,workflow.revision,workflow.media_id::text,workflow.root_id::text,workflow.quality_profile_id::text,workflow.download_client_id::text,
		media.kind,media.title,media.year,media.revision,media.created_at,media.updated_at,
		root.name,root.destination_root,root.plex_visible_root,root.source_visible_root,root.plex_library_id,root.is_default,root.enabled,
		integration.id::text,integration.kind,integration.name,integration.enabled,integration.is_default,integration.config,COALESCE(integration.secret_ref,''),integration.created_at,integration.updated_at
		FROM plex_scan_requests scan
		JOIN workflows workflow ON workflow.id=scan.workflow_id
		JOIN media_items media ON media.id=workflow.media_id
		JOIN library_roots root ON root.id=workflow.root_id
		JOIN integration_instances integration ON integration.id=scan.plex_instance_id
		WHERE scan.id=$1`, scanID.String()).Scan(&scanIDText, &result.State, &scanRevision, &result.PollAttempts, &result.RequestedAt, &result.DeadlineAt,
		&workflowID, &result.Workflow.State, &workflowRevision, &mediaID, &rootID, &profileID, &clientID,
		&result.Media.Kind, &result.Media.Title, &year, &mediaRevision, &result.Media.CreatedAt, &result.Media.UpdatedAt,
		&result.Root.Name, &result.Root.DestinationRoot, &result.Root.PlexVisibleRoot, &result.Root.SourceVisibleRoot, &result.Root.PlexLibraryID, &result.Root.Default, &result.Root.Enabled,
		&integrationID, &result.Integration.Kind, &result.Integration.Name, &result.Integration.Enabled, &result.Integration.Default, &config, &result.Integration.SecretRef, &result.Integration.CreatedAt, &result.Integration.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlexScanContext{}, ErrNotFound
	}
	if err != nil {
		return PlexScanContext{}, err
	}
	result.ID = scanID
	result.Revision = uint64(scanRevision)
	result.Workflow.ID, _ = uuid.Parse(workflowID)
	result.Workflow.MediaID, _ = uuid.Parse(mediaID)
	result.Workflow.RootID, _ = uuid.Parse(rootID)
	result.Workflow.QualityProfileID, _ = uuid.Parse(profileID)
	result.Workflow.DownloadClientID, _ = uuid.Parse(clientID)
	result.Workflow.Revision = uint64(workflowRevision)
	result.Media.ID = result.Workflow.MediaID
	result.Media.Revision = uint64(mediaRevision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.Media.Identities, err = store.identities(ctx, result.Media.ID)
	if err != nil {
		return PlexScanContext{}, err
	}
	result.Root.ID = result.Workflow.RootID
	parsedIntegration, _ := uuid.Parse(integrationID)
	result.Integration.ID = parsedIntegration
	result.Integration.Config = append(json.RawMessage(nil), config...)
	rows, err := store.Pool.Query(ctx, `SELECT version.id::text,link.destination_relative,episode.season,episode.episode
		FROM library_link_versions version
		JOIN library_links link ON link.id=version.library_link_id
		JOIN plex_scan_requests scan ON scan.id=$2
		LEFT JOIN LATERAL (
			SELECT DISTINCT group_episode.season,group_episode.episode
			FROM pack_group_assets group_asset
			JOIN pack_content_groups content_group ON content_group.id=group_asset.group_id
			JOIN pack_evaluations evaluation ON evaluation.id=content_group.evaluation_id AND evaluation.verdict='verified'
			JOIN pack_group_episodes group_episode ON group_episode.group_id=content_group.id
			WHERE group_asset.asset_id=version.source_asset_id
		) episode ON true
		WHERE version.workflow_id=$1 AND version.altmount_job_id=scan.altmount_job_id
		ORDER BY link.destination_relative,episode.season,episode.episode`, result.Workflow.ID.String(), scanID.String())
	if err != nil {
		return PlexScanContext{}, err
	}
	defer rows.Close()
	versionIndex := make(map[string]int)
	for rows.Next() {
		var version PlexVersion
		var versionID string
		var season, episode *int16
		if err := rows.Scan(&versionID, &version.DestinationRelative, &season, &episode); err != nil {
			return PlexScanContext{}, err
		}
		index, exists := versionIndex[versionID]
		if !exists {
			version.VersionID, _ = uuid.Parse(versionID)
			version.PlexVisiblePath = filepath.Join(result.Root.PlexVisibleRoot, version.DestinationRelative)
			index = len(result.Versions)
			versionIndex[versionID] = index
			result.Versions = append(result.Versions, version)
		}
		if season != nil && episode != nil {
			result.Versions[index].Episodes = append(result.Versions[index].Episodes, packs.EpisodeKey{Season: uint16(*season), Episode: uint16(*episode)})
		}
	}
	if err := rows.Err(); err != nil {
		return PlexScanContext{}, err
	}
	if len(result.Versions) == 0 {
		return PlexScanContext{}, errors.New("Plex scan has no library versions")
	}
	if result.Media.Kind == catalog.KindSeries {
		for _, version := range result.Versions {
			if len(version.Episodes) == 0 {
				return PlexScanContext{}, errors.New("series publication has no exact episode expectations")
			}
		}
	}
	return result, nil
}

func (store *Store) MarkPlexRefreshRequested(ctx context.Context, scan PlexScanContext, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	// The confirmation window starts when Plex is actually asked to refresh,
	// not when the scan was planned, so time spent waiting in the outbox never
	// counts against Plex.
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='polling',revision=revision+1,deadline_at=GREATEST(deadline_at,$3) WHERE id=$1 AND state='planned' AND revision=$2`, scan.ID.String(), int64(scan.Revision), time.Now().UTC().Add(plexConfirmationWindow))
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var state string
		if err := transaction.QueryRow(ctx, `SELECT state FROM plex_scan_requests WHERE id=$1`, scan.ID.String()).Scan(&state); err != nil {
			return err
		}
		if state == "polling" || state == "confirmed" {
			return transaction.Commit(ctx)
		}
		return ErrConcurrentModification
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scan.ID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,$3,'plex.confirm_requested',$4,now(),$5)`, uuid.NewV7().String(), scan.ID.String(), int64(scan.Revision+1), string(payload), next.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) ReschedulePlexConfirmation(ctx context.Context, scan PlexScanContext, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var revision int64
	if err := transaction.QueryRow(ctx, `UPDATE plex_scan_requests SET revision=revision+1,poll_attempts=poll_attempts+1,last_polled_at=now() WHERE id=$1 AND state='polling' AND revision=$2 RETURNING revision`, scan.ID.String(), int64(scan.Revision)).Scan(&revision); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scan.ID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,$3,'plex.confirm_requested',$4,now(),$5)`, uuid.NewV7().String(), scan.ID.String(), revision, string(payload), next.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) TimeoutPlexScan(ctx context.Context, scan PlexScanContext, detail string, now time.Time) error {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "Plex did not confirm every expected path before the deadline"
	}
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var scanState string
	var scanRevision, workflowRevision int64
	var deadline time.Time
	var workflowState workflows.State
	if err := transaction.QueryRow(ctx, `SELECT request.state,request.revision,request.deadline_at,workflow.state,workflow.revision FROM plex_scan_requests request JOIN workflows workflow ON workflow.id=request.workflow_id WHERE request.id=$1 FOR UPDATE OF request,workflow`, scan.ID.String()).Scan(&scanState, &scanRevision, &deadline, &workflowState, &workflowRevision); err != nil {
		return err
	}
	if scanState == "timed_out" || scanState == "confirmed" {
		return transaction.Commit(ctx)
	}
	if scanState != "planned" && scanState != "polling" || workflowState != workflows.StatePlexScanning || uint64(scanRevision) != scan.Revision || now.Before(deadline) {
		return ErrConcurrentModification
	}
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='timed_out',revision=revision+1,completed_at=$2 WHERE id=$1 AND state IN ('planned','polling') AND revision=$3`, scan.ID.String(), now.UTC(), scanRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	command, err = transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',revision=revision+1,updated_at=$2,attention_code='plex_timeout',attention_detail=$4 WHERE id=$1 AND state='plex_scanning' AND revision=$3`, scan.Workflow.ID.String(), now.UTC(), workflowRevision, detail)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'plex_scanning','needs_attention','Plex confirmation timed out','worker',$3) ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), workflowRevision+1, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// maxPlexReconfirmations bounds the owner's and, separately, the automatic
// retries of a timed-out Plex confirmation for one publication; repeated
// failure points at a Plex identity, path or mount problem to investigate.
const maxPlexReconfirmations = 3

var (
	ErrPlexReconfirmationNotTimedOut = errors.New("workflow is not waiting on a timed-out Plex confirmation")
	ErrPlexReconfirmationUnverified  = errors.New("publication links are not all verified; Plex confirmation cannot be retried")
	ErrPlexReconfirmationLimit       = errors.New("Plex confirmation retry limit reached; investigate the Plex identity, path, or mount before retrying")
	ErrPlexReconfirmationNoLibrary   = errors.New("library root has no Plex library configured")
)

// RequestPlexReconfirmation lets the owner retry exact Plex confirmation for a
// workflow whose previous scan timed out. It reuses the existing verified link
// versions of the current attempt, never creates or changes links, and is
// idempotent: a workflow already back in plex_scanning with an open scan
// returns that scan unchanged.
func (store *Store) RequestPlexReconfirmation(ctx context.Context, workflowID uuid.UUID, actor string, now time.Time) (uuid.UUID, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return uuid.UUID{}, err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attentionCode string
	var attemptText, plexInstanceID *string
	var plexLibraryID string
	err = transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,COALESCE(workflow.attention_code,''),workflow.grab_attempt_id::text,root.plex_instance_id::text,COALESCE(root.plex_library_id,'')
		FROM workflows workflow JOIN library_roots root ON root.id=workflow.root_id WHERE workflow.id=$1 FOR UPDATE OF workflow`, workflowID.String()).Scan(&state, &revision, &attentionCode, &attemptText, &plexInstanceID, &plexLibraryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, ErrNotFound
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if attemptText == nil {
		return uuid.UUID{}, ErrPlexReconfirmationNotTimedOut
	}
	var latestID, latestState string
	err = transaction.QueryRow(ctx, `SELECT id::text,state FROM plex_scan_requests WHERE workflow_id=$1 AND altmount_job_id=$2 ORDER BY requested_at DESC,id DESC LIMIT 1`, workflowID.String(), *attemptText).Scan(&latestID, &latestState)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, ErrPlexReconfirmationNotTimedOut
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if state == workflows.StatePlexScanning && (latestState == "planned" || latestState == "polling") {
		existing, _ := uuid.Parse(latestID)
		return existing, transaction.Commit(ctx)
	}
	if state != workflows.StateNeedsAttention || attentionCode != "plex_timeout" || latestState != "timed_out" {
		return uuid.UUID{}, ErrPlexReconfirmationNotTimedOut
	}
	if plexInstanceID == nil || plexLibraryID == "" {
		return uuid.UUID{}, ErrPlexReconfirmationNoLibrary
	}
	var versions, unverified int
	if err := transaction.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE version.state<>'verified' OR EXISTS(
			SELECT 1 FROM library_link_companions companion WHERE companion.link_version_id=version.id AND companion.state<>'verified'))
		FROM library_link_versions version WHERE version.workflow_id=$1 AND version.altmount_job_id=$2`, workflowID.String(), *attemptText).Scan(&versions, &unverified); err != nil {
		return uuid.UUID{}, err
	}
	if versions == 0 || unverified != 0 {
		return uuid.UUID{}, ErrPlexReconfirmationUnverified
	}
	scans, used, err := plexReconfirmationsUsed(ctx, transaction, workflowID, *attemptText, actor)
	if err != nil {
		return uuid.UUID{}, err
	}
	if used >= maxPlexReconfirmations {
		return uuid.UUID{}, ErrPlexReconfirmationLimit
	}
	newRevision := revision + 1
	scanID := uuid.NewV7()
	if _, err := transaction.Exec(ctx, `INSERT INTO plex_scan_requests(id,workflow_id,altmount_job_id,plex_instance_id,plex_library_id,import_generation,state,revision,poll_attempts,requested_at,deadline_at) VALUES($1,$2,$3,$4,$5,$6,'planned',1,0,$7,$8)`, scanID.String(), workflowID.String(), *attemptText, *plexInstanceID, plexLibraryID, newRevision, now.UTC(), now.UTC().Add(plexConfirmationWindow)); err != nil {
		return uuid.UUID{}, err
	}
	command, err := transaction.Exec(ctx, `UPDATE workflows SET state='plex_scanning',revision=$2,updated_at=$3,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND revision=$4`, workflowID.String(), newRevision, now.UTC(), revision)
	if err != nil {
		return uuid.UUID{}, err
	}
	if command.RowsAffected() != 1 {
		return uuid.UUID{}, ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'needs_attention','plex_scanning','owner retried Plex confirmation for verified links',$3,$4)`, workflowID.String(), newRevision, actor, now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	detail, _ := json.Marshal(map[string]any{"scan_request_id": scanID, "timed_out_scan_request_id": latestID, "altmount_job_id": *attemptText, "retry": scans, "retry_limit": maxPlexReconfirmations})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'workflow.plex_reconfirm_requested','workflow',$3,$4,$5)`, uuid.NewV7().String(), actor, workflowID.String(), string(detail), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scanID.String(), "workflow_id": workflowID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,1,'plex.scan_requested',$3,$4,$4)`, uuid.NewV7().String(), scanID.String(), string(payload), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	return scanID, transaction.Commit(ctx)
}

func (store *Store) ConfirmPlexScan(ctx context.Context, scan PlexScanContext, confirmations []PlexConfirmation, now time.Time) error {
	if len(confirmations) != len(scan.Versions) {
		return errors.New("Plex confirmation count does not match publication")
	}
	byPath := make(map[string]PlexConfirmation, len(confirmations))
	for _, confirmation := range confirmations {
		byPath[filepath.Clean(confirmation.Path)] = confirmation
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var scanState string
	var scanRevision, workflowRevision int64
	var workflowState workflows.State
	if err := transaction.QueryRow(ctx, `SELECT request.state,request.revision,workflow.state,workflow.revision
		FROM plex_scan_requests request JOIN workflows workflow ON workflow.id=request.workflow_id
		WHERE request.id=$1 FOR UPDATE OF request,workflow`, scan.ID.String()).Scan(&scanState, &scanRevision, &workflowState, &workflowRevision); err != nil {
		return err
	}
	if scanState != "polling" || workflowState != workflows.StatePlexScanning || uint64(scanRevision) != scan.Revision {
		return ErrConcurrentModification
	}
	var companionsReady bool
	if err := transaction.QueryRow(ctx, `SELECT NOT EXISTS(
		SELECT 1 FROM library_link_companions companion
		JOIN library_link_versions version ON version.id=companion.link_version_id
		JOIN plex_scan_requests request ON request.id=$1
		WHERE version.workflow_id=request.workflow_id AND version.altmount_job_id=request.altmount_job_id AND companion.state<>'verified'
	)`, scan.ID.String()).Scan(&companionsReady); err != nil {
		return err
	}
	if !companionsReady {
		return errors.New("subtitle companions have not completed the Plex verification lifecycle")
	}
	type displacedVersion struct {
		ID         uuid.UUID
		Generation int
	}
	var displaced []displacedVersion
	rows, err := transaction.Query(ctx, `SELECT old.id::text,old.generation
		FROM library_link_versions old
		JOIN workflows old_workflow ON old_workflow.id=old.workflow_id
		JOIN workflows current_workflow ON current_workflow.id=$1
		WHERE old.state='current' AND old.altmount_job_id<>(SELECT altmount_job_id FROM plex_scan_requests WHERE id=$2)
		  AND ((old_workflow.media_id=current_workflow.media_id AND old_workflow.variant=current_workflow.variant AND old_workflow.edition=current_workflow.edition)
		    -- An AltMount repair also retires the broken file it replaces, which
		    -- can belong to another scope (an episode inside a season pack).
		    OR old.id IN (SELECT broken_link_version_id FROM altmount_repairs WHERE repair_workflow_id=$1 AND state='open'))
		FOR UPDATE OF old`, scan.Workflow.ID.String(), scan.ID.String())
	if err != nil {
		return err
	}
	for rows.Next() {
		var idText string
		var generation int
		if err := rows.Scan(&idText, &generation); err != nil {
			rows.Close()
			return err
		}
		parsed, _ := uuid.Parse(idText)
		displaced = append(displaced, displacedVersion{ID: parsed, Generation: generation})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, old := range displaced {
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE id=$1`, old.ID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='displaced',displaced_at=$2 WHERE link_version_id=$1 AND state='current'`, old.ID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=NULL WHERE current_version_id=$1`, old.ID.String()); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"version_id": old.ID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'link_version',$2,$3,'library.displaced_remove_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), old.ID.String(), old.Generation, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	for _, version := range scan.Versions {
		confirmation, exists := byPath[filepath.Clean(version.PlexVisiblePath)]
		if !exists {
			return errors.New("Plex omitted a planned path")
		}
		var linkID string
		if err := transaction.QueryRow(ctx, `SELECT library_link_id::text FROM library_link_versions WHERE id=$1 FOR UPDATE`, version.VersionID.String()).Scan(&linkID); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='displaced',displaced_at=$3 FROM library_link_versions old WHERE companion.link_version_id=old.id AND old.library_link_id=$1 AND old.state='current' AND old.id<>$2 AND companion.state='current'`, linkID, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE library_link_id=$1 AND state='current' AND id<>$3`, linkID, now.UTC(), version.VersionID.String()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='current',verified_at=COALESCE(verified_at,$2) WHERE id=$1`, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='current',verified_at=COALESCE(verified_at,$2) WHERE link_version_id=$1 AND state='verified'`, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=$2 WHERE id=$1`, linkID, version.VersionID.String()); err != nil {
			return err
		}
		namespace, value := splitPlexGUID(confirmation.ProviderGUID)
		digest := sha256.Sum256([]byte(confirmation.RatingKey + "\x00" + confirmation.Path + "\x00" + confirmation.ProviderGUID))
		if _, err := transaction.Exec(ctx, `INSERT INTO plex_confirmations(id,scan_request_id,link_version_id,plex_instance_id,plex_item_key,provider_namespace,provider_value,observed_path,evidence_sha256,confirmed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(link_version_id,plex_instance_id) DO NOTHING`, uuid.NewV7().String(), scan.ID.String(), version.VersionID.String(), scan.Integration.ID.String(), confirmation.RatingKey, namespace, value, confirmation.Path, digest[:], now.UTC()); err != nil {
			return err
		}
	}
	if _, err := store.planAdoptedUpgradeDisplacements(ctx, transaction, scan.Workflow.ID, now); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE altmount_repairs SET state='repaired',resolved_at=$2,detail='replacement confirmed in Plex; the old file was retired'
		WHERE repair_workflow_id=$1 AND state='open' AND broken_link_version_id IS NOT NULL`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	// A broken symlink Media Manager did not publish is removed by the worker
	// once the replacement is confirmed, and only if it still points at the
	// corrupted AltMount file.
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		SELECT gen_random_uuid(),'altmount_repair',repair.id,1,'library.unmanaged_broken_remove_requested',json_build_object('repair_id',repair.id::text),$2,$2
		FROM altmount_repairs repair WHERE repair.repair_workflow_id=$1 AND repair.state='open' AND repair.unmanaged_root_id IS NOT NULL
		ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='confirmed',revision=revision+1,completed_at=$2,last_polled_at=$2 WHERE id=$1 AND state='polling' AND revision=$3`, scan.ID.String(), now.UTC(), scanRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	command, err = transaction.Exec(ctx, `UPDATE workflows SET state='plex_confirmed',revision=revision+1,updated_at=$2,terminal_at=$2,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND state='plex_scanning' AND revision=$3`, scan.Workflow.ID.String(), now.UTC(), workflowRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'plex_scanning','plex_confirmed','Plex confirmed every expected identity and path','worker',$3) ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), workflowRevision+1, now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds round SET state='plex_confirmed',closed_at=$2,close_reason='exact Plex identity and path confirmed'
		FROM plex_scan_requests scan WHERE scan.id=$3 AND round.workflow_id=$1 AND round.id=(SELECT job.round_id FROM altmount_jobs job WHERE job.id=scan.altmount_job_id)
		AND round.state IN ('open','exhausted')`, scan.Workflow.ID.String(), now.UTC(), scan.ID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		SELECT $1,'workflow',$2,$3,'seerr.status_sync_requested',$4,$5,$5
		WHERE EXISTS(SELECT 1 FROM seerr_request_workflows WHERE workflow_id=$2)
		-- Single-episode workflows are dispatched from a season workflow without
		-- their own request provenance; the request tracking that season still
		-- needs availability feedback for each confirmed episode.
		OR EXISTS(
			SELECT 1 FROM workflows episode
			JOIN workflows season ON season.media_id=episode.media_id AND season.edition=episode.edition
			  AND season.variant LIKE 'season:%' AND season.variant NOT LIKE '%:episode:%'
			  AND episode.variant LIKE season.variant || ':episode:%'
			JOIN seerr_request_workflows provenance ON provenance.workflow_id=season.id
			WHERE episode.id=$2
		)
		ON CONFLICT DO NOTHING`, uuid.NewV7().String(), scan.Workflow.ID.String(), workflowRevision+1, seerrStatusEventPayload(scan.Workflow.ID), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func splitPlexGUID(guid string) (string, string) {
	parts := strings.SplitN(strings.TrimSpace(guid), "://", 2)
	if len(parts) != 2 {
		return "unknown", guid
	}
	return strings.ToLower(parts[0]), parts[1]
}
