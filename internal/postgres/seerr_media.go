package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/servarr"
)

func (store *Store) EnsureMediaFromSeerr(ctx context.Context, intake SeerrIntake, now time.Time) (IntakeResult, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return IntakeResult{}, err
	}
	defer transaction.Rollback(ctx)
	var rootText, profileText, clientText string
	autoRoot := servarr.IsAutoRootPath(intake.RootFolder)
	if strings.TrimSpace(intake.RootFolder) != "" {
		// The requester chose a root folder in Seerr; only an explicit owner
		// route may send that request to a Media Manager library root.
		rootText, profileText, err = resolveSeerrLibraryRoute(ctx, transaction, intake)
		if err != nil {
			return IntakeResult{}, err
		}
	} else {
		if err := transaction.QueryRow(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.is_default AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.id LIMIT 1`, intake.Kind).Scan(&rootText); errors.Is(err, pgx.ErrNoRows) {
			return IntakeResult{}, ErrDefaultsMissing
		} else if err != nil {
			return IntakeResult{}, err
		}
	}
	// A 4K request is kept in a 4K library root and a standard request in a
	// standard one: the two editions of a title are separate copies. A 4K
	// request sent to Media Manager's automatic root (or without a folder)
	// goes to the kind's 4K root; an explicit folder that maps to the other
	// edition is a configuration error, never silently rerouted.
	var edition string
	if err := transaction.QueryRow(ctx, `SELECT edition FROM library_roots WHERE id=$1`, rootText).Scan(&edition); err != nil {
		return IntakeResult{}, err
	}
	wantEdition := EditionStandard
	if intake.Is4K {
		wantEdition = Edition4K
	}
	if edition != wantEdition {
		if !intake.Is4K || (strings.TrimSpace(intake.RootFolder) != "" && !autoRoot) {
			return IntakeResult{}, ErrSeerrEditionMismatch
		}
		err := transaction.QueryRow(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.edition='4k' AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.name,root.id LIMIT 1`, intake.Kind).Scan(&rootText)
		if errors.Is(err, pgx.ErrNoRows) {
			return IntakeResult{}, ErrSeerr4KRootMissing
		}
		if err != nil {
			return IntakeResult{}, err
		}
		edition = Edition4K
	}
	if profileText == "" && !autoRoot {
		// A profile chosen against Media Manager's own servarr API always wins;
		// otherwise keep the original-language routing. Auto requests delegate
		// the profile choice to Media Manager as well.
		profileText, err = selectSeerrProfileBySyntheticID(ctx, transaction, intake.Kind, intake.ProfileID)
		if err != nil {
			return IntakeResult{}, err
		}
	}
	if profileText == "" {
		profileText, err = selectSeerrQualityProfile(ctx, transaction, intake.Kind, intake.Metadata)
		if err != nil {
			return IntakeResult{}, err
		}
	}
	if err := transaction.QueryRow(ctx, `SELECT id::text FROM integration_instances WHERE kind='altmount' AND is_default AND enabled ORDER BY id LIMIT 1`).Scan(&clientText); errors.Is(err, pgx.ErrNoRows) {
		return IntakeResult{}, ErrDefaultsMissing
	} else if err != nil {
		return IntakeResult{}, err
	}
	var indexerAvailable bool
	if err := transaction.QueryRow(ctx, commissionedScopedIndexerSQL, intake.Metadata != nil && intake.Metadata.OriginalLanguage == "da").Scan(&indexerAvailable); err != nil {
		return IntakeResult{}, err
	}
	if !indexerAvailable {
		return IntakeResult{}, ErrDefaultsMissing
	}
	rootID, _ := uuid.Parse(rootText)
	profileID, _ := uuid.Parse(profileText)
	clientID, _ := uuid.Parse(clientText)
	var snapshotRevision int64
	if err := transaction.QueryRow(ctx, `SELECT revision FROM seerr_request_snapshots WHERE seerr_instance_id=$1 AND request_id=$2`, intake.InstanceID, intake.RequestID).Scan(&snapshotRevision); err != nil {
		return IntakeResult{}, err
	}

	var resolved *uuid.UUID
	for _, identity := range intake.Identities {
		var mediaText string
		var deletedAt *time.Time
		err := transaction.QueryRow(ctx, `SELECT identity.media_id::text,media.deleted_at FROM external_identities identity JOIN media_items media ON media.id=identity.media_id WHERE identity.media_kind=$1 AND identity.namespace=$2 AND identity.value=$3 AND identity.state='verified'`, intake.Kind, identity.Namespace, identity.Value).Scan(&mediaText, &deletedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return IntakeResult{}, err
		}
		if deletedAt != nil {
			// Archived media that Seerr requested again after the archive is
			// wanted again: the request is the owner's newer decision. Older
			// requests and media in the recycle bin keep refusing.
			if intake.RequestedAt.IsZero() || !intake.RequestedAt.After(*deletedAt) {
				return IntakeResult{}, ErrMediaRecycled
			}
			parsed, parseErr := uuid.Parse(mediaText)
			if parseErr != nil {
				return IntakeResult{}, parseErr
			}
			reviveErr := reviveArchivedMedia(ctx, transaction, parsed, "seerr", map[string]any{"seerr_instance_id": intake.InstanceID, "request_id": intake.RequestID, "requested_at": intake.RequestedAt.UTC(), "archived_at": deletedAt.UTC()}, now)
			if errors.Is(reviveErr, ErrMediaInRecycleBin) {
				return IntakeResult{}, ErrMediaRecycled
			}
			if reviveErr != nil {
				return IntakeResult{}, reviveErr
			}
		}
		parsed, err := uuid.Parse(mediaText)
		if err != nil {
			return IntakeResult{}, err
		}
		if resolved != nil && *resolved != parsed {
			return IntakeResult{}, ErrIdentityNeedsAttention
		}
		resolved = &parsed
	}
	result := IntakeResult{}
	if resolved == nil {
		item, err := catalog.New(intake.Kind, intake.Title, intake.Year, intake.Identities, now)
		if err != nil {
			return IntakeResult{}, err
		}
		result.MediaID, result.Created = item.ID, true
		var year any
		if item.Year != nil {
			year = int16(*item.Year)
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at) VALUES($1,$2,$3,$4,1,$5,$5)`, item.ID.String(), item.Kind, item.Title, year, now.UTC()); err != nil {
			return IntakeResult{}, err
		}
		for _, identity := range item.Identities {
			if _, err := transaction.Exec(ctx, `INSERT INTO external_identities(id,media_id,media_kind,namespace,value,state,source,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, uuid.NewV7().String(), item.ID.String(), item.Kind, identity.Namespace, identity.Value, identity.State, identity.Source, now.UTC()); err != nil {
				return IntakeResult{}, err
			}
		}
	} else {
		result.MediaID = *resolved
	}
	var mediaLock int
	if err := transaction.QueryRow(ctx, `SELECT 1 FROM media_items WHERE id=$1 FOR UPDATE`, result.MediaID.String()).Scan(&mediaLock); err != nil {
		return IntakeResult{}, err
	}
	if err := persistMetadata(ctx, transaction, result.MediaID, intake.Metadata, now); err != nil {
		return IntakeResult{}, err
	}
	if intake.Metadata != nil && !result.Created {
		if _, err := transaction.Exec(ctx, `UPDATE media_items SET revision=revision+1,updated_at=$2 WHERE id=$1`, result.MediaID.String(), now.UTC()); err != nil {
			return IntakeResult{}, err
		}
	}

	variants := []struct {
		Name   string
		Season *int16
	}{{Name: "default"}}
	alreadyAvailable := false
	pendingVariants := 0
	if intake.Kind == catalog.KindSeries && len(intake.Seasons) > 0 {
		variants = variants[:0]
		for index := range intake.Seasons {
			if intake.Seasons[index].Availability == 5 {
				continue
			}
			season := intake.Seasons[index].Number
			variants = append(variants, struct {
				Name   string
				Season *int16
			}{Name: fmt.Sprintf("season:%02d", season), Season: &season})
		}
	}
	for _, variant := range variants {
		// Adopted files and their adoption are the standard edition; a 4K
		// request keeps its own copy next to them.
		var adoptionMonitoringReserved bool
		if err := transaction.QueryRow(ctx, `SELECT $3='standard' AND EXISTS(SELECT 1 FROM adoption_items adoption_item JOIN adoption_batches batch ON batch.id=adoption_item.batch_id WHERE adoption_item.media_id=$1 AND adoption_item.variant=$2 AND adoption_item.review_state='approved' AND COALESCE(adoption_item.monitoring_enabled,false) AND batch.state='executing')`, result.MediaID.String(), variant.Name, edition).Scan(&adoptionMonitoringReserved); err != nil {
			return IntakeResult{}, err
		}
		if adoptionMonitoringReserved {
			return IntakeResult{}, ErrAdoptionMonitoringReserved
		}
		var adoptedProtected bool
		if err := transaction.QueryRow(ctx, `SELECT $3='standard' AND EXISTS(SELECT 1 FROM adopted_files WHERE media_id=$1 AND variant=$2 AND state IN ('current','recycle_planned','retained','restore_confirming','restore_attention'))`, result.MediaID.String(), variant.Name, edition).Scan(&adoptedProtected); err != nil {
			return IntakeResult{}, err
		}
		if adoptedProtected {
			return IntakeResult{}, ErrAdoptedReplacementConfirmationRequired
		}
		var existingText string
		var existingState string
		var existingRevision int64
		err := transaction.QueryRow(ctx, `SELECT id::text,state,revision FROM workflows WHERE media_id=$1 AND variant=$2 AND edition=$3 AND terminal_at IS NULL`, result.MediaID.String(), variant.Name, edition).Scan(&existingText, &existingState, &existingRevision)
		if err == nil {
			replaceExisting := false
			existing, _ := uuid.Parse(existingText)
			if variant.Season != nil {
				seasonInput := seerrSeasonByNumber(intake.Seasons, *variant.Season)
				if seasonInput == nil || len(seasonInput.Episodes) == 0 {
					return IntakeResult{}, ErrSeerrSnapshotDrift
				}
				digest := packExpectationDigest(result.MediaID, *seasonInput)
				var frozenDigest []byte
				frozenErr := transaction.QueryRow(ctx, `SELECT expectation_digest FROM pack_expectation_sets WHERE workflow_id=$1 ORDER BY frozen_at DESC,id DESC LIMIT 1`, existingText).Scan(&frozenDigest)
				if frozenErr != nil || !bytes.Equal(frozenDigest, digest) {
					if seerrPreRetrievalState(existingState) {
						if _, updateErr := transaction.Exec(ctx, `UPDATE workflows SET state='cancelled',revision=revision+1,updated_at=$2,terminal_at=$2,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND revision=$3 AND terminal_at IS NULL`, existingText, now.UTC(), existingRevision); updateErr != nil {
							return IntakeResult{}, updateErr
						}
						if _, updateErr := transaction.Exec(ctx, `UPDATE acquisition_rounds SET state='cancelled',closed_at=$2,close_reason='Seerr replaced the exact episode snapshot before retrieval' WHERE workflow_id=$1 AND state='open'`, existingText, now.UTC()); updateErr != nil {
							return IntakeResult{}, updateErr
						}
						if _, updateErr := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, existingText, now.UTC()); updateErr != nil {
							return IntakeResult{}, updateErr
						}
						if _, transitionErr := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'cancelled','Seerr replaced the exact episode snapshot before retrieval','seerr',$4) ON CONFLICT DO NOTHING`, existingText, existingRevision+1, existingState, now.UTC()); transitionErr != nil {
							return IntakeResult{}, transitionErr
						}
						replaceExisting = true
					} else {
						if _, updateErr := transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',revision=revision+1,updated_at=$2,attention_code='seerr_snapshot_changed',attention_detail='Seerr changed the exact episode snapshot; review and create a fresh season workflow' WHERE id=$1 AND terminal_at IS NULL`, existingText, now.UTC()); updateErr != nil {
							return IntakeResult{}, updateErr
						}
						if _, transitionErr := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'needs_attention','Seerr changed the exact episode snapshot','seerr',$4) ON CONFLICT DO NOTHING`, existingText, existingRevision+1, existingState, now.UTC()); transitionErr != nil {
							return IntakeResult{}, transitionErr
						}
						if commitErr := transaction.Commit(ctx); commitErr != nil {
							return IntakeResult{}, commitErr
						}
						return IntakeResult{}, ErrSeerrSnapshotDrift
					}
				}
			}
			if !replaceExisting {
				if _, err := transaction.Exec(ctx, `INSERT INTO seerr_request_workflows(seerr_instance_id,request_id,workflow_id,attached_snapshot_revision,owns_workflow) VALUES($1,$2,$3,$4,false) ON CONFLICT(seerr_instance_id,request_id,workflow_id) DO UPDATE SET attached_snapshot_revision=EXCLUDED.attached_snapshot_revision`, intake.InstanceID, intake.RequestID, existingText, snapshotRevision); err != nil {
					return IntakeResult{}, err
				}
				result.WorkflowIDs = append(result.WorkflowIDs, existing)
				pendingVariants++
				continue
			}
			err = pgx.ErrNoRows
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return IntakeResult{}, err
		}
		// A terminal plex_confirmed workflow for this exact variant means the
		// content is already in Plex. Attach this request to it and never
		// download a duplicate; the Seerr availability sync is queued once per
		// request snapshot below. Recycled media is rejected earlier, so a
		// confirmed workflow still means live content.
		var confirmedText string
		confirmedErr := transaction.QueryRow(ctx, `SELECT id::text FROM workflows WHERE media_id=$1 AND variant=$2 AND edition=$3 AND state='plex_confirmed' ORDER BY terminal_at DESC NULLS LAST,id LIMIT 1`, result.MediaID.String(), variant.Name, edition).Scan(&confirmedText)
		if confirmedErr == nil {
			confirmed, parseErr := uuid.Parse(confirmedText)
			if parseErr != nil {
				return IntakeResult{}, parseErr
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO seerr_request_workflows(seerr_instance_id,request_id,workflow_id,attached_snapshot_revision,owns_workflow) VALUES($1,$2,$3,$4,false) ON CONFLICT(seerr_instance_id,request_id,workflow_id) DO UPDATE SET attached_snapshot_revision=EXCLUDED.attached_snapshot_revision`, intake.InstanceID, intake.RequestID, confirmedText, snapshotRevision); err != nil {
				return IntakeResult{}, err
			}
			result.WorkflowIDs = append(result.WorkflowIDs, confirmed)
			alreadyAvailable = true
			continue
		}
		if !errors.Is(confirmedErr, pgx.ErrNoRows) {
			return IntakeResult{}, confirmedErr
		}
		workflowID := uuid.NewV7()
		if _, err := transaction.Exec(ctx, `INSERT INTO workflows(id,media_id,state,root_id,quality_profile_id,download_client_id,variant,revision,created_at,updated_at) VALUES($1,$2,'monitored',$3,$4,$5,$6,1,$7,$7)`, workflowID.String(), result.MediaID.String(), rootID.String(), profileID.String(), clientID.String(), variant.Name, now.UTC()); err != nil {
			return IntakeResult{}, err
		}
		if err := store.insertInitialAcquisitionRound(ctx, transaction, workflowID, result.MediaID, profileID, variant.Name, now); err != nil {
			return IntakeResult{}, err
		}
		if variant.Season != nil {
			if _, err := transaction.Exec(ctx, `INSERT INTO season_monitoring(media_id,season_number,monitored,prefer_season_pack,search_immediately,state,updated_at) VALUES($1,$2,true,true,true,'wanted',$3) ON CONFLICT(media_id,season_number) DO UPDATE SET monitored=true,prefer_season_pack=true,updated_at=EXCLUDED.updated_at`, result.MediaID.String(), *variant.Season, now.UTC()); err != nil {
				return IntakeResult{}, err
			}
			seasonInput := seerrSeasonByNumber(intake.Seasons, *variant.Season)
			if seasonInput != nil && len(seasonInput.Episodes) > 0 {
				digest := packExpectationDigest(result.MediaID, *seasonInput)
				candidateExpectationID := uuid.NewV7()
				var expectationText string
				if err := transaction.QueryRow(ctx, `INSERT INTO pack_expectation_sets(id,workflow_id,series_identity,season,source_revision,expectation_digest,created_at,frozen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$7) ON CONFLICT(workflow_id,expectation_digest) DO UPDATE SET frozen_at=pack_expectation_sets.frozen_at RETURNING id::text`, candidateExpectationID.String(), workflowID.String(), result.MediaID.String(), seasonInput.Number, snapshotRevision, digest, now.UTC()).Scan(&expectationText); err != nil {
					return IntakeResult{}, err
				}
				expectationID, _ := uuid.Parse(expectationText)
				for _, episode := range seasonInput.Episodes {
					if episode.Number <= 0 {
						continue
					}
					if _, err := transaction.Exec(ctx, `INSERT INTO pack_expected_episodes(expectation_id,season,episode,provider_episode_id,title,air_date) VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::date) ON CONFLICT DO NOTHING`, expectationID.String(), seasonInput.Number, episode.Number, episode.ProviderID, episode.Title, episode.AirDate); err != nil {
						return IntakeResult{}, err
					}
				}
			}
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO seerr_request_workflows(seerr_instance_id,request_id,workflow_id,attached_snapshot_revision,owns_workflow) VALUES($1,$2,$3,$4,true) ON CONFLICT(seerr_instance_id,request_id,workflow_id) DO UPDATE SET attached_snapshot_revision=EXCLUDED.attached_snapshot_revision,owns_workflow=seerr_request_workflows.owns_workflow OR EXCLUDED.owns_workflow`, intake.InstanceID, intake.RequestID, workflowID.String(), snapshotRevision); err != nil {
			return IntakeResult{}, err
		}
		payload, _ := json.Marshal(map[string]any{"workflow_id": workflowID.String(), "variant": variant.Name})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,1,'workflow.search_requested',$3,$4,$4)`, uuid.NewV7().String(), workflowID.String(), string(payload), now.UTC()); err != nil {
			return IntakeResult{}, err
		}
		result.WorkflowIDs = append(result.WorkflowIDs, workflowID)
		pendingVariants++
	}
	result.AlreadyAvailable = alreadyAvailable && pendingVariants == 0
	requestedVariants := make([]string, 0, len(variants))
	for _, variant := range variants {
		requestedVariants = append(requestedVariants, variant.Name)
	}
	if err := queueSeerrRequestStatusSync(ctx, transaction, intake.InstanceID, intake.RequestID, snapshotRevision, result.MediaID, edition, requestedVariants, now); err != nil {
		return IntakeResult{}, err
	}
	detail, _ := json.Marshal(map[string]any{"seerr_request_id": intake.RequestID, "workflow_ids": result.WorkflowIDs})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'seerr','request.intake','media',$2,$3,$4)`, uuid.NewV7().String(), result.MediaID.String(), string(detail), now.UTC()); err != nil {
		return IntakeResult{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return IntakeResult{}, err
	}
	return result, nil
}
