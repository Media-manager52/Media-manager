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
	"syscall"
)

// RemoveRegularFile removes only the exact retained real-file fingerprint. A
// missing file is treated as an idempotent completion after an unknown worker
// outcome.
func RemoveRegularFile(destinationRoot, relative string, expectedSize, expectedModTimeNS int64) error {
	if !filepath.IsAbs(destinationRoot) || filepath.Clean(destinationRoot) != destinationRoot || expectedSize < 0 {
		return ErrUnsafePath
	}
	validated, err := ValidateRelative(relative)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(destinationRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := matchesRegularFingerprint(root, validated, expectedSize, expectedModTimeNS); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return ErrCollision
	}
	if err := root.Remove(validated); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func matchesRegularFingerprint(root *os.Root, relative string, expectedSize, expectedModTimeNS int64) error {
	info, err := root.Lstat(relative)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != expectedSize || info.ModTime().UnixNano() != expectedModTimeNS {
		return ErrCollision
	}
	return nil
}

func matchesRegularContent(ctx context.Context, root *os.Root, relative string, expectedSize, expectedModTimeNS int64, expectedSHA256 string) error {
	file, before, err := openRegular(root, relative)
	if err != nil {
		return err
	}
	defer file.Close()
	if before.Size() != expectedSize || before.ModTime().UnixNano() != expectedModTimeNS {
		return ErrCollision
	}
	digest, err := hashReader(ctx, file)
	if err != nil {
		return err
	}
	after, err := file.Stat()
	if err != nil || after.Size() != expectedSize || after.ModTime().UnixNano() != expectedModTimeNS || digest != expectedSHA256 {
		return ErrCollision
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader *contextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

func hashReader(ctx context.Context, reader io.Reader) (string, error) {
	hasher := sha256.New()
	if _, err := io.Copy(hasher, &contextReader{ctx: ctx, reader: reader}); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func syncParent(root *os.Root, relative string) error {
	parent := filepath.Dir(relative)
	if parent == "." {
		parent = "."
	}
	directory, err := root.Open(parent)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func openRegular(root *os.Root, relative string) (*os.File, os.FileInfo, error) {
	before, err := root.Lstat(relative)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 {
		return nil, nil, ErrSourceType
	}
	file, err := root.OpenFile(relative, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = file.Close()
		return nil, nil, ErrCollision
	}
	return file, opened, nil
}
