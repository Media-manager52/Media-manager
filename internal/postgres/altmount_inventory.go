package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"path/filepath"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/packs"
)

func (store *Store) PersistAltMountInventory(ctx context.Context, job AltMountJobContext, inventory AltMountInventory, now time.Time) (uuid.UUID, []packs.ObservedAsset, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	defer transaction.Rollback(ctx)
	var current bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_jobs job JOIN workflows workflow ON workflow.id=job.workflow_id WHERE job.id=$1 AND workflow.grab_attempt_id=job.id)`, job.JobID.String()).Scan(&current); err != nil {
		return uuid.UUID{}, nil, err
	}
	if !current {
		return uuid.UUID{}, nil, ErrConcurrentModification
	}
	inventoryID := uuid.NewV7()
	digest, err := hex.DecodeString(inventory.Digest)
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	var existingText string
	if existingErr := transaction.QueryRow(ctx, `SELECT id::text FROM altmount_output_inventories WHERE job_id=$1 AND inventory_digest=$2`, job.JobID.String(), digest).Scan(&existingText); existingErr == nil {
		inventoryID, _ = uuid.Parse(existingText)
		rows, queryErr := transaction.Query(ctx, `SELECT id::text,relative_path,size_bytes FROM altmount_output_assets WHERE inventory_id=$1 ORDER BY relative_path`, inventoryID.String())
		if queryErr != nil {
			return uuid.UUID{}, nil, queryErr
		}
		var existingAssets []packs.ObservedAsset
		for rows.Next() {
			var assetText, path string
			var size int64
			if scanErr := rows.Scan(&assetText, &path, &size); scanErr != nil {
				rows.Close()
				return uuid.UUID{}, nil, scanErr
			}
			assetID, _ := uuid.Parse(assetText)
			existingAssets = append(existingAssets, packs.ObservedAsset{ID: assetID, RelativePath: path, Size: size})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return uuid.UUID{}, nil, err
		}
		if commitErr := transaction.Commit(ctx); commitErr != nil {
			return uuid.UUID{}, nil, commitErr
		}
		return inventoryID, existingAssets, nil
	} else if !errors.Is(existingErr, pgx.ErrNoRows) {
		return uuid.UUID{}, nil, existingErr
	}
	var generation int
	if err := transaction.QueryRow(ctx, `SELECT COALESCE(MAX(generation),0)+1 FROM altmount_output_inventories WHERE job_id=$1`, job.JobID.String()).Scan(&generation); err != nil {
		return uuid.UUID{}, nil, err
	}
	rootRelative := inventory.LocalRelative
	if rootRelative == "" {
		rootRelative = "."
	}
	var returnedID string
	if err := transaction.QueryRow(ctx, `INSERT INTO altmount_output_inventories(id,job_id,generation,root_relative,inventory_digest,observed_at,frozen_at) VALUES($1,$2,$3,$4,$5,$6,$6) ON CONFLICT(job_id,inventory_digest) DO UPDATE SET observed_at=altmount_output_inventories.observed_at RETURNING id::text`, inventoryID.String(), job.JobID.String(), generation, rootRelative, digest, now.UTC()).Scan(&returnedID); err != nil {
		return uuid.UUID{}, nil, err
	}
	returned, _ := uuid.Parse(returnedID)
	if returned != inventoryID {
		rows, queryErr := transaction.Query(ctx, `SELECT id::text,relative_path,size_bytes FROM altmount_output_assets WHERE inventory_id=$1 ORDER BY relative_path`, returned.String())
		if queryErr != nil {
			return uuid.UUID{}, nil, queryErr
		}
		var existing []packs.ObservedAsset
		for rows.Next() {
			var idText, path string
			var size int64
			if scanErr := rows.Scan(&idText, &path, &size); scanErr != nil {
				rows.Close()
				return uuid.UUID{}, nil, scanErr
			}
			assetID, _ := uuid.Parse(idText)
			existing = append(existing, packs.ObservedAsset{ID: assetID, RelativePath: path, Size: size})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return uuid.UUID{}, nil, err
		}
		if err := transaction.Commit(ctx); err != nil {
			return uuid.UUID{}, nil, err
		}
		return returned, existing, nil
	}
	var assets []packs.ObservedAsset
	for _, file := range inventory.Files {
		if file.Size <= 0 {
			continue
		}
		assetID := uuid.NewV7()
		relative := filepath.ToSlash(file.RelativePath)
		if _, err := transaction.Exec(ctx, `INSERT INTO altmount_output_assets(id,inventory_id,relative_path,size_bytes,media_kind) VALUES($1,$2,$3,$4,$5)`, assetID.String(), inventoryID.String(), relative, file.Size, job.Media.Kind); err != nil {
			return uuid.UUID{}, nil, err
		}
		assets = append(assets, packs.ObservedAsset{ID: assetID, RelativePath: relative, Size: file.Size})
	}
	if err := transaction.Commit(ctx); err != nil {
		return uuid.UUID{}, nil, err
	}
	return inventoryID, assets, nil
}
