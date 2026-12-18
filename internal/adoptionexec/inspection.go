package adoptionexec

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

func inspectedOperation(ctx context.Context, sourceRootPath string, batchID, itemID uuid.UUID, ordinal int, kind string, sourceRootID, destinationRootID uuid.UUID, source, destination string) (postgres.AdoptionOperation, error) {
	size, modTimeNS, digest, err := library.InspectRegularFile(ctx, sourceRootPath, source)
	if err != nil {
		return postgres.AdoptionOperation{}, errors.New("adoption source is not a regular file")
	}
	mode := "copy_remove"
	if kind == "unknown_preserved" || sourceRootID == destinationRootID && source == destination {
		mode = "preserve"
	} else if sourceRootID == destinationRootID {
		mode = "rename"
	}
	return postgres.AdoptionOperation{ID: uuid.NewV7(), BatchID: batchID, ItemID: itemID, Ordinal: ordinal, Kind: kind, SourceRootID: sourceRootID, DestinationRootID: destinationRootID, TransferMode: mode, SourceRelative: source, DestinationRelative: destination, SourceSize: size, SourceModTimeNS: modTimeNS, SourceSHA256: digest, State: "planned"}, nil
}

type operationStore interface {
	MarkAdoptionOperation(context.Context, uuid.UUID, string, string, time.Time) error
}

type mediaInfoStore interface {
	RecordAdoptionMediaInfo(context.Context, uuid.UUID, json.RawMessage, time.Time) error
}

func captureMediaInfo(ctx context.Context, store mediaInfoStore, probe MediaInfoProbe, rootPaths map[uuid.UUID]string, operations []postgres.AdoptionOperation) error {
	for _, operation := range operations {
		if operation.Kind != "primary" || len(operation.MediaInfo) != 0 {
			continue
		}
		rootPath, ok := rootPaths[operation.DestinationRootID]
		if !ok {
			return errors.New("adoption destination root is unavailable")
		}
		root, err := os.OpenRoot(rootPath)
		if err != nil {
			return err
		}
		if err := matchesFingerprint(root, operation.DestinationRelative, operation); err != nil {
			_ = root.Close()
			return err
		}
		evidence, err := probe.Inspect(ctx, filepath.Join(rootPath, operation.DestinationRelative))
		if err != nil {
			_ = root.Close()
			return err
		}
		if err := matchesFingerprint(root, operation.DestinationRelative, operation); err != nil {
			_ = root.Close()
			return err
		}
		_ = root.Close()
		body, err := json.Marshal(evidence)
		if err != nil {
			return err
		}
		if err := store.RecordAdoptionMediaInfo(ctx, operation.ID, body, time.Now().UTC()); err != nil {
			return err
		}
	}
	return nil
}
