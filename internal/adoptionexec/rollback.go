package adoptionexec

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

func rollbackOperations(ctx context.Context, store operationStore, rootPaths map[uuid.UUID]string, operations []postgres.AdoptionOperation) error {
	var failures []error
	for index := len(operations) - 1; index >= 0; index-- {
		operation := operations[index]
		if operation.TransferMode == "preserve" || !slices.Contains([]string{"planned", "applied", "verified"}, operation.State) {
			continue
		}
		sourcePath, sourceOK := rootPaths[operation.SourceRootID]
		destinationPath, destinationOK := rootPaths[operation.DestinationRootID]
		if !sourceOK || !destinationOK {
			failures = append(failures, errors.New("rollback root is unavailable"))
			continue
		}
		if operation.TransferMode == "copy_remove" {
			if err := library.TransferRegularFile(ctx, destinationPath, operation.DestinationRelative, sourcePath, operation.SourceRelative, rollbackTemporary(operation), operation.SourceSize, operation.SourceModTimeNS, operation.SourceSHA256); err != nil {
				_ = store.MarkAdoptionOperation(ctx, operation.ID, "failed", "rollback transfer failed", time.Now().UTC())
				failures = append(failures, err)
				continue
			}
			if err := store.MarkAdoptionOperation(ctx, operation.ID, "rolled_back", "", time.Now().UTC()); err != nil {
				failures = append(failures, err)
			}
			continue
		}
		sourceRoot, err := os.OpenRoot(sourcePath)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		destinationRoot, err := os.OpenRoot(destinationPath)
		if err != nil {
			_ = sourceRoot.Close()
			failures = append(failures, err)
			continue
		}
		destinationErr := matchesFingerprint(destinationRoot, operation.DestinationRelative, operation)
		sourceFingerprintErr := matchesFingerprint(sourceRoot, operation.SourceRelative, operation)
		if sourceFingerprintErr == nil && errors.Is(destinationErr, fs.ErrNotExist) {
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			if operation.State != "planned" {
				_ = store.MarkAdoptionOperation(ctx, operation.ID, "rolled_back", "", time.Now().UTC())
			}
			continue
		}
		if destinationErr != nil || !errors.Is(sourceFingerprintErr, fs.ErrNotExist) {
			_ = sourceRoot.Close()
			_ = destinationRoot.Close()
			_ = store.MarkAdoptionOperation(ctx, operation.ID, "failed", "rollback precondition failed", time.Now().UTC())
			failures = append(failures, errors.New("rollback precondition failed"))
			continue
		}
		_ = sourceRoot.Close()
		_ = destinationRoot.Close()
		root, openErr := os.OpenRoot(sourcePath)
		if openErr != nil {
			err = openErr
		} else {
			if parent := filepath.Dir(operation.SourceRelative); parent != "." {
				err = root.MkdirAll(parent, 0o755)
			}
			if err == nil {
				err = root.Rename(operation.DestinationRelative, operation.SourceRelative)
			}
			_ = root.Close()
		}
		if err != nil {
			_ = store.MarkAdoptionOperation(ctx, operation.ID, "failed", "rollback transfer failed", time.Now().UTC())
			failures = append(failures, err)
			continue
		}
		if err := store.MarkAdoptionOperation(ctx, operation.ID, "rolled_back", "", time.Now().UTC()); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func transferTemporary(operation postgres.AdoptionOperation) string {
	return filepath.Join(filepath.Dir(operation.DestinationRelative), "."+filepath.Base(operation.DestinationRelative)+".media-manager-"+operation.ID.String()+".partial")
}

func rollbackTemporary(operation postgres.AdoptionOperation) string {
	return filepath.Join(filepath.Dir(operation.SourceRelative), "."+filepath.Base(operation.SourceRelative)+".media-manager-"+operation.ID.String()+".rollback-partial")
}

func matchesFingerprint(root *os.Root, path string, operation postgres.AdoptionOperation) error {
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != operation.SourceSize || info.ModTime().UnixNano() != operation.SourceModTimeNS {
		return errors.New("adoption file fingerprint changed")
	}
	return nil
}

func plexGUIDs(item catalog.MediaItem) []string {
	result := []string{}
	for _, identity := range item.Identities {
		namespace, value := strings.ToLower(strings.TrimSpace(identity.Namespace)), strings.TrimSpace(identity.Value)
		if identity.State == catalog.IdentityVerified && value != "" && slices.Contains([]string{"tmdb", "tvdb", "imdb"}, namespace) {
			result = append(result, namespace+"://"+value)
		}
	}
	return result
}
