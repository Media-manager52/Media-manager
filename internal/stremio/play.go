package stremio

import (
	"context"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const fileCacheTTL = time.Minute

var videoTypes = map[string]string{".mkv": "video/x-matroska", ".mp4": "video/mp4", ".m4v": "video/mp4", ".avi": "video/x-msvideo", ".ts": "video/mp2t", ".webm": "video/webm"}

// play streams one verified Media Manager file from the read-only AltMount
// mount. Range requests are handled by http.ServeContent, so players can seek.
func (a *addon) play(w http.ResponseWriter, r *http.Request) {
	file, err := a.currentFile(r.Context(), r.PathValue("file"))
	if err != nil {
		if !isNotFound(err) {
			logf("play: %v", err)
		}
		http.NotFound(w, r)
		return
	}
	if a.cfg.KidsMode {
		if !a.kidsFileAllowed(r.Context(), file) {
			http.NotFound(w, r)
			return
		}
	}
	full, err := containedPath(a.cfg.AltMountRoot, file.SourceRelative)
	if err != nil {
		logf("play %s: %v", file.ID, err)
		http.NotFound(w, r)
		return
	}
	a.sampleSource(r, "/"+strings.TrimPrefix(file.SourceRelative, "/"))
	handle, err := os.Open(full)
	if err != nil {
		logf("play %s: open: %v", file.ID, err)
		http.Error(w, "Filen kan ikke læses lige nu. Prøv igen om lidt.", http.StatusBadGateway)
		return
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(path.Ext(full))
	contentType := videoTypes[ext]
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-transform")
	http.ServeContent(w, r, "", info.ModTime(), handle)
}

// Resolve only the file's actual media identity. Cache that identity briefly,
// but recheck the current kids catalog on every request, including seeks.
func (a *addon) kidsFileAllowed(ctx context.Context, file managedFile) bool {
	key := file.MediaKind + ":" + file.MediaID
	a.filesMu.Lock()
	cached, ok := a.kidsMedia[key]
	a.filesMu.Unlock()
	if !ok || time.Since(cached.at) >= fileCacheTTL {
		detail, err := a.mm.Detail(ctx, file.MediaID)
		if err != nil || detail.Media.ID != file.MediaID || detail.Media.Kind != file.MediaKind {
			return false
		}
		cached = cachedMediaTarget{target: target{Kind: detail.Media.Kind, IMDb: detail.Media.identity("imdb")}, at: time.Now()}
		if cached.target.IMDb == "" {
			return false
		}
		a.filesMu.Lock()
		if a.kidsMedia == nil || len(a.kidsMedia) >= 2048 {
			a.kidsMedia = map[string]cachedMediaTarget{}
		}
		a.kidsMedia[key] = cached
		a.filesMu.Unlock()
	}
	return a.kidsAllowedIn(ctx, cached.target)
}

// servePreparedFromMount serves a prepared Usenet file directly from the
// read-only AltMount mount. AltMount answers a preparation only once the file
// is visible in its filesystem; a short retry covers the mount catching up.
// Small player ranges win substantially from the mount's read-ahead and page
// cache.
func (a *addon) servePreparedFromMount(w http.ResponseWriter, r *http.Request, raw string) bool {
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	a.sampleSource(r, prepared)
	handle, info, full, ok := a.openPrepared(r.Context(), prepared)
	if !ok {
		return false
	}
	defer handle.Close()
	ext := strings.ToLower(path.Ext(full))
	contentType := videoTypes[ext]
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-transform")
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, "", info.ModTime(), handle)
	return true
}

// openPrepared opens a prepared file on the AltMount mount, waiting briefly
// for the mount to show it. The caller closes the handle.
func (a *addon) openPrepared(ctx context.Context, prepared string) (*os.File, os.FileInfo, string, bool) {
	relative := strings.TrimPrefix(prepared, "/")
	if err := checkRelativeAltMountPath(relative); err != nil {
		return nil, nil, "", false
	}
	handle, full, err := openContainedWhenVisible(ctx, a.cfg.AltMountRoot, relative, preparedVisibleWait)
	if err != nil {
		return nil, nil, "", false
	}
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		handle.Close()
		return nil, nil, "", false
	}
	if a.usenet != nil {
		a.usenet.notePreparedSize(prepared, info.Size())
	}
	return handle, info, full, true
}

// preparedReadable reports whether a prepared file is readable on the mount
// without sending any of it.
func (a *addon) preparedReadable(ctx context.Context, raw string) bool {
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	handle, _, _, ok := a.openPrepared(ctx, prepared)
	if ok {
		handle.Close()
	}
	return ok
}

// currentFile returns a managed file only while Media Manager still reports it
// as the current AltMount output, with a short cache because players send many
// range requests in a row.
func (a *addon) currentFile(ctx context.Context, id string) (managedFile, error) {
	a.filesMu.Lock()
	cached, ok := a.files[id]
	a.filesMu.Unlock()
	if ok && time.Since(cached.at) < fileCacheTTL {
		return cached.file, nil
	}
	file, err := a.mm.File(ctx, id)
	if err != nil {
		return managedFile{}, err
	}
	if file.State != "current" || file.Origin != "altmount" {
		return managedFile{}, &apiError{Status: http.StatusNotFound}
	}
	a.filesMu.Lock()
	if len(a.files) > 2048 {
		a.files = map[string]cachedFile{}
	}
	a.files[id] = cachedFile{file: file, at: time.Now()}
	a.filesMu.Unlock()
	return file, nil
}

func checkRelativeAltMountPath(relative string) error {
	if relative == "" || filepath.IsAbs(relative) || strings.ContainsRune(relative, 0) {
		return errors.New("source path is not a relative AltMount path")
	}
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if part == ".." {
			return errors.New("source path leaves the AltMount root")
		}
	}
	return nil
}

// containedPath joins an AltMount-relative path to the mount root and refuses
// anything that would leave it, including through symlinks.
func containedPath(root, relative string) (string, error) {
	if err := checkRelativeAltMountPath(relative); err != nil {
		return "", err
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	full, err := filepath.EvalSymlinks(filepath.Join(rootReal, relative))
	if err != nil {
		return "", err
	}
	if full != rootReal && !strings.HasPrefix(full, rootReal+string(filepath.Separator)) {
		return "", errors.New("source path resolves outside the AltMount root")
	}
	return full, nil
}

// preparedVisibleWait bounds how long a just-prepared file may take to appear
// on the mount before playback reports it as unreadable.
var preparedVisibleWait = 5 * time.Second

func openContainedWhenVisible(ctx context.Context, root, relative string, wait time.Duration) (*os.File, string, error) {
	deadline := time.Now().Add(wait)
	for {
		full, err := containedPath(root, relative)
		if err == nil {
			var handle *os.File
			handle, err = os.Open(full)
			if err == nil {
				return handle, full, nil
			}
		}
		if !errors.Is(err, fs.ErrNotExist) || time.Now().After(deadline) {
			return nil, "", err
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
