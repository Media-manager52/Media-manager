package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

const AdoptedRestoreConfirmationPhrase = "RESTORE RETAINED ADOPTED FILE AFTER PLEX VERIFICATION"

type AdoptedRestoreContext struct {
	Leader      RecycleEntry
	Entries     []RecycleEntry
	Media       catalog.MediaItem
	Root        LibraryRoot
	Integration Integration
}

type AdoptedRestoreConfirmation struct {
	RecycleEntryID uuid.UUID
	ObservedPath   string
	RatingKey      string
	ProviderGUID   string
	ConfirmedAt    time.Time
}

func (store *Store) RequestAdoptedRestore(ctx context.Context, entryID uuid.UUID, confirmation string, now time.Time) error {
	if confirmation != AdoptedRestoreConfirmationPhrase {
		return errors.New("exact adopted-file restore confirmation is required")
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var cycleText, mediaText, state, entryKind, purpose string
	var replacementWorkflowValue *string
	if err := transaction.QueryRow(ctx, `SELECT cycle_id::text,media_id::text,replacement_workflow_id::text,state,entry_kind,purpose FROM recycle_entries WHERE id=$1`, entryID.String()).Scan(&cycleText, &mediaText, &replacementWorkflowValue, &state, &entryKind, &purpose); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if state != "retained" || entryKind != "real_file" || purpose != "upgrade_displacement" || replacementWorkflowValue == nil {
		return errors.New("recycle cycle is not a retained adopted upgrade")
	}
	replacementWorkflowText := *replacementWorkflowValue
	var mediaKind catalog.MediaKind
	if err := transaction.QueryRow(ctx, `SELECT kind FROM media_items WHERE id=$1 FOR UPDATE`, mediaText).Scan(&mediaKind); err != nil {
		return err
	}
	var active int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM workflows WHERE media_id=$1 AND (variant,edition)=(SELECT variant,edition FROM workflows WHERE id=$2) AND terminal_at IS NULL`, mediaText, replacementWorkflowText).Scan(&active); err != nil {
		return err
	}
	if active != 0 {
		return errors.New("media has an active workflow; finish or cancel it before restoring adopted files")
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,adopted_file_id::text,root_id::text,state,entry_kind,purpose,replacement_workflow_id::text FROM recycle_entries WHERE cycle_id=$1 ORDER BY id FOR UPDATE`, cycleText)
	if err != nil {
		return err
	}
	type sibling struct{ id, adoptedID, rootID, state, kind, purpose, replacementWorkflow string }
	var siblings []sibling
	for rows.Next() {
		var item sibling
		if err := rows.Scan(&item.id, &item.adoptedID, &item.rootID, &item.state, &item.kind, &item.purpose, &item.replacementWorkflow); err != nil {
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
	if len(siblings) == 0 {
		return ErrNotFound
	}
	if mediaKind == catalog.KindMovie && len(siblings) != 1 {
		return errors.New("a movie adopted restore must contain exactly one primary file")
	}
	for _, item := range siblings {
		if item.state != "retained" || item.kind != "real_file" || item.purpose != "upgrade_displacement" || item.replacementWorkflow != replacementWorkflowText || item.adoptedID == "" || item.rootID != siblings[0].rootID {
			return errors.New("the complete adopted-file cycle is not restorable")
		}
	}
	var currentLinks, totalLinks int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='current'),count(*) FROM library_link_versions WHERE workflow_id=$1`, replacementWorkflowText).Scan(&currentLinks, &totalLinks); err != nil {
		return err
	}
	if currentLinks == 0 || currentLinks != totalLinks || mediaKind == catalog.KindMovie && currentLinks != 1 {
		return errors.New("the complete Plex-confirmed replacement publication is no longer current")
	}
	deadline := now.UTC().Add(15 * time.Minute)
	for _, item := range siblings {
		if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='restore_planned',restore_revision=1,restore_attempts=0,restore_requested_at=$2,restore_deadline_at=$3,restore_refresh_at=NULL,restore_requested_by='owner' WHERE id=$1`, item.id, now.UTC(), deadline); err != nil {
			return err
		}
		command, err := transaction.Exec(ctx, `UPDATE adopted_files SET state='restore_confirming' WHERE id=$1 AND state='retained'`, item.adoptedID)
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": item.id})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,5,'recycle.restore_requested',$3,$4,$4)`, uuid.NewV7().String(), item.id, payload, now.UTC()); err != nil {
			return err
		}
	}
	detail, _ := json.Marshal(map[string]any{"entries": len(siblings), "plex_verification_required": true, "replacement_remains_current": true})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','recycle.adopted_restore_requested','recycle_cycle',$2,$3,$4)`, uuid.NewV7().String(), cycleText, detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) MarkAdoptedRestoreAwaitingPlex(ctx context.Context, entryID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var cycleText string
	if err := transaction.QueryRow(ctx, `SELECT cycle_id::text FROM recycle_entries WHERE id=$1`, entryID.String()).Scan(&cycleText); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,state FROM recycle_entries WHERE cycle_id=$1 ORDER BY id FOR UPDATE`, cycleText)
	if err != nil {
		return err
	}
	state := ""
	for rows.Next() {
		var siblingID, siblingState string
		if err := rows.Scan(&siblingID, &siblingState); err != nil {
			rows.Close()
			return err
		}
		if siblingID == entryID.String() {
			state = siblingState
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if state == "" {
		return ErrNotFound
	}
	if state == "awaiting_confirmation" || state == "restored" || state == "failed" {
		return transaction.Commit(ctx)
	}
	if state != "restore_planned" {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='awaiting_confirmation' WHERE id=$1`, entryID.String()); err != nil {
		return err
	}
	var remaining int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM recycle_entries WHERE cycle_id=$1 AND state='restore_planned'`, cycleText).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		var leaderText string
		var revision int64
		if err := transaction.QueryRow(ctx, `SELECT id::text,restore_revision FROM recycle_entries WHERE cycle_id=$1 ORDER BY id LIMIT 1 FOR UPDATE`, cycleText).Scan(&leaderText, &revision); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": leaderText})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,$3,'plex.adopted_restore_confirm_requested',$4,$5,$5)`, uuid.NewV7().String(), leaderText, revision, payload, now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
