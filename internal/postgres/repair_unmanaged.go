package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/workflows"
)

// UnmanagedRepair describes a corrupted AltMount file reached through a
// library symlink Media Manager did not publish (older content), identified
// through Plex. MediaID is set when the title is known; Season/Episode and
// Episode (the TMDB snapshot) are set for an episode.
type UnmanagedRepair struct {
	AltMountID   uuid.UUID
	HealthID     int64
	FilePath     string
	RootID       uuid.UUID
	Location     string
	PlexLocation string
	Relative     string
	Target       string
	MediaID      uuid.UUID
	// NewMedia is catalogued in the same transaction when the title is not
	// known yet (MediaID is then taken from it).
	NewMedia     *catalog.MediaItem
	Kind         catalog.MediaKind
	Season       uint16
	Episode      uint16
	Snapshot     ManualEpisode
	ProfileID    uuid.UUID
	ReleaseTitle string
	// AudioLanguage is set for an upgrade of a file that lacks the audio
	// language its library requires (HealthID is then 0).
	AudioLanguage string
}

func (repair UnmanagedRepair) reason() (string, string) {
	if repair.AudioLanguage != "" {
		return RepairReasonMissingAudio, "the file has no " + repair.AudioLanguage + " audio track; a dubbed replacement is being acquired"
	}
	return RepairReasonCorrupted, "AltMount reports missing Usenet articles; a replacement is being acquired"
}

// UnmanagedRepairTracked reports whether a broken unmanaged symlink already has
// a repair, so a sweep does not repeat Plex and metadata lookups for it. For an
// audio upgrade, a skipped title and an upgrade that recently found nothing
// count as tracked too.
func (store *Store) UnmanagedRepairTracked(ctx context.Context, location, relative string, audioUpgrade bool, now time.Time) (bool, error) {
	var exists bool
	err := store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_repairs WHERE unmanaged_location=$1 AND unmanaged_relative=$2
		AND (state IN ('open','needs_attention') OR ($3 AND reason='missing_required_audio' AND (state='skipped' OR (state='not_found' AND retry_after>$4)))))`, location, relative, audioUpgrade, now.UTC()).Scan(&exists)
	return exists, err
}

// RecordUnmanagedRepairAttention records a broken unmanaged file that cannot
// be repaired automatically, with the reason, so it is visible and not
// retried every sweep.
func (store *Store) RecordUnmanagedRepairAttention(ctx context.Context, repair UnmanagedRepair, detail string, now time.Time) error {
	return store.recordUnmanagedRepair(ctx, repair, "needs_attention", detail, now)
}

// RecordUnmanagedRepairSkipped records an unmanaged file that needs no audio
// upgrade (the title's original language is the required one), so later
// sweeps do not look it up again.
func (store *Store) RecordUnmanagedRepairSkipped(ctx context.Context, repair UnmanagedRepair, detail string, now time.Time) error {
	return store.recordUnmanagedRepair(ctx, repair, "skipped", detail, now)
}

func (store *Store) recordUnmanagedRepair(ctx context.Context, repair UnmanagedRepair, state, detail string, now time.Time) error {
	var media *string
	if repair.MediaID != (uuid.UUID{}) {
		value := repair.MediaID.String()
		media = &value
	}
	reason, _ := repair.reason()
	_, err := store.Pool.Exec(ctx, `INSERT INTO altmount_repairs(id,altmount_instance_id,altmount_health_id,altmount_file_path,unmanaged_root_id,unmanaged_location,unmanaged_plex_location,unmanaged_relative,unmanaged_target,media_id,variant,broken_release_title,state,detail,created_at,reason,resolved_at)
		VALUES($1,$2,NULLIF($3,0),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,CASE WHEN $13='skipped' THEN $15::timestamptz END) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), repair.AltMountID.String(), repair.HealthID, repair.FilePath, repair.RootID.String(), repair.Location, repair.PlexLocation, repair.Relative, repair.Target, media, unmanagedVariant(repair), repair.ReleaseTitle, state, detail, now.UTC(), reason)
	return err
}

func unmanagedVariant(repair UnmanagedRepair) string {
	if repair.Kind == catalog.KindSeries {
		return workflows.EpisodeVariant(repair.Season, repair.Episode)
	}
	return "default"
}
