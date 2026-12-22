package stremio

import (
	"net/url"
	"path"
	"strings"
	"unicode"
)

// A prepared Usenet stream is stored as the file's path on the read-only
// AltMount mount ("/nuvio/Release/file.mkv"). Media Manager prepares the
// release with AltMount and returns only that path, so this addon holds no
// AltMount key and never sees AltMount's download key.
//
// State written before preparation moved into Media Manager stored AltMount's
// stream URL (/api/files/stream?path=...&download_key=...). preparedPath
// accepts that form too, uses only its path and ignores the download key;
// loading old state rewrites it without the key.
func preparedPath(raw string) (string, bool) {
	value := raw
	if !strings.HasPrefix(raw, "/") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.User != nil || parsed.Path != "/api/files/stream" {
			return "", false
		}
		value = parsed.Query().Get("path")
		if !strings.HasPrefix(value, "/") {
			value = "/" + value
		}
	}
	if value == "/" || path.Clean(value) != value || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", false
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." {
			return "", false
		}
	}
	return value, true
}

// validPreparedSyntax reports whether raw is a syntactically safe AltMount
// path without requiring the file to be visible on the FUSE mount yet.
func (u *usenetService) validPreparedSyntax(raw string) bool {
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	return checkRelativeAltMountPath(strings.TrimPrefix(prepared, "/")) == nil
}

// offeredPrepared reports whether t can start at once from this prepared
// upload: its file is there, and the release is neither banned nor marked as
// failing for the title. The source list hides those too.
func (u *usenetService) offeredPrepared(t target, release, raw string) bool {
	return !releaseBannedFor(t, release) && !releaseFailedFor(t, release) && u.validPrepared(raw)
}

// validPrepared reports whether raw names a file inside the AltMount mount.
func (u *usenetService) validPrepared(raw string) bool {
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	_, err := containedPath(u.a.cfg.AltMountRoot, strings.TrimPrefix(prepared, "/"))
	return err == nil
}
