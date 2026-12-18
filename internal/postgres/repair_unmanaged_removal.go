package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// UnmanagedRemoval is a broken unmanaged symlink whose replacement Plex
// confirmed.
type UnmanagedRemoval struct {
	RepairID        uuid.UUID
	DestinationRoot string
	Relative        string
	Target          string
	PlexLibraryID   string
	PlexVisibleRoot string
	PlexInstanceID  uuid.UUID
}

// LoadUnmanagedRemoval loads a pending removal of a broken unmanaged symlink.
func (store *Store) LoadUnmanagedRemoval(ctx context.Context, repairID uuid.UUID) (UnmanagedRemoval, error) {
	removal := UnmanagedRemoval{RepairID: repairID}
	var plexText string
	err := store.Pool.QueryRow(ctx, `SELECT repair.unmanaged_location,repair.unmanaged_relative,repair.unmanaged_target,COALESCE(root.plex_library_id,''),repair.unmanaged_plex_location,root.plex_instance_id::text
		FROM altmount_repairs repair JOIN library_roots root ON root.id=repair.unmanaged_root_id
		WHERE repair.id=$1 AND repair.state='open'`, repairID.String()).Scan(&removal.DestinationRoot, &removal.Relative, &removal.Target, &removal.PlexLibraryID, &removal.PlexVisibleRoot, &plexText)
	if errors.Is(err, pgx.ErrNoRows) {
		return UnmanagedRemoval{}, ErrNotFound
	}
	if err != nil {
		return UnmanagedRemoval{}, err
	}
	removal.PlexInstanceID, _ = uuid.Parse(plexText)
	return removal, nil
}

// CompleteUnmanagedRemoval marks an unmanaged repair repaired after its broken
// symlink was removed.
func (store *Store) CompleteUnmanagedRemoval(ctx context.Context, repairID uuid.UUID, now time.Time) error {
	_, err := store.Pool.Exec(ctx, `UPDATE altmount_repairs SET state='repaired',resolved_at=$2,detail='replacement confirmed in Plex; the old symlink was removed' WHERE id=$1 AND state='open'`, repairID.String(), now.UTC())
	return err
}
