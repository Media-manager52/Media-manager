package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// TransferRegularFile copies a fingerprinted regular file between contained
// roots, atomically publishes the destination, verifies its content, and only
// then removes the source. Retrying safely reconciles crashes before or after
// the destination rename or source removal. The temporary name must be unique
// to the durable journal operation that owns it.
func TransferRegularFile(ctx context.Context, sourceRootPath, sourceRelative, destinationRootPath, destinationRelative, temporaryRelative string, expectedSize, expectedModTimeNS int64, expectedSHA256 string) error {
	if !filepath.IsAbs(sourceRootPath) || filepath.Clean(sourceRootPath) != sourceRootPath || !filepath.IsAbs(destinationRootPath) || filepath.Clean(destinationRootPath) != destinationRootPath || expectedSize < 0 || len(expectedSHA256) != sha256.Size*2 {
		return ErrUnsafePath
	}
	if _, err := hex.DecodeString(expectedSHA256); err != nil {
		return ErrUnsafePath
	}
	sourceRelative, err := ValidateRelative(sourceRelative)
	if err != nil {
		return err
	}
	destinationRelative, err = ValidateRelative(destinationRelative)
	if err != nil {
		return err
	}
	temporaryRelative, err = ValidateRelative(temporaryRelative)
	if err != nil || temporaryRelative == destinationRelative {
		return ErrUnsafePath
	}
	sourceRoot, err := os.OpenRoot(sourceRootPath)
	if err != nil {
		return err
	}
	defer sourceRoot.Close()
	destinationRoot, err := os.OpenRoot(destinationRootPath)
	if err != nil {
		return err
	}
	defer destinationRoot.Close()

	sourceErr := matchesRegularFingerprint(sourceRoot, sourceRelative, expectedSize, expectedModTimeNS)
	destinationErr := matchesRegularFingerprint(destinationRoot, destinationRelative, expectedSize, expectedModTimeNS)
	if errors.Is(sourceErr, fs.ErrNotExist) && destinationErr == nil {
		if err := matchesRegularContent(ctx, destinationRoot, destinationRelative, expectedSize, expectedModTimeNS, expectedSHA256); err != nil {
			return ErrCollision
		}
		return nil
	}
	if sourceErr != nil {
		return ErrCollision
	}
	if destinationErr == nil {
		if err := matchesRegularContent(ctx, sourceRoot, sourceRelative, expectedSize, expectedModTimeNS, expectedSHA256); err != nil {
			return ErrCollision
		}
		if err := matchesRegularContent(ctx, destinationRoot, destinationRelative, expectedSize, expectedModTimeNS, expectedSHA256); err != nil {
			return ErrCollision
		}
		if err := sourceRoot.Remove(sourceRelative); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return syncParent(sourceRoot, sourceRelative)
	}
	if !errors.Is(destinationErr, fs.ErrNotExist) {
		return ErrCollision
	}

	parent := filepath.Dir(destinationRelative)
	if parent != "." {
		if err := destinationRoot.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	if filepath.Dir(temporaryRelative) != parent {
		return ErrUnsafePath
	}
	if info, err := destinationRoot.Lstat(temporaryRelative); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return ErrCollision
		}
		if err := destinationRoot.Remove(temporaryRelative); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	source, before, err := openRegular(sourceRoot, sourceRelative)
	if err != nil {
		return err
	}
	defer source.Close()
	if before.Size() != expectedSize || before.ModTime().UnixNano() != expectedModTimeNS {
		return ErrCollision
	}
	temporary, err := destinationRoot.OpenFile(temporaryRelative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, before.Mode().Perm())
	if err != nil {
		return err
	}
	copyOK := false
	defer func() {
		_ = temporary.Close()
		if !copyOK {
			_ = destinationRoot.Remove(temporaryRelative)
		}
	}()
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(temporary, hasher), &contextReader{ctx: ctx, reader: source}); err != nil {
		return err
	}
	if hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		return ErrCollision
	}
	after, err := source.Stat()
	if err != nil || after.Size() != expectedSize || after.ModTime().UnixNano() != expectedModTimeNS {
		return ErrCollision
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	modTime := time.Unix(0, expectedModTimeNS)
	if err := destinationRoot.Chtimes(temporaryRelative, modTime, modTime); err != nil {
		return err
	}
	if err := matchesRegularContent(ctx, destinationRoot, temporaryRelative, expectedSize, expectedModTimeNS, expectedSHA256); err != nil {
		return ErrCollision
	}
	if err := destinationRoot.Rename(temporaryRelative, destinationRelative); err != nil {
		return err
	}
	copyOK = true
	if err := syncParent(destinationRoot, destinationRelative); err != nil {
		return err
	}
	if err := matchesRegularFingerprint(destinationRoot, destinationRelative, expectedSize, expectedModTimeNS); err != nil {
		return ErrCollision
	}
	if err := sourceRoot.Remove(sourceRelative); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return syncParent(sourceRoot, sourceRelative)
}
