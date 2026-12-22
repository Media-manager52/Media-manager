package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

type RecycleEntry struct {
	ID                     uuid.UUID  `json:"id"`
	CycleID                uuid.UUID  `json:"cycle_id"`
	MediaID                uuid.UUID  `json:"media_id"`
	MediaTitle             string     `json:"media_title"`
	LinkVersionID          *uuid.UUID `json:"library_link_version_id,omitempty"`
	AdoptedFileID          *uuid.UUID `json:"adopted_file_id,omitempty"`
	ReplacementWorkflowID  *uuid.UUID `json:"-"`
	RootID                 uuid.UUID  `json:"root_id"`
	EntryKind              string     `json:"entry_kind"`
	Purpose                string     `json:"purpose"`
	DestinationRoot        string     `json:"-"`
	OriginalRelative       string     `json:"original_relative"`
	RecycleRelative        string     `json:"recycle_relative"`
	ExpectedTarget         string     `json:"-"`
	ExpectedSize           *int64     `json:"expected_size,omitempty"`
	ExpectedModTimeNS      *int64     `json:"-"`
	AltMountSourceRetained bool       `json:"altmount_source_retained"`
	PurgeAfter             time.Time  `json:"purge_after"`
	State                  string     `json:"state"`
	ConfirmationRequired   bool       `json:"confirmation_required"`
	RestoreRevision        uint64     `json:"-"`
	RestoreAttempts        int        `json:"restore_attempts"`
	RestoreRequestedAt     *time.Time `json:"restore_requested_at,omitempty"`
	RestoreDeadlineAt      *time.Time `json:"restore_deadline_at,omitempty"`
	RestoreRefreshAt       *time.Time `json:"restore_refresh_at,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
}

func (store *Store) PlanMediaRecycle(ctx context.Context, mediaID uuid.UUID, now time.Time) ([]RecycleEntry, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	var title string
	var deletedAt *time.Time
	if err := transaction.QueryRow(ctx, `SELECT title,deleted_at FROM media_items WHERE id=$1 FOR UPDATE`, mediaID.String()).Scan(&title, &deletedAt); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if deletedAt != nil {
		rows, err := transaction.Query(ctx, recycleEntrySelect+` WHERE entry.media_id=$1 AND entry.cycle_id=(SELECT cycle_id FROM recycle_entries WHERE media_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1) AND entry.state IN ('planned','retained','purge_planned') ORDER BY entry.created_at,entry.id`, mediaID.String())
		if err != nil {
			return nil, err
		}
		entries, err := scanRecycleEntries(rows)
		if err != nil {
			return nil, err
		}
		return entries, transaction.Commit(ctx)
	}
	var active int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM workflows WHERE media_id=$1 AND terminal_at IS NULL`, mediaID.String()).Scan(&active); err != nil {
		return nil, err
	}
	if active > 0 {
		return nil, refuse("media_has_open_work", "media has an active workflow; cancel or finish it before deleting", "Send cancel_open_work=true to cancel waiting and monitoring work first, or cancel each workflow.")
	}
	var adoptedProtected bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM adopted_files WHERE media_id=$1 AND state IN ('current','recycle_planned','retained','restore_confirming','restore_attention'))`, mediaID.String()).Scan(&adoptedProtected); err != nil {
		return nil, err
	}
	if adoptedProtected {
		return nil, refuse("media_has_own_files", "adopted real files and their recycle retention must be resolved before deleting the media item", "Files a better release has replaced can be purged in the recycle bin 30 days later; a current adopted file is never deleted.")
	}
	// A verified version is a link already in the library whose Plex
	// confirmation never finished (for example a timed-out confirmation the
	// owner cancelled). Deleting the title recycles it like a current one, so no
	// link Media Manager created is left behind in Plex.
	rows, err := transaction.Query(ctx, `SELECT version.id::text,link.id::text,root.id::text,root.destination_root,link.destination_relative,version.plex_visible_target
		FROM library_link_versions version JOIN library_links link ON link.id=version.library_link_id JOIN library_roots root ON root.id=link.root_id JOIN workflows workflow ON workflow.id=version.workflow_id
		WHERE workflow.media_id=$1 AND version.state IN ('current','verified') FOR UPDATE OF version,link`, mediaID.String())
	if err != nil {
		return nil, err
	}
	type currentLink struct{ versionID, linkID, rootID, destinationRoot, relative, target string }
	var links []currentLink
	for rows.Next() {
		var link currentLink
		if err := rows.Scan(&link.versionID, &link.linkID, &link.rootID, &link.destinationRoot, &link.relative, &link.target); err != nil {
			rows.Close()
			return nil, err
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(links) == 0 {
		if _, err := transaction.Exec(ctx, `UPDATE media_items SET deleted_at=$2,revision=revision+1,updated_at=$2 WHERE id=$1`, mediaID.String(), now.UTC()); err != nil {
			return nil, err
		}
		if _, err := transaction.Exec(ctx, `UPDATE external_identities SET state='unverified',source=source || ':unpublished_archived' WHERE media_id=$1 AND state='verified'`, mediaID.String()); err != nil {
			return nil, err
		}
		detail, _ := json.Marshal(map[string]any{"title": title, "entries": 0, "unpublished": true})
		if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','media.archived_unpublished','media',$2,$3,$4)`, uuid.NewV7().String(), mediaID.String(), string(detail), now.UTC()); err != nil {
			return nil, err
		}
		return []RecycleEntry{}, transaction.Commit(ctx)
	}
	purgeAfter := now.UTC().Add(30 * 24 * time.Hour)
	cycleID := uuid.NewV7()
	entries := make([]RecycleEntry, 0, len(links))
	for _, link := range links {
		entryID := uuid.NewV7()
		versionID, _ := uuid.Parse(link.versionID)
		rootID, _ := uuid.Parse(link.rootID)
		recycleRelative := filepath.Join(".media-manager-recycle", entryID.String(), link.relative)
		if _, err := transaction.Exec(ctx, `INSERT INTO recycle_entries(id,cycle_id,library_link_version_id,media_id,root_id,entry_kind,original_path,recycled_path,expected_target,altmount_source_retained,purge_after,state,confirmation_required,created_at) VALUES($1,$2,$3,$4,$5,'link',$6,$7,$8,true,$9,'planned',false,$10)`, entryID.String(), cycleID.String(), versionID.String(), mediaID.String(), rootID.String(), link.relative, recycleRelative, link.target, purgeAfter, now.UTC()); err != nil {
			return nil, err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE id=$1`, versionID.String(), now.UTC()); err != nil {
			return nil, err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=NULL WHERE id=$1 AND current_version_id=$2`, link.linkID, versionID.String()); err != nil {
			return nil, err
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,1,'recycle.move_requested',$3,$4,$4)`, uuid.NewV7().String(), entryID.String(), string(payload), now.UTC()); err != nil {
			return nil, err
		}
		entries = append(entries, RecycleEntry{ID: entryID, CycleID: cycleID, MediaID: mediaID, LinkVersionID: &versionID, RootID: rootID, EntryKind: "link", Purpose: "media_delete", DestinationRoot: link.destinationRoot, OriginalRelative: link.relative, RecycleRelative: recycleRelative, ExpectedTarget: link.target, AltMountSourceRetained: true, PurgeAfter: purgeAfter, State: "planned", CreatedAt: now.UTC()})
		companions, err := recycleCompanionEntries(ctx, transaction, cycleID, mediaID, versionID, rootID, link.destinationRoot, purgeAfter, now)
		if err != nil {
			return nil, err
		}
		entries = append(entries, companions...)
	}
	if _, err := transaction.Exec(ctx, `UPDATE media_items SET deleted_at=$2,revision=revision+1,updated_at=$2 WHERE id=$1`, mediaID.String(), now.UTC()); err != nil {
		return nil, err
	}
	detail, _ := json.Marshal(map[string]any{"title": title, "entries": len(entries), "purge_after": purgeAfter})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','media.recycle_planned','media',$2,$3,$4)`, uuid.NewV7().String(), mediaID.String(), string(detail), now.UTC()); err != nil {
		return nil, err
	}
	return entries, transaction.Commit(ctx)
}

// recycleCompanionEntries moves a deleted title's subtitle links into the
// recycle bin beside its video, so no .srt symlink is left in the Plex folder.
// Each companion becomes its own link entry on the same library version; the
// whole cycle is restored or purged together, exactly like the video.
func recycleCompanionEntries(ctx context.Context, transaction pgx.Tx, cycleID, mediaID, versionID, rootID uuid.UUID, destinationRoot string, purgeAfter, now time.Time) ([]RecycleEntry, error) {
	rows, err := transaction.Query(ctx, `SELECT destination_relative,plex_visible_target FROM library_link_companions WHERE link_version_id=$1 AND state IN ('current','verified') ORDER BY destination_relative FOR UPDATE`, versionID.String())
	if err != nil {
		return nil, err
	}
	type companion struct{ relative, target string }
	var companions []companion
	for rows.Next() {
		var item companion
		if err := rows.Scan(&item.relative, &item.target); err != nil {
			rows.Close()
			return nil, err
		}
		companions = append(companions, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	entries := make([]RecycleEntry, 0, len(companions))
	for _, item := range companions {
		entryID := uuid.NewV7()
		recycleRelative := filepath.Join(".media-manager-recycle", entryID.String(), item.relative)
		if _, err := transaction.Exec(ctx, `INSERT INTO recycle_entries(id,cycle_id,library_link_version_id,media_id,root_id,entry_kind,original_path,recycled_path,expected_target,altmount_source_retained,purge_after,state,confirmation_required,created_at) VALUES($1,$2,$3,$4,$5,'link',$6,$7,$8,true,$9,'planned',false,$10)`, entryID.String(), cycleID.String(), versionID.String(), mediaID.String(), rootID.String(), item.relative, recycleRelative, item.target, purgeAfter, now.UTC()); err != nil {
			return nil, err
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,1,'recycle.move_requested',$3,$4,$4)`, uuid.NewV7().String(), entryID.String(), string(payload), now.UTC()); err != nil {
			return nil, err
		}
		entries = append(entries, RecycleEntry{ID: entryID, CycleID: cycleID, MediaID: mediaID, LinkVersionID: &versionID, RootID: rootID, EntryKind: "link", Purpose: "media_delete", DestinationRoot: destinationRoot, OriginalRelative: item.relative, RecycleRelative: recycleRelative, ExpectedTarget: item.target, AltMountSourceRetained: true, PurgeAfter: purgeAfter, State: "planned", CreatedAt: now.UTC()})
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='displaced',displaced_at=$2 WHERE link_version_id=$1 AND state IN ('current','verified')`, versionID.String(), now.UTC()); err != nil {
		return nil, err
	}
	return entries, nil
}
