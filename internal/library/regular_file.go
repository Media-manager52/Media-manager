package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// MoveRegularFile moves only a regular file whose size and modification time
// still match the durable review fingerprint. It never follows the file itself
// if it has been replaced by a symlink.
func MoveRegularFile(destinationRoot, fromRelative, toRelative string, expectedSize, expectedModTimeNS int64) error {
	if !filepath.IsAbs(destinationRoot) || filepath.Clean(destinationRoot) != destinationRoot || expectedSize < 0 {
		return ErrUnsafePath
	}
	from, err := ValidateRelative(fromRelative)
	if err != nil {
		return err
	}
	to, err := ValidateRelative(toRelative)
	if err != nil || from == to {
		return ErrUnsafePath
	}
	root, err := os.OpenRoot(destinationRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	fromErr := matchesRegularFingerprint(root, from, expectedSize, expectedModTimeNS)
	if errors.Is(fromErr, fs.ErrNotExist) {
		if err := matchesRegularFingerprint(root, to, expectedSize, expectedModTimeNS); err == nil {
			return nil
		}
		return ErrCollision
	}
	if fromErr != nil {
		return ErrCollision
	}
	if _, err := root.Lstat(to); err == nil {
		return ErrCollision
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if parent := filepath.Dir(to); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	if err := root.Rename(from, to); err != nil {
		return err
	}
	if err := matchesRegularFingerprint(root, to, expectedSize, expectedModTimeNS); err != nil {
		return ErrCollision
	}
	return nil
}

// InspectRegularFile returns a content fingerprint for a contained regular
// file. The open file is checked again after hashing so review cannot silently
// accept a file that changed while it was being inspected.
func InspectRegularFile(ctx context.Context, rootPath, relative string) (int64, int64, string, error) {
	if !filepath.IsAbs(rootPath) || filepath.Clean(rootPath) != rootPath {
		return 0, 0, "", ErrUnsafePath
	}
	validated, err := ValidateRelative(relative)
	if err != nil {
		return 0, 0, "", err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return 0, 0, "", err
	}
	defer root.Close()
	file, before, err := openRegular(root, validated)
	if err != nil {
		return 0, 0, "", err
	}
	defer file.Close()
	digest, err := hashReader(ctx, file)
	if err != nil {
		return 0, 0, "", err
	}
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || before.Size() != after.Size() || before.ModTime() != after.ModTime() {
		return 0, 0, "", ErrCollision
	}
	return after.Size(), after.ModTime().UnixNano(), digest, nil
}
