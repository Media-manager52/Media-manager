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
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

func (store *Store) FailAdoptedRestore(ctx context.Context, entryID uuid.UUID, detail string, now time.Time) error {
	if len(detail) > 500 {
		detail = dbcore.TruncateText(detail, 500)
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var cycleText string
	if err := transaction.QueryRow(ctx, `SELECT cycle_id::text FROM recycle_entries WHERE id=$1 FOR UPDATE`, entryID.String()).Scan(&cycleText); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE adopted_files SET state='restore_attention' WHERE id IN (SELECT adopted_file_id FROM recycle_entries WHERE cycle_id=$1) AND state='restore_confirming'`, cycleText); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='failed' WHERE cycle_id=$1 AND state IN ('restore_planned','awaiting_confirmation')`, cycleText); err != nil {
		return err
	}
	audit, _ := json.Marshal(map[string]any{"reason": strings.TrimSpace(detail), "replacement_preserved": true, "owner_attention_required": true})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'worker','recycle.adopted_restore_needs_attention','recycle_cycle',$2,$3,$4)`, uuid.NewV7().String(), cycleText, audit, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) CompleteAdoptedRestore(ctx context.Context, entryID uuid.UUID, confirmations []AdoptedRestoreConfirmation, now time.Time) error {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var cycleText, replacementWorkflowText, plexVisibleRoot string
	var restoreDeadline time.Time
	if err := transaction.QueryRow(ctx, `SELECT entry.cycle_id::text,entry.replacement_workflow_id::text,root.plex_visible_root,entry.restore_deadline_at FROM recycle_entries entry JOIN library_roots root ON root.id=entry.root_id WHERE entry.id=$1 FOR UPDATE OF entry`, entryID.String()).Scan(&cycleText, &replacementWorkflowText, &plexVisibleRoot, &restoreDeadline); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if !now.UTC().Before(restoreDeadline) {
		return errors.New("adopted restore confirmation arrived after its deadline")
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,adopted_file_id::text,original_path,state FROM recycle_entries WHERE cycle_id=$1 ORDER BY id FOR UPDATE`, cycleText)
	if err != nil {
		return err
	}
	type sibling struct{ id, adoptedID, original, state string }
	var siblings []sibling
	for rows.Next() {
		var item sibling
		if err := rows.Scan(&item.id, &item.adoptedID, &item.original, &item.state); err != nil {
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
	byEntry := make(map[uuid.UUID]AdoptedRestoreConfirmation, len(confirmations))
	for _, confirmation := range confirmations {
		byEntry[confirmation.RecycleEntryID] = confirmation
	}
	if len(siblings) == 0 || len(byEntry) != len(siblings) {
		return errors.New("Plex confirmation count does not match adopted restore cycle")
	}
	for _, item := range siblings {
		if item.state != "awaiting_confirmation" {
			return ErrConcurrentModification
		}
		parsed, _ := uuid.Parse(item.id)
		confirmation, exists := byEntry[parsed]
		expectedPath := filepath.Clean(filepath.Join(plexVisibleRoot, item.original))
		if !exists || filepath.Clean(confirmation.ObservedPath) != expectedPath || strings.TrimSpace(confirmation.RatingKey) == "" || strings.TrimSpace(confirmation.ProviderGUID) == "" {
			return errors.New("Plex omitted an adopted restore path or identity")
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO adopted_restore_confirmations(recycle_entry_id,observed_path,rating_key,provider_guid,confirmed_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(recycle_entry_id) DO NOTHING`, item.id, expectedPath, confirmation.RatingKey, confirmation.ProviderGUID, confirmation.ConfirmedAt.UTC()); err != nil {
			return err
		}
	}
	linkRows, err := transaction.Query(ctx, `SELECT version.id::text,version.generation,link.id::text FROM library_link_versions version JOIN library_links link ON link.id=version.library_link_id WHERE version.workflow_id=$1 AND version.state='current' ORDER BY version.id FOR UPDATE OF version,link`, replacementWorkflowText)
	if err != nil {
		return err
	}
	type currentLink struct {
		versionID, linkID string
		generation        int
	}
	var links []currentLink
	for linkRows.Next() {
		var link currentLink
		if err := linkRows.Scan(&link.versionID, &link.generation, &link.linkID); err != nil {
			linkRows.Close()
			return err
		}
		links = append(links, link)
	}
	if err := linkRows.Err(); err != nil {
		linkRows.Close()
		return err
	}
	linkRows.Close()
	if len(links) == 0 {
		return errors.New("replacement publication is no longer current")
	}
	for _, link := range links {
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE id=$1`, link.versionID, now.UTC()); err != nil {
			return err
		}
		// The replacement's subtitle links leave with its video; the displaced
		// removal only removes companions marked displaced.
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='displaced',displaced_at=$2 WHERE link_version_id=$1 AND state='current'`, link.versionID, now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=NULL WHERE id=$1 AND current_version_id=$2`, link.linkID, link.versionID); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"version_id": link.versionID})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'link_version',$2,$3,'library.displaced_remove_requested',$4,$5,$5)`, uuid.NewV7().String(), link.versionID, link.generation, payload, now.UTC()); err != nil {
			return err
		}
	}
	for _, item := range siblings {
		parsed, _ := uuid.Parse(item.id)
		confirmation := byEntry[parsed]
		command, err := transaction.Exec(ctx, `UPDATE adopted_files SET state='current',displaced_at=NULL,plex_observed_path=$2,plex_item_key=$3,provider_guid=$4,verified_at=$5 WHERE id=$1 AND state='restore_confirming'`, item.adoptedID, filepath.Clean(confirmation.ObservedPath), confirmation.RatingKey, confirmation.ProviderGUID, confirmation.ConfirmedAt.UTC())
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
	}
	if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='restored' WHERE cycle_id=$1 AND state='awaiting_confirmation'`, cycleText); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,8,'plex.recycle_refresh_requested',$3,$4,$5)`, uuid.NewV7().String(), entryID.String(), payload, now.UTC(), now.UTC().Add(30*time.Second)); err != nil {
		return err
	}
	audit, _ := json.Marshal(map[string]any{"entries": len(siblings), "replacement_links": len(links), "plex_confirmed": true})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'worker','recycle.adopted_restore_completed','recycle_cycle',$2,$3,$4)`, uuid.NewV7().String(), cycleText, audit, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
