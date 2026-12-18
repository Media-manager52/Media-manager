package stremio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Options wires the addon into Media Manager.
type Options struct {
	// Transport answers the addon's Media Manager API requests. Inside Media
	// Manager it is the API handler itself, so a request never leaves the
	// process: no socket, no TLS, no second container.
	Transport http.RoundTripper
	// Token authorises those requests: Media Manager's player token, or its
	// owner token when no player token is set.
	Token string
	// Secrets are Media Manager's current provider keys for addon lookups and catalog builds.
	Secrets Secrets
	// ViewerBackend persists personal viewers in PostgreSQL when configured.
	// When nil, the addon falls back to viewers.json in its data folder.
	ViewerBackend ViewerBackend
	// PlaybackBackend persists finished playback history in PostgreSQL when
	// configured; when nil, playback-history.json is used.
	PlaybackBackend PlaybackBackend
	// LimitRefusalBackend records refusals of the per-viewer stream limit.
	LimitRefusalBackend StreamLimitRefusalBackend
	// SupportBackend stores problem reports from Min side.
	SupportBackend SupportBackend
	// WatchlistBackend stores Min liste per person.
	WatchlistBackend WatchlistBackend
	// SharingBackend persists personal-link sharing alerts in PostgreSQL;
	// when nil they are kept in sharing-alerts.json.
	SharingBackend SharingBackend
	// ReleaseBanBackend stores releases the owner banned from Nuvio/Stremio.
	ReleaseBanBackend ReleaseBanBackend
	// ReleaseFailureBackend stores releases that did not start for one title.
	ReleaseFailureBackend ReleaseFailureBackend
	// ReleaseHealthBackend persists Usenet release health in PostgreSQL when
	// configured; when nil, release-health.json is used.
	ReleaseHealthBackend ReleaseHealthBackend
	// LibraryBackend reads active library items directly from PostgreSQL when
	// configured; when nil, GET /api/v1/media is paged over HTTP.
	LibraryBackend LibraryBackend
	// MeasurementInsightsBackend reads measured upload statistics from
	// PostgreSQL when configured; when nil, exploring keeps its name-hint order.
	MeasurementInsightsBackend MeasurementInsightsBackend
	// LanePauseBackend reports which background lanes the owner paused.
	LanePauseBackend LanePauseBackend
}

// Secrets read Media Manager's current provider keys, from its environment
// or the connections saved on the website, so a key saved there is used by
// the next catalog build. A nil func or "" means none.
type Secrets struct {
	TMDBToken  func(context.Context) (string, error)
	MDBListKey func(context.Context) (string, error)
}

// Enabled reports whether the addon should run: STREMIO_ADDON_TOKEN is set,
// or STREMIO_ENABLED=true asks Media Manager to create and keep the token.
func Enabled() bool {
	return strings.TrimSpace(getenv("ADDON_TOKEN")) != "" || getenv("ENABLED") == "true"
}

// Links are the addresses an owner installs the addon with. They carry the
// secret token, so only the owner may see them.
type Links struct {
	Version          string
	ManifestURL      string
	ConfigureURL     string
	KidsManifestURL  string
	KidsConfigureURL string
}

// token returns a profile's token: the setting when it is set, else (with
// STREMIO_ENABLED=true) one Media Manager created on first start and keeps in
// the data folder.
func token(setting, file string) (string, error) {
	if value := strings.TrimSpace(getenv(setting)); value != "" || getenv("ENABLED") != "true" {
		return value, nil
	}
	path := dataPath(file)
	if raw, err := os.ReadFile(path); err == nil {
		if value := strings.TrimSpace(string(raw)); value != "" {
			return value, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read the addon token: %w", err)
	}
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	value := hex.EncodeToString(random)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create the addon data folder: %w", err)
	}
	if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("save the addon token: %w", err)
	}
	return value, nil
}
