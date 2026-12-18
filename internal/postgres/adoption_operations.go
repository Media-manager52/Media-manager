package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func (store *Store) PrepareAdoptionOperations(ctx context.Context, batchID uuid.UUID, operations []AdoptionOperation) ([]AdoptionOperation, error) {
	if len(operations) < 1 || len(operations) > 500 {
		return nil, errors.New("invalid adoption operation count")
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	var state string
	if err := transaction.QueryRow(ctx, `SELECT state FROM adoption_batches WHERE id=$1 FOR UPDATE`, batchID.String()).Scan(&state); err != nil {
		return nil, err
	}
	if state != "executing" {
		return nil, ErrConcurrentModification
	}
	existing, err := queryAdoptionOperations(ctx, transaction, batchID)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		if !sameAdoptionOperations(existing, operations) {
			return nil, errors.New("persisted adoption journal differs from retry plan")
		}
		return existing, transaction.Commit(ctx)
	}
	seenOrdinal := map[int]bool{}
	for index := range operations {
		operation := &operations[index]
		if operation.ID == (uuid.UUID{}) {
			operation.ID = uuid.NewV7()
		}
		operation.BatchID = batchID
		operation.SourceRelative = strings.TrimSpace(operation.SourceRelative)
		operation.DestinationRelative = strings.TrimSpace(operation.DestinationRelative)
		if operation.ItemID == (uuid.UUID{}) || operation.SourceRootID == (uuid.UUID{}) || operation.DestinationRootID == (uuid.UUID{}) || operation.Ordinal < 1 || seenOrdinal[operation.Ordinal] || !slices.Contains([]string{"primary", "recognized_companion", "unknown_preserved"}, operation.Kind) || !slices.Contains([]string{"preserve", "rename", "copy_remove"}, operation.TransferMode) || !safeRelative(operation.SourceRelative) || !safeRelative(operation.DestinationRelative) || operation.SourceSize < 0 || len(operation.SourceSHA256) != sha256.Size*2 {
			return nil, errors.New("invalid adoption operation")
		}
		if _, err := hex.DecodeString(operation.SourceSHA256); err != nil || operation.TransferMode != "copy_remove" && operation.SourceRootID != operation.DestinationRootID {
			return nil, errors.New("invalid adoption operation fingerprint or roots")
		}
		seenOrdinal[operation.Ordinal] = true
		operation.State = "planned"
		if operation.Kind == "unknown_preserved" {
			operation.State = "preserved"
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO adoption_operations(id,batch_id,item_id,ordinal,kind,source_root_id,destination_root_id,transfer_mode,source_relative,destination_relative,source_size,source_modtime_ns,source_sha256,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,decode($13,'hex'),$14)`, operation.ID.String(), batchID.String(), operation.ItemID.String(), operation.Ordinal, operation.Kind, operation.SourceRootID.String(), operation.DestinationRootID.String(), operation.TransferMode, operation.SourceRelative, operation.DestinationRelative, operation.SourceSize, operation.SourceModTimeNS, operation.SourceSHA256, operation.State); err != nil {
			return nil, err
		}
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_items SET execution_state='planned' WHERE batch_id=$1 AND review_state='approved'`, batchID.String()); err != nil {
		return nil, err
	}
	return operations, transaction.Commit(ctx)
}

func sameAdoptionOperations(existing, planned []AdoptionOperation) bool {
	if len(existing) != len(planned) {
		return false
	}
	for index := range existing {
		left, right := existing[index], planned[index]
		if left.ItemID != right.ItemID || left.Ordinal != right.Ordinal || left.Kind != right.Kind || left.SourceRootID != right.SourceRootID || left.DestinationRootID != right.DestinationRootID || left.TransferMode != right.TransferMode || left.SourceRelative != right.SourceRelative || left.DestinationRelative != right.DestinationRelative || left.SourceSize != right.SourceSize || left.SourceModTimeNS != right.SourceModTimeNS || left.SourceSHA256 != right.SourceSHA256 {
			return false
		}
	}
	return true
}

func (store *Store) ListAdoptionOperations(ctx context.Context, batchID uuid.UUID) ([]AdoptionOperation, error) {
	return queryAdoptionOperations(ctx, store.Pool, batchID)
}

type adoptionOperationQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func queryAdoptionOperations(ctx context.Context, query adoptionOperationQuerier, batchID uuid.UUID) ([]AdoptionOperation, error) {
	rows, err := query.Query(ctx, `SELECT id::text,batch_id::text,item_id::text,ordinal,kind,source_root_id::text,destination_root_id::text,transfer_mode,source_relative,destination_relative,source_size,source_modtime_ns,encode(source_sha256,'hex'),state,COALESCE(last_error,''),applied_at,verified_at,rolled_back_at,media_info,COALESCE(encode(media_info_sha256,'hex'),''),media_info_recorded_at FROM adoption_operations WHERE batch_id=$1 ORDER BY ordinal`, batchID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AdoptionOperation{}
	for rows.Next() {
		var item AdoptionOperation
		var idText, batchText, itemText, sourceRootText, destinationRootText string
		var mediaInfo []byte
		if err := rows.Scan(&idText, &batchText, &itemText, &item.Ordinal, &item.Kind, &sourceRootText, &destinationRootText, &item.TransferMode, &item.SourceRelative, &item.DestinationRelative, &item.SourceSize, &item.SourceModTimeNS, &item.SourceSHA256, &item.State, &item.LastError, &item.AppliedAt, &item.VerifiedAt, &item.RolledBackAt, &mediaInfo, &item.MediaInfoSHA256, &item.MediaInfoRecordedAt); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.BatchID, _ = uuid.Parse(batchText)
		item.ItemID, _ = uuid.Parse(itemText)
		item.SourceRootID, _ = uuid.Parse(sourceRootText)
		item.DestinationRootID, _ = uuid.Parse(destinationRootText)
		if mediaInfo != nil {
			item.MediaInfo = append(json.RawMessage(nil), mediaInfo...)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
