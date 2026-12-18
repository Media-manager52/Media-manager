package postgres

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Repair outcomes returned by PlanAltMountRepair.
const (
	RepairOpened         = "opened"          // a new repair workflow was created
	RepairAttached       = "attached"        // an open workflow for the scope already acquires a replacement
	RepairAlreadyOpen    = "already_open"    // this broken file already has a repair
	RepairUnmanaged      = "unmanaged"       // no current Media Manager link uses the file
	RepairBusy           = "busy"            // the publishing workflow is still in flight; retry next sweep
	RepairNeedsAttention = "needs_attention" // the scope cannot be repaired automatically
	RepairNotNeeded      = "not_needed"      // the title's original language is the required audio
	RepairRecentlyTried  = "recently_tried"  // an upgrade found nothing recently; retried later
)

// Repair reasons.
const (
	RepairReasonCorrupted    = "corrupted"
	RepairReasonMissingAudio = "missing_required_audio"
	RepairReasonMissingFile  = "missing_file"
	RepairReasonOwner        = "owner_requested"
)

// AudioUpgrade describes a published file that lacks the audio language its
// library requires. The replacement is acquired under ProfileID (the
// library's profile), not the profile the old file was acquired under.
type AudioUpgrade struct {
	Language  string
	ProfileID uuid.UUID
}

// AltMountRepair is one broken published file and its replacement workflow.
type AltMountRepair struct {
	ID                 uuid.UUID  `json:"id"`
	AltMountFilePath   string     `json:"altmount_file_path"`
	MediaID            *uuid.UUID `json:"media_id,omitempty"`
	Title              string     `json:"title"`
	Variant            string     `json:"variant"`
	RepairWorkflowID   *uuid.UUID `json:"repair_workflow_id,omitempty"`
	BrokenReleaseTitle string     `json:"broken_release_title"`
	Reason             string     `json:"reason"`
	State              string     `json:"state"`
	Detail             string     `json:"detail"`
	CreatedAt          time.Time  `json:"created_at"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
	RetryAfter         *time.Time `json:"retry_after,omitempty"`
}

// PlanAltMountRepair opens a repair for a file AltMount reported corrupted
// (Usenet articles are gone, so playback fails). The file must back a current
// Media Manager link. The repair acquires a replacement for exactly that movie
// or episode: an episode inside a season pack gets its own episode workflow.
// The broken release title is excluded from the repair's search, and the
// broken link is displaced once Plex confirms the replacement. AltMount
// content is never modified. Planning is idempotent per broken link.
func (store *Store) PlanAltMountRepair(ctx context.Context, altMountID uuid.UUID, healthID int64, filePath string, now time.Time) (string, error) {
	return store.planManagedRepair(ctx, altMountID, healthID, filePath, nil, RepairReasonCorrupted, now)
}

// PlanMissingAltMountFile opens a repair for a current publication whose
// AltMount file is gone from the mount. AltMount removes a file whose Usenet
// articles went missing and asks Radarr or Sonarr to replace it; nothing does,
// and AltMount stops reporting it, so the Plex item is left pointing at
// nothing. Media Manager acquires the replacement exactly like a corrupted
// file's.
func (store *Store) PlanMissingAltMountFile(ctx context.Context, altMountID uuid.UUID, filePath string, now time.Time) (string, error) {
	return store.planManagedRepair(ctx, altMountID, 0, filePath, nil, RepairReasonMissingFile, now)
}

// RequestAltMountReplacement opens a repair the owner asked for: a current
// publication that plays but badly (for example every seek waits seconds
// because many of its Usenet articles must be fetched from a backup
// provider). The replacement is acquired exactly like a corrupted file's: the
// current release title is excluded, and the old file keeps playing until
// Plex confirms the replacement. A path that backs no current publication is
// RepairUnmanaged.
func (store *Store) RequestAltMountReplacement(ctx context.Context, filePath string, now time.Time) (string, error) {
	return store.RequestAltMountReplacementForFile(ctx, filePath, nil, now)
}

// RequestAltMountReplacementForFile binds the owner's request to the exact
// current publication selected in the UI. Nil preserves the older path-only API.
func (store *Store) RequestAltMountReplacementForFile(ctx context.Context, filePath string, versionID *uuid.UUID, now time.Time) (string, error) {
	filePath = strings.Trim(strings.TrimSpace(filePath), "/")
	var versionValue any
	if versionID != nil {
		versionValue = versionID.String()
	}
	var altMountID string
	err := store.Pool.QueryRow(ctx, `SELECT job.altmount_instance_id::text
		FROM altmount_output_inventories inventory
		JOIN altmount_output_assets asset ON asset.inventory_id=inventory.id AND inventory.root_relative || '/' || asset.relative_path=$1
		JOIN library_link_versions version ON version.source_asset_id=asset.id AND version.state='current'
		JOIN altmount_jobs job ON job.id=inventory.job_id
		WHERE $1 LIKE inventory.root_relative || '/%' AND ($2::uuid IS NULL OR version.id=$2::uuid)
		ORDER BY version.id LIMIT 1`, filePath, versionValue).Scan(&altMountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RepairUnmanaged, nil
	}
	if err != nil {
		return "", err
	}
	id, err := uuid.Parse(altMountID)
	if err != nil {
		return "", errors.New("publication has an invalid AltMount client")
	}
	return store.planManagedRepairForFile(ctx, id, 0, filePath, nil, RepairReasonOwner, now, versionID)
}

// CurrentAltMountPublications returns the AltMount file path, as AltMount
// reports it, of every current publication from one AltMount client whose
// publishing workflow has finished, and of every unconfirmed publication of a
// current attempt that waits on the owner after a Plex timeout or a failed
// publication (its release is rejected when the file is gone).
func (store *Store) CurrentAltMountPublications(ctx context.Context, altMountID uuid.UUID) ([]string, error) {
	rows, err := store.Pool.Query(ctx, `SELECT DISTINCT inventory.root_relative || '/' || asset.relative_path
		FROM library_link_versions version
		JOIN altmount_output_assets asset ON asset.id=version.source_asset_id
		JOIN altmount_output_inventories inventory ON inventory.id=asset.inventory_id
		JOIN altmount_jobs job ON job.id=inventory.job_id AND job.altmount_instance_id=$1
		JOIN workflows workflow ON workflow.id=version.workflow_id
		WHERE (version.state='current' AND workflow.terminal_at IS NOT NULL)
		   OR (version.state IN ('verified','quarantined') AND version.altmount_job_id=job.id AND workflow.grab_attempt_id=job.id
		       AND workflow.terminal_at IS NULL AND workflow.state='needs_attention' AND workflow.attention_code IN ('plex_timeout','publication_failed'))
		UNION
		SELECT inventory.root_relative || '/' || asset.relative_path
		FROM altmount_jobs job
		JOIN workflows workflow ON workflow.grab_attempt_id=job.id AND workflow.id=job.workflow_id
		JOIN altmount_output_inventories inventory ON inventory.job_id=job.id
		JOIN altmount_output_assets asset ON asset.inventory_id=inventory.id AND asset.media_info IS NOT NULL
		WHERE job.altmount_instance_id=$1 AND workflow.terminal_at IS NULL
		  AND workflow.state='needs_attention' AND workflow.attention_code='publication_failed'
		  AND job.state='import_complete'
		  AND EXISTS(SELECT 1 FROM subtitle_verifications verification WHERE verification.inventory_id=inventory.id AND verification.status='verified' AND verification.altmount_job_id=job.id)
		ORDER BY 1`, altMountID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}
