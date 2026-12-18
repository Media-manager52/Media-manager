package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"
)

func (store *Store) LoadAdoptedRestoreContext(ctx context.Context, entryID uuid.UUID) (AdoptedRestoreContext, error) {
	entry, err := store.LoadRecycleEntry(ctx, entryID)
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	rows, err := store.Pool.Query(ctx, recycleEntrySelect+` WHERE entry.cycle_id=$1 ORDER BY entry.id`, entry.CycleID.String())
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	entries, err := scanRecycleEntries(rows)
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	if len(entries) == 0 {
		return AdoptedRestoreContext{}, ErrNotFound
	}
	result := AdoptedRestoreContext{Leader: entries[0], Entries: entries}
	for _, candidate := range entries {
		if candidate.EntryKind != "real_file" || candidate.Purpose != "upgrade_displacement" || candidate.RootID != result.Leader.RootID || candidate.ReplacementWorkflowID == nil || result.Leader.ReplacementWorkflowID == nil || *candidate.ReplacementWorkflowID != *result.Leader.ReplacementWorkflowID {
			return AdoptedRestoreContext{}, ErrConcurrentModification
		}
	}
	result.Media, err = store.GetMedia(ctx, result.Leader.MediaID)
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	for _, root := range roots {
		if root.ID == result.Leader.RootID {
			result.Root = root
			break
		}
	}
	if result.Root.ID == (uuid.UUID{}) || !result.Root.Enabled || result.Root.PlexInstanceID == nil || result.Root.PlexLibraryID == "" {
		return AdoptedRestoreContext{}, errors.New("adopted restore has no enabled Plex library")
	}
	result.Integration, err = store.Integration(ctx, *result.Root.PlexInstanceID)
	if err != nil {
		return AdoptedRestoreContext{}, err
	}
	return result, nil
}

func (store *Store) MarkAdoptedRestoreRefreshed(ctx context.Context, entryID uuid.UUID, expectedRevision uint64, now, next time.Time) error {
	return store.rescheduleAdoptedRestore(ctx, entryID, expectedRevision, true, now, next)
}

func (store *Store) RescheduleAdoptedRestoreConfirmation(ctx context.Context, entryID uuid.UUID, expectedRevision uint64, now, next time.Time) error {
	return store.rescheduleAdoptedRestore(ctx, entryID, expectedRevision, false, now, next)
}

func (store *Store) rescheduleAdoptedRestore(ctx context.Context, entryID uuid.UUID, expectedRevision uint64, refreshed bool, now, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	refreshValue := any(nil)
	attemptIncrement := 1
	if refreshed {
		refreshValue = now.UTC()
		attemptIncrement = 0
	}
	var revision int64
	command := `UPDATE recycle_entries SET restore_revision=restore_revision+1,restore_attempts=restore_attempts+$4,restore_refresh_at=COALESCE(restore_refresh_at,$3) WHERE id=$1 AND state='awaiting_confirmation' AND restore_revision=$2 RETURNING restore_revision`
	if err := transaction.QueryRow(ctx, command, entryID.String(), int64(expectedRevision), refreshValue, attemptIncrement).Scan(&revision); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,$3,'plex.adopted_restore_confirm_requested',$4,$5,$6)`, uuid.NewV7().String(), entryID.String(), revision, payload, now.UTC(), next.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
