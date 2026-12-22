package stremio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// lockFile takes an exclusive flock on path, waiting up to wait (polling, so
// ctx ends the wait); ok is false when another holder kept it.
func lockFile(ctx context.Context, path string, wait time.Duration) (unlock func(), ok bool, err error) {
	// Read-only is enough for flock, so a lock file another user created
	// (the host job) still works.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o666)
	if err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			file.Close()
			return nil, false, err
		}
		if !time.Now().Before(deadline) || !sleepContext(ctx, 5*time.Second) {
			file.Close()
			return nil, false, ctx.Err()
		}
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, true, nil
}

// catalogPython is the interpreter for the generator: the image's, never one
// found through the server's PATH.
func catalogPython() string {
	if path := env("CATALOG_PYTHON", ""); path != "" {
		return path
	}
	return "/usr/bin/python3"
}

// trimLog keeps the last lines of a log file.
func trimLog(path string, lines int) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	parts := bytes.Split(raw, []byte("\n"))
	if len(parts) <= lines+1 {
		return
	}
	kept := bytes.Join(parts[len(parts)-lines-1:], []byte("\n"))
	_ = writeFileAtomic(path, kept, 0o644)
}

type committedWriteError struct{ err error }

func (e *committedWriteError) Error() string {
	return "file replaced, directory sync failed: " + e.err.Error()
}
func (e *committedWriteError) Unwrap() error { return e.err }

func replacementCommitted(err error) bool {
	var committed *committedWriteError
	return errors.As(err, &committed)
}

func writeFileAtomic(path string, raw []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, bytes.NewReader(raw)); err != nil {
		tmp.Close()
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return &committedWriteError{err}
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return &committedWriteError{err}
	}
	return nil
}

// catalogTMDBToken is the TMDB token the catalogs are built with, or "". The
// addon's own STREMIO_TMDB_ACCESS_TOKEN wins, as everywhere in the addon; then
// Media Manager's current token (environment or website).
func (a *addon) catalogTMDBToken(ctx context.Context, secrets Secrets) string {
	token := strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN"))
	if path := strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN_FILE")); token == "" && path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			token = strings.TrimSpace(string(raw))
		}
	}
	if token == "" && secrets.TMDBToken != nil {
		if value, err := secrets.TMDBToken(ctx); err == nil {
			token = strings.TrimSpace(value)
		}
	}
	if token == "" {
		token = strings.TrimSpace(a.cfg.TMDBToken)
	}
	return token
}

// catalogMDBListKey is the addon's STREMIO_MDBLIST_API_KEY, else the MDBList
// connection saved on the website, or "".
func catalogMDBListKey(ctx context.Context, secrets Secrets) string {
	mdblistKey := mediaManagerSecret("STREMIO_MDBLIST_API_KEY")
	if mdblistKey == "" && secrets.MDBListKey != nil {
		if value, err := secrets.MDBListKey(ctx); err == nil {
			mdblistKey = strings.TrimSpace(value)
		}
	}
	return mdblistKey
}
