package postgres

import (
	"context"
	"crypto/sha256"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/subtitles"
)

func TestDeferredOutboxWorkDoesNotConsumeAnAttempt(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	eventID, aggregateID := uuid.NewV7(), uuid.NewV7()
	backgroundEventID := uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow_retry_discovery',$2,1,'workflow.discovery_rescan_requested','{}',now()-interval '1 hour',now())`, backgroundEventID.String(), uuid.NewV7().String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'test',$2,1,'test.deferred','{}',now(),now())`, eventID.String(), aggregateID.String()); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimOutbox(ctx, "test-owner", 1, time.Minute, false)
	if err != nil || len(claimed) != 1 || claimed[0].ID != eventID || claimed[0].Attempts != 1 {
		t.Fatalf("foreground work was not claimed before older recovery discovery: claimed=%+v err=%v", claimed, err)
	}
	retryAt := time.Now().UTC().Add(time.Minute)
	if err := store.DeferOutbox(ctx, eventID, "test-owner", "indexer_pacing_deferred", retryAt); err != nil {
		t.Fatal(err)
	}
	var attempts int
	var availableAt time.Time
	var leaseOwner *string
	var lastError string
	if err := store.Pool.QueryRow(ctx, `SELECT attempts,available_at,lease_owner,last_error FROM outbox_events WHERE id=$1`, eventID.String()).Scan(&attempts, &availableAt, &leaseOwner, &lastError); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 || leaseOwner != nil || lastError != "indexer_pacing_deferred" || availableAt.Before(retryAt.Add(-time.Second)) {
		t.Fatalf("attempts=%d available=%v owner=%v error=%q", attempts, availableAt, leaseOwner, lastError)
	}
}

func testNZBPackageIdentity(seed byte) [sha256.Size]byte {
	var identity [sha256.Size]byte
	identity[0] = seed
	return identity
}

func subtitleIntegrationStore(t *testing.T, ctx context.Context, databaseURL string, versions ...int64) *Store {
	t.Helper()
	schema := "mm_subtitle_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	connectionString := databaseURL
	if databaseURL == "env" {
		connectionString = ""
	}
	adminConfig, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	storeConfig, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		t.Fatal(err)
	}
	storeConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, storeConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	store := newStore(pool)
	version := CurrentSchemaVersion
	if len(versions) > 0 {
		version = versions[0]
	}
	if err := migrateThrough(ctx, store.Pool, version); err != nil {
		store.Close()
		t.Fatal(err)
	}
	return store
}

func seedSubtitleAttempt(t *testing.T, ctx context.Context, store *Store, workflowID, altMountID, indexerID uuid.UUID, generation int, nativeKey string) (AltMountJobContext, uuid.UUID, []uuid.UUID) {
	t.Helper()
	runID, observationID, candidateID, jobID, inventoryID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	videoID, sidecarID := uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,'targeted',$3,'complete',1,now(),now())`, runID.String(), workflowID.String(), []byte{byte(generation)}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_observations(id,indexer_instance_id,operation_key,native_guid,title,body_sha256,raw_fields,normalized_facts,parse_version,problems,observed_at) VALUES($1,$2,'test',$3,$4,$5,'[]','[]','test','[]',now())`, observationID.String(), indexerID.String(), nativeKey, "Subtitle.Integration.2026."+nativeKey, []byte{byte(generation)}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_candidates(id,workflow_id,search_run_id,observation_id,indexer_instance_id,native_key,title,download_locator_ref,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,now())`, candidateID.String(), workflowID.String(), runID.String(), observationID.String(), indexerID.String(), nativeKey, "Subtitle.Integration.2026."+nativeKey, "native:"+nativeKey); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO acquisition_rounds(id,workflow_id,round_ordinal,state,attempt_limit_snapshot,novelty_cutoff_sequence,policy_version,policy_snapshot,opened_at)
		SELECT $1,$2,1,'open',2,0,profile.policy_version,profile.policy,now() FROM workflows workflow JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id WHERE workflow.id=$2
		ON CONFLICT DO NOTHING`, uuid.NewV7().String(), workflowID.String()); err != nil {
		t.Fatal(err)
	}
	packageIdentity := testNZBPackageIdentity(byte(generation))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_jobs(id,workflow_id,candidate_id,altmount_instance_id,attempt_generation,upload_name,state,submission_started_at,revision,nzb_package_sha256,round_id,round_slot) VALUES($1,$2,$3,$4,$5,$6,'processing',now(),1,$7,(SELECT id FROM acquisition_rounds WHERE workflow_id=$2 AND state='open'),$5)`, jobID.String(), workflowID.String(), candidateID.String(), altMountID.String(), generation, nativeKey+".nzb", packageIdentity[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO workflow_attempted_releases(workflow_id,candidate_id,first_job_id,created_at) VALUES($1,$2,$3,now())`, workflowID.String(), candidateID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO workflow_submitted_packages(workflow_id,package_sha256,first_job_id,created_at) VALUES($1,$2,$3,now())`, workflowID.String(), packageIdentity[:], jobID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_inventories(id,job_id,generation,root_relative,inventory_digest,observed_at,frozen_at) VALUES($1,$2,1,$3,$4,now(),now())`, inventoryID.String(), jobID.String(), "completed/"+nativeKey, []byte(nativeKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_assets(id,inventory_id,relative_path,size_bytes,media_kind) VALUES($1,$2,'Movie.mkv',1000,'movie'),($3,$2,'Movie.da.srt',100,'movie')`, videoID.String(), inventoryID.String(), sidecarID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE workflows SET state='streaming_ready',selected_release_id=$2,grab_attempt_id=$3,revision=revision+1,updated_at=now(),attention_code=NULL,attention_detail=NULL WHERE id=$1`, workflowID.String(), candidateID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	job, err := store.LoadAltMountJob(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	return job, inventoryID, []uuid.UUID{videoID, sidecarID}
}

func seedEligibleCandidate(t *testing.T, ctx context.Context, store *Store, workflowID, indexerID uuid.UUID, nativeKey string, score int, observedAt time.Time) uuid.UUID {
	t.Helper()
	runID, observationID, candidateID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,'targeted',$3,'complete',1,$4,$4)`, runID.String(), workflowID.String(), []byte(nativeKey), observedAt.UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_observations(id,indexer_instance_id,operation_key,native_guid,title,body_sha256,raw_fields,normalized_facts,parse_version,problems,observed_at) VALUES($1,$2,'test',$3,$4,$5,'[]','[]','test','[]',$6)`, observationID.String(), indexerID.String(), nativeKey, "Subtitle.Integration.2026."+nativeKey, []byte(nativeKey), observedAt.UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_candidates(id,workflow_id,search_run_id,observation_id,indexer_instance_id,native_key,title,download_locator_ref,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, candidateID.String(), workflowID.String(), runID.String(), observationID.String(), indexerID.String(), nativeKey, "Subtitle.Integration.2026."+nativeKey, "native:"+nativeKey, observedAt.UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO candidate_decisions(workflow_id,candidate_id,policy_version,verdict,score,reasons,actor,decided_at) VALUES($1,$2,1,'eligible',$3,'[]','policy',$4)`, workflowID.String(), candidateID.String(), score, observedAt.UTC()); err != nil {
		t.Fatal(err)
	}
	return candidateID
}

func seedSubmittedSubtitleOutput(t *testing.T, ctx context.Context, store *Store, workflowID, candidateID, jobID uuid.UUID, nativeKey string) (AltMountJobContext, uuid.UUID, []uuid.UUID) {
	t.Helper()
	inventoryID, videoID, sidecarID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `UPDATE altmount_jobs SET state='processing',last_reconciled_at=now() WHERE id=$1 AND workflow_id=$2 AND candidate_id=$3`, jobID.String(), workflowID.String(), candidateID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_inventories(id,job_id,generation,root_relative,inventory_digest,observed_at,frozen_at) VALUES($1,$2,1,$3,$4,now(),now())`, inventoryID.String(), jobID.String(), "completed/"+nativeKey, []byte(nativeKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_assets(id,inventory_id,relative_path,size_bytes,media_kind) VALUES($1,$2,'Movie.mkv',1000,'movie'),($3,$2,'Movie.da.srt',100,'movie')`, videoID.String(), inventoryID.String(), sidecarID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE workflows SET state='streaming_ready',selected_release_id=$2,grab_attempt_id=$3,revision=revision+1,updated_at=now(),attention_code=NULL,attention_detail=NULL WHERE id=$1`, workflowID.String(), candidateID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	job, err := store.LoadAltMountJob(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	return job, inventoryID, []uuid.UUID{videoID, sidecarID}
}

func seedRetrievalCandidate(t *testing.T, ctx context.Context, store *Store, workflowID, indexerID uuid.UUID, nativeKey string) RetrievalContext {
	t.Helper()
	runID, observationID, candidateID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,'targeted',$3,'complete',1,now(),now())`, runID.String(), workflowID.String(), []byte{7}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_observations(id,indexer_instance_id,operation_key,native_guid,title,body_sha256,raw_fields,normalized_facts,parse_version,problems,observed_at) VALUES($1,$2,'test',$3,'Retrieval.Test.2026.1080p.WEB-DL',$4,'[]','[]','test','[]',now())`, observationID.String(), indexerID.String(), nativeKey, []byte{7}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_candidates(id,workflow_id,search_run_id,observation_id,indexer_instance_id,native_key,title,download_locator_ref,created_at) VALUES($1,$2,$3,$4,$5,$6,'Retrieval.Test.2026.1080p.WEB-DL',$7,now())`, candidateID.String(), workflowID.String(), runID.String(), observationID.String(), indexerID.String(), nativeKey, "native:"+nativeKey); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE workflows SET state='candidate_selected',selected_release_id=$2,revision=revision+1,updated_at=now() WHERE id=$1`, workflowID.String(), candidateID.String()); err != nil {
		t.Fatal(err)
	}
	retrieval, err := store.LoadRetrievalContext(ctx, workflowID, candidateID)
	if err != nil {
		t.Fatal(err)
	}
	return retrieval
}

func seedCurrentSubtitleVersion(t *testing.T, ctx context.Context, store *Store, mediaID, rootID, profileID, altMountID, indexerID uuid.UUID) uuid.UUID {
	t.Helper()
	workflowID, runID, observationID, candidateID, jobID, inventoryID, assetID, linkID, versionID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO workflows(id,media_id,state,root_id,quality_profile_id,download_client_id,variant,revision,terminal_at,created_at,updated_at) VALUES($1,$2,'plex_confirmed',$3,$4,$5,'default',1,now(),now(),now())`, workflowID.String(), mediaID.String(), rootID.String(), profileID.String(), altMountID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,'targeted',$3,'complete',1,now(),now())`, runID.String(), workflowID.String(), []byte{9}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_observations(id,indexer_instance_id,operation_key,native_guid,title,body_sha256,raw_fields,normalized_facts,parse_version,problems,observed_at) VALUES($1,$2,'test','old-guid','Old.Release',$3,'[]','[]','test','[]',now())`, observationID.String(), indexerID.String(), []byte{9}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO release_candidates(id,workflow_id,search_run_id,observation_id,indexer_instance_id,native_key,title,download_locator_ref,created_at) VALUES($1,$2,$3,$4,$5,'old-guid','Old.Release','native:old-guid',now())`, candidateID.String(), workflowID.String(), runID.String(), observationID.String(), indexerID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO acquisition_rounds(id,workflow_id,round_ordinal,state,attempt_limit_snapshot,novelty_cutoff_sequence,policy_version,policy_snapshot,opened_at) SELECT $1,$2,1,'plex_confirmed',2,0,profile.policy_version,profile.policy,now() FROM quality_profiles profile WHERE profile.id=$3`, uuid.NewV7().String(), workflowID.String(), profileID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_jobs(id,workflow_id,candidate_id,altmount_instance_id,attempt_generation,upload_name,state,submission_started_at,revision,round_id,round_slot) VALUES($1,$2,$3,$4,1,'old.nzb','import_complete',now(),1,(SELECT id FROM acquisition_rounds WHERE workflow_id=$2),1)`, jobID.String(), workflowID.String(), candidateID.String(), altMountID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO workflow_attempted_releases(workflow_id,candidate_id,first_job_id,created_at) VALUES($1,$2,$3,now())`, workflowID.String(), candidateID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_inventories(id,job_id,generation,root_relative,inventory_digest,observed_at,frozen_at) VALUES($1,$2,1,'old',$3,now(),now())`, inventoryID.String(), jobID.String(), []byte{9}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO altmount_output_assets(id,inventory_id,relative_path,size_bytes,media_kind) VALUES($1,$2,'Old.mkv',1000,'movie')`, assetID.String(), inventoryID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE workflows SET selected_release_id=$2,grab_attempt_id=$3 WHERE id=$1`, workflowID.String(), candidateID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO library_links(id,root_id,destination_relative,current_version_id,created_at) VALUES($1,$2,'Subtitle Integration (2026)/old.mkv',NULL,now())`, linkID.String(), rootID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO library_link_versions(id,library_link_id,workflow_id,source_asset_id,altmount_job_id,generation,source_relative,plex_visible_target,state,verified_at) VALUES($1,$2,$3,$4,$5,1,'old/Old.mkv','/mnt/altmount/old/Old.mkv','current',now())`, versionID.String(), linkID.String(), workflowID.String(), assetID.String(), jobID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE library_links SET current_version_id=$2 WHERE id=$1`, linkID.String(), versionID.String()); err != nil {
		t.Fatal(err)
	}
	return versionID
}

func unverifiedSubtitleResult(videoAssetID uuid.UUID, reason string) subtitles.Verification {
	return subtitles.Verification{SchemaVersion: 1, Status: "unverified", RequiredLanguages: []string{"da"}, PreferredLanguages: []string{"da"}, ObservedLanguages: []string{}, Videos: []subtitles.VideoEvidence{{AssetID: videoAssetID, RelativePath: "Movie.mkv", MediaInfo: mediainfo.Evidence{SchemaVersion: 1, ContainerNames: []string{"matroska"}, VideoTracks: []mediainfo.Track{{Index: 0, Codec: "hevc", Width: 1920, Height: 1080}}, AudioTracks: []mediainfo.Track{}, SubtitleTracks: []mediainfo.Track{}, Facts: map[string]any{"subtitle_languages": []string{}}}}}, FailureReasons: []string{reason}}
}
