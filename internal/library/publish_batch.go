package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// PreflightBatch validates every source and collision before any link is
// created. This prevents a late season-pack collision from publishing earlier
// episodes.
func PreflightBatch(plans []LinkPlan) ([]LinkPlan, error) {
	validated := make([]LinkPlan, 0, len(plans))
	destinations := make(map[string]string, len(plans))
	for _, plan := range plans {
		current, err := ValidatePlan(plan)
		if err != nil {
			return nil, err
		}
		key := current.DestinationRoot + "\x00" + current.DestinationRel
		if previous, exists := destinations[key]; exists && previous != current.PlexVisibleTarget {
			return nil, ErrCollision
		}
		destinations[key] = current.PlexVisibleTarget
		sourceRoot, err := os.OpenRoot(current.SourceRoot)
		if err != nil {
			return nil, fmt.Errorf("open source root: %w", err)
		}
		info, statErr := sourceRoot.Stat(current.SourceRelative)
		_ = sourceRoot.Close()
		if statErr != nil {
			return nil, fmt.Errorf("stat source: %w", statErr)
		}
		if !info.Mode().IsRegular() {
			return nil, ErrSourceType
		}
		destinationRoot, err := os.OpenRoot(current.DestinationRoot)
		if err != nil {
			return nil, fmt.Errorf("open destination root: %w", err)
		}
		existing, readErr := destinationRoot.Readlink(current.DestinationRel)
		if readErr == nil && existing != current.PlexVisibleTarget {
			_ = destinationRoot.Close()
			return nil, ErrCollision
		}
		if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
			if _, lstatErr := destinationRoot.Lstat(current.DestinationRel); lstatErr == nil {
				_ = destinationRoot.Close()
				return nil, ErrCollision
			}
		}
		_ = destinationRoot.Close()
		validated = append(validated, current)
	}
	return validated, nil
}

// PublishBatch rolls back only links proven to have been created by this call.
// Durable operation journaling still records and reconciles every step.
func PublishBatch(plans []LinkPlan) error {
	validated, err := PreflightBatch(plans)
	if err != nil {
		return err
	}
	type createdLink struct{ root, relative, target string }
	created := make([]createdLink, 0, len(validated))
	for _, plan := range validated {
		wasCreated, publishErr := publishSymlink(plan)
		if publishErr != nil {
			for index := len(created) - 1; index >= 0; index-- {
				root, openErr := os.OpenRoot(created[index].root)
				if openErr != nil {
					continue
				}
				if target, readErr := root.Readlink(created[index].relative); readErr == nil && target == created[index].target {
					_ = root.Remove(created[index].relative)
				}
				_ = root.Close()
			}
			return publishErr
		}
		if wasCreated {
			created = append(created, createdLink{root: plan.DestinationRoot, relative: plan.DestinationRel, target: plan.PlexVisibleTarget})
		}
	}
	return nil
}
