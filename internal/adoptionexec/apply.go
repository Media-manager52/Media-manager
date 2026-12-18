package adoptionexec

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

func applyOperations(ctx context.Context, store operationStore, rootPaths map[uuid.UUID]string, operations []postgres.AdoptionOperation) error {
	for index := range operations {
		operation := &operations[index]
		sourcePath, sourceOK := rootPaths[operation.SourceRootID]
		destinationPath, destinationOK := rootPaths[operation.DestinationRootID]
		if !sourceOK || !destinationOK {
			return errors.New("adoption operation root is unavailable")
		}
		sourceRoot, err := os.OpenRoot(sourcePath)
		if err != nil {
			return err
		}
		destinationRoot, err := os.OpenRoot(destinationPath)
		if err != nil {
			_ = sourceRoot.Close()
			return err
		}
		if operation.Kind == "unknown_preserved" || operation.State == "preserved" {
			if err := matchesFingerprint(sourceRoot, operation.SourceRelative, *operation); err != nil {
				_ = sourceRoot.Close()
				_ = destinationRoot.Close()
				return err
			}
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			operation.State = "preserved"
			if err := store.MarkAdoptionOperation(ctx, operation.ID, "preserved", "", time.Now().UTC()); err != nil {
				return err
			}
			continue
		}
		if operation.State == "verified" {
			if err := matchesFingerprint(destinationRoot, operation.DestinationRelative, *operation); err != nil {
				_ = sourceRoot.Close()
				_ = destinationRoot.Close()
				return err
			}
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			continue
		}
		sourceErr := matchesFingerprint(sourceRoot, operation.SourceRelative, *operation)
		destinationErr := matchesFingerprint(destinationRoot, operation.DestinationRelative, *operation)
		if operation.TransferMode == "preserve" {
			if sourceErr != nil {
				_ = sourceRoot.Close()
				_ = destinationRoot.Close()
				return sourceErr
			}
		} else if operation.TransferMode == "copy_remove" {
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			if err := library.TransferRegularFile(ctx, sourcePath, operation.SourceRelative, destinationPath, operation.DestinationRelative, transferTemporary(*operation), operation.SourceSize, operation.SourceModTimeNS, operation.SourceSHA256); err != nil {
				return err
			}
		} else if operation.TransferMode == "rename" && sourceErr == nil && errors.Is(destinationErr, fs.ErrNotExist) {
			if parent := filepath.Dir(operation.DestinationRelative); parent != "." {
				if err := destinationRoot.MkdirAll(parent, 0o755); err != nil {
					_ = sourceRoot.Close()
					_ = destinationRoot.Close()
					return err
				}
			}
			if err := sourceRoot.Rename(operation.SourceRelative, operation.DestinationRelative); err != nil {
				_ = sourceRoot.Close()
				_ = destinationRoot.Close()
				return err
			}
		} else if operation.TransferMode == "rename" && errors.Is(sourceErr, fs.ErrNotExist) && destinationErr == nil {
			// A previous worker moved the file before its journal state committed.
		} else {
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			return errors.New("adoption source or destination changed after review")
		}
		_ = sourceRoot.Close()
		_ = destinationRoot.Close()
		operation.State = "applied"
		if err := store.MarkAdoptionOperation(ctx, operation.ID, "applied", "", time.Now().UTC()); err != nil {
			return err
		}
		verificationRoot, err := os.OpenRoot(destinationPath)
		if err != nil {
			return err
		}
		if err := matchesFingerprint(verificationRoot, operation.DestinationRelative, *operation); err != nil {
			_ = verificationRoot.Close()
			return err
		}
		_ = verificationRoot.Close()
		operation.State = "verified"
		if err := store.MarkAdoptionOperation(ctx, operation.ID, "verified", "", time.Now().UTC()); err != nil {
			return err
		}
	}
	return nil
}
