package stremio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The curated catalogs (Danish films, kids rows and so on) come from a
// snapshot the catalog generator builds from TMDB and MDBList. Media Manager
// builds it itself: at start when a profile has none, then every night. The
// image carries the generator and the default catalog settings, so a new
// installation gets the catalogs without anything set up on the host.
// STREMIO_CATALOG_REFRESH=off leaves the snapshots to an outside job.
//
// A new snapshot replaces the live one only when it looks sane, so a TMDB or
// MDBList outage keeps yesterday's catalogs instead of emptying the addon.
// The addon reloads a replaced snapshot within 30 seconds (watchCatalog).

// catalogDefaults is where the image keeps the generator and the default
// catalog settings (config/catalogs.json, config/catalogs-kids.json).
func catalogDefaults() string {
	return env("CATALOG_DEFAULTS_DIR", "/usr/share/media-manager/stremio")
}

const (
	// catalogRefreshTimeout bounds one generator run; a full main snapshot
	// takes about a quarter of an hour.
	catalogRefreshTimeout = 90 * time.Minute
	// catalogFirstDelay lets the server settle before a first snapshot.
	catalogFirstDelay = time.Minute
	catalogLogLines   = 2000
)

// catalogRefreshAt is the local (Copenhagen) time of a profile's nightly
// refresh: after the 03:30 backup, kids after main.
func catalogRefreshAt(kids bool) string {
	if kids {
		return "04:15"
	}
	return "03:45"
}

// installDefaultCatalogConfig keeps the profile's catalog settings the same
// as the built-in ones (the image's defaults):
//   - none yet: the built-in settings are installed;
//   - equal to a built-in version this project ever shipped (listed in
//     config/builtin-history.sha256), so never changed locally: replaced by
//     the current built-in settings, so every installation follows the
//     catalogs a new version brings, also across skipped versions;
//   - changed locally: left alone; they are the owner's own.
func installDefaultCatalogConfig(cfg config) {
	if cfg.CatalogConfig == "" {
		return
	}
	name := "catalogs.json"
	if cfg.KidsMode {
		name = "catalogs-kids.json"
	}
	builtin, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", name))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logf("catalog config: no built-in settings: %v", err)
		}
		return
	}
	current, err := os.ReadFile(cfg.CatalogConfig)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		current = nil
	case err != nil:
		logf("catalog config: %v", err)
		return
	case bytes.Equal(current, builtin):
		return
	case !builtinVersions(name)[fmt.Sprintf("%x", sha256.Sum256(current))]:
		logf("catalog config: %s was changed here and differs from the built-in settings; keeping it", cfg.CatalogConfig)
		return
	}
	if err := os.MkdirAll(filepath.Dir(cfg.CatalogConfig), 0o700); err != nil {
		logf("catalog config: %v", err)
		return
	}
	if err := writeFileAtomic(cfg.CatalogConfig, builtin, 0o644); err != nil {
		if !replacementCommitted(err) {
			logf("catalog config: %v", err)
			return
		}
		logf("catalog config: %s", err)
	}
	if current == nil {
		logf("catalog config: installed the built-in catalog settings at %s", cfg.CatalogConfig)
	} else {
		logf("catalog config: updated %s to this version's built-in catalog settings", cfg.CatalogConfig)
	}
}

// builtinVersions are the SHA-256 sums of every built-in version of the
// named settings file.
func builtinVersions(name string) map[string]bool {
	versions := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", "builtin-history.sha256"))
	if err != nil {
		return versions
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && !strings.HasPrefix(fields[0], "#") && fields[1] == name {
			versions[strings.ToLower(fields[0])] = true
		}
	}
	return versions
}

// catalogScript is the bundled generator, or "" when Media Manager does not
// build the snapshots (STREMIO_CATALOG_REFRESH=off, or outside the image).
func catalogScript() string {
	if strings.EqualFold(getenv("CATALOG_REFRESH"), "off") {
		return ""
	}
	script := filepath.Join(catalogDefaults(), "gen_catalog_snapshot.py")
	if _, err := os.Stat(script); err != nil {
		return ""
	}
	return script
}

// catalogRetry is how soon a profile without a usable snapshot tries again
// (for example once a TMDB token has been saved on the website).
const catalogRetry = time.Hour
