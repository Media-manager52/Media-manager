package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

type AdoptionExecutionItem struct {
	Item  AdoptionItem
	Root  LibraryRoot
	Media catalog.MediaItem
	Plex  Integration
}

type AdoptionExecutionContext struct {
	Batch          AdoptionBatch
	SourceRoot     LibraryRoot
	Items          []AdoptionExecutionItem
	Operations     []AdoptionOperation
	ConfirmedItems map[uuid.UUID]bool
}

type AdoptionOperation struct {
	ID                  uuid.UUID       `json:"id"`
	BatchID             uuid.UUID       `json:"batch_id"`
	ItemID              uuid.UUID       `json:"item_id"`
	Ordinal             int             `json:"ordinal"`
	Kind                string          `json:"kind"`
	SourceRootID        uuid.UUID       `json:"source_root_id"`
	DestinationRootID   uuid.UUID       `json:"destination_root_id"`
	TransferMode        string          `json:"transfer_mode"`
	SourceRelative      string          `json:"source_relative"`
	DestinationRelative string          `json:"destination_relative"`
	SourceSize          int64           `json:"source_size"`
	SourceModTimeNS     int64           `json:"source_modtime_ns"`
	SourceSHA256        string          `json:"source_sha256"`
	State               string          `json:"state"`
	LastError           string          `json:"last_error,omitempty"`
	AppliedAt           *time.Time      `json:"applied_at,omitempty"`
	VerifiedAt          *time.Time      `json:"verified_at,omitempty"`
	RolledBackAt        *time.Time      `json:"rolled_back_at,omitempty"`
	MediaInfo           json.RawMessage `json:"media_info,omitempty"`
	MediaInfoSHA256     string          `json:"media_info_sha256,omitempty"`
	MediaInfoRecordedAt *time.Time      `json:"media_info_recorded_at,omitempty"`
}

type AdoptionPlexConfirmation struct {
	ItemID       uuid.UUID
	ObservedPath string
	RatingKey    string
	ProviderGUID string
	ConfirmedAt  time.Time
}

func (store *Store) QueueAdoptionExecution(ctx context.Context, id uuid.UUID, adoptedReplacementConfirmation string, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state string
	if err := transaction.QueryRow(ctx, `SELECT state FROM adoption_batches WHERE id=$1 FOR UPDATE`, id.String()).Scan(&state); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if state != "approved" {
		return errors.New("adoption plan is not approved for execution")
	}
	var approved, monitoringScopes, immediateSearches int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FILTER (WHERE review_state='approved'),count(*) FILTER (WHERE review_state='approved' AND COALESCE(monitoring_enabled,false)),count(*) FILTER (WHERE review_state='approved' AND COALESCE(search_immediately,false)) FROM adoption_items WHERE batch_id=$1`, id.String()).Scan(&approved, &monitoringScopes, &immediateSearches); err != nil {
		return err
	}
	if approved < 1 || approved > 25 {
		return fmt.Errorf("adoption execution requires 1 to 25 approved items")
	}
	replacementAuthorized := immediateSearches == 0
	if immediateSearches > 0 {
		replacementAuthorized = adoptedReplacementConfirmation == AdoptedReplacementConfirmation
		if !replacementAuthorized {
			return ErrAdoptedReplacementConfirmationRequired
		}
	}
	var defaultRootText string
	if err := transaction.QueryRow(ctx, `SELECT default_root_id::text FROM adoption_batches WHERE id=$1`, id.String()).Scan(&defaultRootText); err != nil {
		return err
	}
	defaultRootID, _ := uuid.Parse(defaultRootText)
	if monitoringScopes > 0 {
		if err := store.validateAdoptionMonitoring(ctx, transaction, id, defaultRootID, replacementAuthorized); err != nil {
			return err
		}
	}
	deadline := now.UTC().Add(15 * time.Minute)
	if _, err := transaction.Exec(ctx, `UPDATE adoption_batches SET state='executing',execution_deadline=$2,replacement_search_authorized_at=CASE WHEN $3 THEN $4::timestamptz ELSE NULL END,replacement_search_authorized_by=CASE WHEN $3 THEN 'owner' ELSE NULL END WHERE id=$1`, id.String(), deadline, immediateSearches > 0, now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_items SET execution_state=CASE WHEN review_state='approved' THEN 'queued' ELSE 'skipped' END WHERE batch_id=$1`, id.String()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"batch_id": id.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'adoption_batch',$2,1,'adoption.execute_requested',$3,$4,$4)`, uuid.NewV7().String(), id.String(), payload, now.UTC()); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"approved_items": approved, "confirmation": "explicit", "monitoring_items": monitoringScopes, "immediate_search_items": immediateSearches, "replacement_search_authorized": immediateSearches > 0})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','adoption.execution_queued','adoption_batch',$2,$3,$4)`, uuid.NewV7().String(), id.String(), detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) AdoptionExecutionContext(ctx context.Context, id uuid.UUID) (AdoptionExecutionContext, error) {
	batch, err := store.AdoptionBatch(ctx, id)
	if err != nil {
		return AdoptionExecutionContext{}, err
	}
	if batch.State != "executing" {
		return AdoptionExecutionContext{}, ErrConcurrentModification
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return AdoptionExecutionContext{}, err
	}
	rootByID := map[uuid.UUID]LibraryRoot{}
	for _, root := range roots {
		rootByID[root.ID] = root
	}
	sourceRoot, ok := rootByID[batch.DefaultRootID]
	if !ok || !sourceRoot.Enabled {
		return AdoptionExecutionContext{}, errors.New("adoption source root is no longer available")
	}
	result := AdoptionExecutionContext{Batch: batch, SourceRoot: sourceRoot, Items: []AdoptionExecutionItem{}, ConfirmedItems: map[uuid.UUID]bool{}}
	for _, item := range batch.Items {
		if item.ReviewState != "approved" || item.MediaID == nil || item.RootID == nil {
			continue
		}
		root, ok := rootByID[*item.RootID]
		if !ok || !root.Enabled || root.PlexInstanceID == nil {
			return AdoptionExecutionContext{}, errors.New("adoption root is no longer available")
		}
		media, err := store.GetMedia(ctx, *item.MediaID)
		if err != nil {
			return AdoptionExecutionContext{}, err
		}
		plexIntegration, err := store.Integration(ctx, *root.PlexInstanceID)
		if err != nil || plexIntegration.Kind != "plex" || !plexIntegration.Enabled {
			return AdoptionExecutionContext{}, errors.New("adoption Plex integration is no longer available")
		}
		result.Items = append(result.Items, AdoptionExecutionItem{Item: item, Root: root, Media: media, Plex: plexIntegration})
	}
	if len(result.Items) == 0 {
		return AdoptionExecutionContext{}, errors.New("adoption execution has no approved items")
	}
	result.Operations, err = store.ListAdoptionOperations(ctx, id)
	if err != nil {
		return AdoptionExecutionContext{}, err
	}
	confirmationRows, err := store.Pool.Query(ctx, `SELECT DISTINCT item_id::text FROM adoption_plex_confirmations WHERE batch_id=$1`, id.String())
	if err != nil {
		return AdoptionExecutionContext{}, err
	}
	defer confirmationRows.Close()
	for confirmationRows.Next() {
		var itemText string
		if err := confirmationRows.Scan(&itemText); err != nil {
			return AdoptionExecutionContext{}, err
		}
		itemID, _ := uuid.Parse(itemText)
		result.ConfirmedItems[itemID] = true
	}
	return result, confirmationRows.Err()
}
