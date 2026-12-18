package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func (store *Store) MarkRecycleRetained(ctx context.Context, entryID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state, entryKind string
	var adoptedText *string
	if err := transaction.QueryRow(ctx, `SELECT state,entry_kind,adopted_file_id::text FROM recycle_entries WHERE id=$1 FOR UPDATE`, entryID.String()).Scan(&state, &entryKind, &adoptedText); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if state == "retained" {
		return transaction.Commit(ctx)
	}
	if state != "planned" {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='retained' WHERE id=$1`, entryID.String()); err != nil {
		return err
	}
	if entryKind == "real_file" {
		if adoptedText == nil {
			return errors.New("real-file recycle entry has no adopted file")
		}
		command, err := transaction.Exec(ctx, `UPDATE adopted_files SET state='retained' WHERE id=$1 AND state='recycle_planned'`, *adoptedText)
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
	}
	payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,4,'plex.recycle_refresh_requested',$3,$4,$4) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), entryID.String(), string(payload), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) RequestRecycleRestore(ctx context.Context, entryID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state, mediaText, cycleText, entryKind, purpose string
	if err := transaction.QueryRow(ctx, `SELECT state,media_id::text,cycle_id::text,entry_kind,purpose FROM recycle_entries WHERE id=$1`, entryID.String()).Scan(&state, &mediaText, &cycleText, &entryKind, &purpose); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if entryKind != "link" || purpose != "media_delete" {
		return errors.New("adopted upgrade rollback requires a separately verified workflow")
	}
	if _, err := transaction.Exec(ctx, `SELECT 1 FROM media_items WHERE id=$1 FOR UPDATE`, mediaText); err != nil {
		return err
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,state FROM recycle_entries WHERE media_id=$1 AND cycle_id=$2 ORDER BY id FOR UPDATE`, mediaText, cycleText)
	if err != nil {
		return err
	}
	type sibling struct{ id, state string }
	var siblings []sibling
	for rows.Next() {
		var item sibling
		if err := rows.Scan(&item.id, &item.state); err != nil {
			rows.Close()
			return err
		}
		siblings = append(siblings, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range siblings {
		if item.state == "purged" || item.state == "purge_planned" || item.state == "awaiting_confirmation" || item.state == "failed" {
			return errors.New("the complete media item is no longer restorable")
		}
	}
	for _, item := range siblings {
		if item.state == "restored" || item.state == "restore_planned" {
			continue
		}
		if item.state != "retained" {
			return ErrConcurrentModification
		}
		if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='restore_planned' WHERE id=$1 AND state='retained'`, item.id); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": item.id})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,2,'recycle.restore_requested',$3,$4,$4) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), item.id, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}

func (store *Store) MarkRecycleRestored(ctx context.Context, entry RecycleEntry, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	if _, err := transaction.Exec(ctx, `SELECT 1 FROM media_items WHERE id=$1 FOR UPDATE`, entry.MediaID.String()); err != nil {
		return err
	}
	command, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='restored' WHERE id=$1 AND state='restore_planned'`, entry.ID.String())
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var state string
		if err := transaction.QueryRow(ctx, `SELECT state FROM recycle_entries WHERE id=$1`, entry.ID.String()).Scan(&state); err != nil {
			return err
		}
		if state != "restored" {
			return ErrConcurrentModification
		}
	} else {
		if entry.LinkVersionID == nil {
			return errors.New("link recycle entry has no library version")
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='current',displaced_at=NULL WHERE id=$1`, entry.LinkVersionID.String()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=$1 WHERE id=(SELECT library_link_id FROM library_link_versions WHERE id=$1)`, entry.LinkVersionID.String()); err != nil {
			return err
		}
		// A subtitle entry shares its video's version; putting the subtitle back
		// makes that companion current again.
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='current',displaced_at=NULL WHERE link_version_id=$1 AND destination_relative=$2 AND state='displaced'`, entry.LinkVersionID.String(), entry.OriginalRelative); err != nil {
			return err
		}
	}
	var notRestored int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM recycle_entries WHERE media_id=$1 AND cycle_id=$2 AND state<>'restored'`, entry.MediaID.String(), entry.CycleID.String()).Scan(&notRestored); err != nil {
		return err
	}
	if notRestored == 0 {
		if _, err := transaction.Exec(ctx, `UPDATE media_items SET deleted_at=NULL,revision=revision+1,updated_at=$2 WHERE id=$1`, entry.MediaID.String(), now.UTC()); err != nil {
			return err
		}
	}
	payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entry.ID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,5,'plex.recycle_refresh_requested',$3,$4,$4) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), entry.ID.String(), string(payload), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) PlexForRecycleEntry(ctx context.Context, entryID uuid.UUID) (RecycleEntry, LibraryRoot, Integration, error) {
	entry, err := store.LoadRecycleEntry(ctx, entryID)
	if err != nil {
		return RecycleEntry{}, LibraryRoot{}, Integration{}, err
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return RecycleEntry{}, LibraryRoot{}, Integration{}, err
	}
	var root LibraryRoot
	for _, candidate := range roots {
		if candidate.ID == entry.RootID {
			root = candidate
			break
		}
	}
	if root.ID == (uuid.UUID{}) || root.PlexInstanceID == nil {
		return RecycleEntry{}, LibraryRoot{}, Integration{}, errors.New("recycle entry has no Plex-enabled library root")
	}
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return RecycleEntry{}, LibraryRoot{}, Integration{}, err
	}
	for _, integration := range integrations {
		if integration.ID == *root.PlexInstanceID {
			return entry, root, integration, nil
		}
	}
	return RecycleEntry{}, LibraryRoot{}, Integration{}, errors.New("recycle entry Plex integration was not found")
}
