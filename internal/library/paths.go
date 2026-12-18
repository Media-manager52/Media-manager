package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrUnsafePath = errors.New("path is not safely contained")
	ErrCollision  = errors.New("destination already exists with different content")
	ErrSourceType = errors.New("source is not a supported media file")
)

type LinkPlan struct {
	SourceRoot            string `json:"source_root"`
	SourceRelative        string `json:"source_relative"`
	DestinationRoot       string `json:"destination_root"`
	DestinationRel        string `json:"destination_relative"`
	PlexVisibleSourceRoot string `json:"plex_visible_source_root"`
	PlexVisibleTarget     string `json:"plex_visible_target"`
}

func ValidateRelative(name string) (string, error) {
	if name == "" || strings.ContainsRune(name, '\x00') || strings.Contains(name, "\\") || strings.Contains(name, "//") || filepath.IsAbs(name) {
		return "", ErrUnsafePath
	}
	for _, character := range name {
		if character < 0x20 || character == 0x7f {
			return "", ErrUnsafePath
		}
	}
	// A Windows drive prefix ("C:", "C:movie.mkv") is never a relative path.
	// A colon anywhere else is an ordinary Linux file-name character: release
	// files such as "Miraculous:.Tales.of.Ladybug….mkv" use one.
	first := strings.SplitN(filepath.ToSlash(name), "/", 2)[0]
	if windowsDrivePrefix(first) || strings.HasPrefix(name, "//") {
		return "", ErrUnsafePath
	}
	clean := filepath.Clean(name)
	if clean != name || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrUnsafePath
	}
	return clean, nil
}

func windowsDrivePrefix(component string) bool {
	if len(component) < 2 || component[1] != ':' {
		return false
	}
	letter := component[0] | 0x20
	return letter >= 'a' && letter <= 'z'
}

func ValidatePlan(plan LinkPlan) (LinkPlan, error) {
	var err error
	plan.SourceRelative, err = ValidateRelative(plan.SourceRelative)
	if err != nil {
		return LinkPlan{}, fmt.Errorf("source path: %w", err)
	}
	plan.DestinationRel, err = ValidateRelative(plan.DestinationRel)
	if err != nil {
		return LinkPlan{}, fmt.Errorf("destination path: %w", err)
	}
	if !filepath.IsAbs(plan.SourceRoot) || !filepath.IsAbs(plan.DestinationRoot) || !filepath.IsAbs(plan.PlexVisibleSourceRoot) {
		return LinkPlan{}, ErrUnsafePath
	}
	if filepath.Clean(plan.SourceRoot) != plan.SourceRoot || filepath.Clean(plan.DestinationRoot) != plan.DestinationRoot || filepath.Clean(plan.PlexVisibleSourceRoot) != plan.PlexVisibleSourceRoot {
		return LinkPlan{}, ErrUnsafePath
	}
	plan.PlexVisibleTarget = filepath.Join(plan.PlexVisibleSourceRoot, plan.SourceRelative)
	return plan, nil
}

func publishSymlink(plan LinkPlan) (bool, error) {
	validated, err := ValidatePlan(plan)
	if err != nil {
		return false, err
	}

	sourceRoot, err := os.OpenRoot(validated.SourceRoot)
	if err != nil {
		return false, fmt.Errorf("open source root: %w", err)
	}
	defer sourceRoot.Close()

	info, err := sourceRoot.Stat(validated.SourceRelative)
	if err != nil {
		return false, fmt.Errorf("stat source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, ErrSourceType
	}

	destinationRoot, err := os.OpenRoot(validated.DestinationRoot)
	if err != nil {
		return false, fmt.Errorf("open destination root: %w", err)
	}
	defer destinationRoot.Close()

	parent := filepath.Dir(validated.DestinationRel)
	if parent != "." {
		if err := destinationRoot.MkdirAll(parent, 0o755); err != nil {
			return false, fmt.Errorf("create destination directories: %w", err)
		}
	}

	if current, err := destinationRoot.Readlink(validated.DestinationRel); err == nil {
		if current == validated.PlexVisibleTarget {
			return false, nil
		}
		return false, ErrCollision
	} else if !errors.Is(err, fs.ErrNotExist) {
		if _, statErr := destinationRoot.Lstat(validated.DestinationRel); statErr == nil {
			return false, ErrCollision
		}
	}

	if err := destinationRoot.Symlink(validated.PlexVisibleTarget, validated.DestinationRel); err != nil {
		if errors.Is(err, fs.ErrExist) {
			if current, readErr := destinationRoot.Readlink(validated.DestinationRel); readErr == nil && current == validated.PlexVisibleTarget {
				return false, nil
			}
			return false, ErrCollision
		}
		return false, fmt.Errorf("create symlink: %w", err)
	}

	actual, err := destinationRoot.Readlink(validated.DestinationRel)
	if err != nil || actual != validated.PlexVisibleTarget {
		if actual == validated.PlexVisibleTarget {
			_ = destinationRoot.Remove(validated.DestinationRel)
		}
		return false, fmt.Errorf("verify symlink: %w", ErrCollision)
	}
	return true, nil
}
