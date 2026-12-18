package adoptionexec

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"uuid"

	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

func buildOperations(ctx context.Context, current postgres.AdoptionExecutionContext, rootPaths map[uuid.UUID]string) ([]postgres.AdoptionOperation, error) {
	sourceRootPath, ok := rootPaths[current.Batch.DefaultRootID]
	if !ok {
		return nil, errors.New("adoption source root is unavailable")
	}
	sourcePrefix, err := filepath.Rel(sourceRootPath, filepath.Clean(current.Batch.SourceRoot))
	if err != nil || sourcePrefix == ".." || strings.HasPrefix(sourcePrefix, ".."+string(filepath.Separator)) {
		return nil, errors.New("adoption source is outside its configured root")
	}
	operations := []postgres.AdoptionOperation{}
	destinations := map[string]bool{}
	sources := map[string]bool{}
	ordinal := 0
	for _, entry := range current.Items {
		if _, ok := rootPaths[entry.Root.ID]; !ok {
			return nil, errors.New("adoption destination root is unavailable")
		}
		original, err := library.ValidateRelative(filepath.Join(sourcePrefix, filepath.FromSlash(entry.Item.OriginalRelative)))
		if err != nil {
			return nil, err
		}
		proposed, err := library.ValidateRelative(filepath.FromSlash(entry.Item.ProposedRelative))
		if err != nil {
			return nil, err
		}
		destinationKey := entry.Root.ID.String() + "\x00" + proposed
		sourceKey := current.Batch.DefaultRootID.String() + "\x00" + original
		if destinations[destinationKey] || sources[sourceKey] {
			return nil, errors.New("adoption source or destination is duplicated")
		}
		destinations[destinationKey] = true
		sources[sourceKey] = true
		ordinal++
		operation, err := inspectedOperation(ctx, sourceRootPath, current.Batch.ID, entry.Item.ID, ordinal, "primary", current.Batch.DefaultRootID, entry.Root.ID, original, proposed)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
		var recognized, unknown []string
		if err := json.Unmarshal(entry.Item.RecognizedCompanions, &recognized); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(entry.Item.UnknownCompanions, &unknown); err != nil {
			return nil, err
		}
		oldBase := strings.TrimSuffix(filepath.Base(original), filepath.Ext(original))
		newBase := strings.TrimSuffix(filepath.Base(proposed), filepath.Ext(proposed))
		for _, companion := range recognized {
			source, err := library.ValidateRelative(filepath.Join(sourcePrefix, filepath.FromSlash(companion)))
			if err != nil {
				return nil, err
			}
			name := filepath.Base(source)
			if !strings.HasPrefix(name, oldBase+".") {
				return nil, errors.New("recognized companion no longer matches its primary file")
			}
			destination, err := library.ValidateRelative(filepath.Join(filepath.Dir(proposed), newBase+strings.TrimPrefix(name, oldBase)))
			destinationKey := entry.Root.ID.String() + "\x00" + destination
			sourceKey := current.Batch.DefaultRootID.String() + "\x00" + source
			if err != nil || destinations[destinationKey] || sources[sourceKey] {
				return nil, errors.New("recognized companion destination is invalid")
			}
			destinations[destinationKey] = true
			sources[sourceKey] = true
			ordinal++
			operation, err := inspectedOperation(ctx, sourceRootPath, current.Batch.ID, entry.Item.ID, ordinal, "recognized_companion", current.Batch.DefaultRootID, entry.Root.ID, source, destination)
			if err != nil {
				return nil, err
			}
			operations = append(operations, operation)
		}
		for _, companion := range unknown {
			source, err := library.ValidateRelative(filepath.Join(sourcePrefix, filepath.FromSlash(companion)))
			if err != nil {
				return nil, err
			}
			sourceKey := current.Batch.DefaultRootID.String() + "\x00" + source
			if sources[sourceKey] {
				return nil, errors.New("adoption source is duplicated")
			}
			sources[sourceKey] = true
			ordinal++
			operation, err := inspectedOperation(ctx, sourceRootPath, current.Batch.ID, entry.Item.ID, ordinal, "unknown_preserved", current.Batch.DefaultRootID, current.Batch.DefaultRootID, source, source)
			if err != nil {
				return nil, err
			}
			operations = append(operations, operation)
		}
	}
	if len(operations) > 500 {
		return nil, errors.New("adoption operation plan exceeds 500 paths")
	}
	for _, operation := range operations {
		if operation.TransferMode == "preserve" {
			continue
		}
		destinationRoot, err := os.OpenRoot(rootPaths[operation.DestinationRootID])
		if err != nil {
			return nil, err
		}
		_, statErr := destinationRoot.Lstat(operation.DestinationRelative)
		_ = destinationRoot.Close()
		if statErr == nil {
			return nil, errors.New("adoption destination already exists")
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return nil, errors.New("adoption destination cannot be inspected safely")
		}
	}
	return operations, nil
}

func executionRoots(current postgres.AdoptionExecutionContext) (map[uuid.UUID]string, error) {
	if len(current.Items) == 0 {
		return nil, errors.New("adoption execution has no items")
	}
	if current.SourceRoot.ID != current.Batch.DefaultRootID {
		return nil, errors.New("adoption source root changed")
	}
	result := map[uuid.UUID]string{}
	add := func(root postgres.LibraryRoot) error {
		rootPath := filepath.Clean(root.DestinationRoot)
		if root.ID == (uuid.UUID{}) || !filepath.IsAbs(rootPath) || rootPath != root.DestinationRoot {
			return errors.New("adoption root is not absolute and clean")
		}
		if existing, ok := result[root.ID]; ok && existing != rootPath {
			return errors.New("adoption root changed during execution")
		}
		result[root.ID] = rootPath
		return nil
	}
	if err := add(current.SourceRoot); err != nil {
		return nil, err
	}
	for _, item := range current.Items {
		if err := add(item.Root); err != nil {
			return nil, err
		}
	}
	return result, nil
}
