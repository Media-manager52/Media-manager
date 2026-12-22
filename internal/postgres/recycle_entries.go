package postgres

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5"
)

const recycleEntrySelect = `SELECT entry.id::text,entry.cycle_id::text,entry.media_id::text,media.title,entry.library_link_version_id::text,entry.adopted_file_id::text,entry.replacement_workflow_id::text,entry.root_id::text,entry.entry_kind,entry.purpose,root.destination_root,entry.original_path,COALESCE(entry.recycled_path,''),COALESCE(entry.expected_target,''),entry.expected_size,entry.expected_modtime_ns,entry.altmount_source_retained,entry.purge_after,entry.state,entry.confirmation_required,entry.restore_revision,entry.restore_attempts,entry.restore_requested_at,entry.restore_deadline_at,entry.restore_refresh_at,entry.created_at FROM recycle_entries entry JOIN media_items media ON media.id=entry.media_id JOIN library_roots root ON root.id=entry.root_id`

func (store *Store) LoadRecycleEntry(ctx context.Context, entryID uuid.UUID) (RecycleEntry, error) {
	rows, err := store.Pool.Query(ctx, recycleEntrySelect+` WHERE entry.id=$1`, entryID.String())
	if err != nil {
		return RecycleEntry{}, err
	}
	entries, err := scanRecycleEntries(rows)
	if err != nil {
		return RecycleEntry{}, err
	}
	if len(entries) == 0 {
		return RecycleEntry{}, ErrNotFound
	}
	return entries[0], nil
}

// ListRecycleEntries returns what is in the recycle bin, newest first, and after
// that what has left it. A deleted series can have hundreds of files, so what
// is still there comes before the history.
func (store *Store) ListRecycleEntries(ctx context.Context, limit int) ([]RecycleEntry, error) {
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	rows, err := store.Pool.Query(ctx, recycleEntrySelect+` ORDER BY entry.state IN ('restored','purged'),entry.created_at DESC,entry.id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return scanRecycleEntries(rows)
}

func scanRecycleEntries(rows pgx.Rows) ([]RecycleEntry, error) {
	defer rows.Close()
	result := []RecycleEntry{}
	for rows.Next() {
		var entry RecycleEntry
		var idText, cycleText, mediaText, rootText string
		var versionText, adoptedText, replacementWorkflowText *string
		var restoreRevision int64
		if err := rows.Scan(&idText, &cycleText, &mediaText, &entry.MediaTitle, &versionText, &adoptedText, &replacementWorkflowText, &rootText, &entry.EntryKind, &entry.Purpose, &entry.DestinationRoot, &entry.OriginalRelative, &entry.RecycleRelative, &entry.ExpectedTarget, &entry.ExpectedSize, &entry.ExpectedModTimeNS, &entry.AltMountSourceRetained, &entry.PurgeAfter, &entry.State, &entry.ConfirmationRequired, &restoreRevision, &entry.RestoreAttempts, &entry.RestoreRequestedAt, &entry.RestoreDeadlineAt, &entry.RestoreRefreshAt, &entry.CreatedAt); err != nil {
			return nil, err
		}
		entry.ID, _ = uuid.Parse(idText)
		entry.CycleID, _ = uuid.Parse(cycleText)
		entry.MediaID, _ = uuid.Parse(mediaText)
		entry.RootID, _ = uuid.Parse(rootText)
		entry.RestoreRevision = uint64(restoreRevision)
		if versionText != nil {
			parsed, _ := uuid.Parse(*versionText)
			entry.LinkVersionID = &parsed
		}
		if adoptedText != nil {
			parsed, _ := uuid.Parse(*adoptedText)
			entry.AdoptedFileID = &parsed
		}
		if replacementWorkflowText != nil {
			parsed, _ := uuid.Parse(*replacementWorkflowText)
			entry.ReplacementWorkflowID = &parsed
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}
