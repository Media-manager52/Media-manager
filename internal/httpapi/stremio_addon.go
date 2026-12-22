package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

// StremioAddon describes the built-in Stremio/Nuvio addon for the owner. The
// URLs carry the addon's secret token, so only the owner route returns them.
// Media Manager fills it in after the addon has started, before the API
// serves requests.
type StremioAddon struct {
	Enabled            bool   `json:"enabled"`
	SharedLinksEnabled bool   `json:"shared_links_enabled"`
	Version            string `json:"version,omitempty"`
	ManifestURL        string `json:"manifest_url,omitempty"`
	ConfigureURL       string `json:"configure_url,omitempty"`
	KidsManifestURL    string `json:"kids_manifest_url,omitempty"`
	KidsConfigureURL   string `json:"kids_configure_url,omitempty"`
	// Error says why the addon did not start although it was asked to.
	Error string `json:"error,omitempty"`
}

func (server *Server) stremioAddonSnapshot() StremioAddon {
	addon := StremioAddon{SharedLinksEnabled: true}
	if server.config.StremioAddon != nil {
		addon = *server.config.StremioAddon
		addon.SharedLinksEnabled = true
	}
	if server.stremio != nil {
		addon.SharedLinksEnabled = server.stremio.SharedLinksEnabled()
	}
	return addon
}

func (server *Server) stremioAddon(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: server.stremioAddonSnapshot()})
}

// StremioControl is the running addon's playback and viewer list.
type StremioControl interface {
	CatalogRow(profile, id string) (stremio.CatalogRowView, bool)
	CatalogProfiles(context.Context, bool) ([]stremio.CatalogProfile, error)
	StartCatalog(string, func() error) error
	CatalogsMissTMDB(context.Context) bool
	TMDBChanged()
	CatalogConfig(profile string) (stremio.CatalogConfig, error)
	BuiltinCatalogConfig(profile string) ([]byte, error)
	CheckCatalogConfig(profile string, raw []byte) (stremio.CatalogLint, error)
	LintCatalogConfig(profile string, raw []byte) (stremio.CatalogLintReport, error)
	PreviewCatalogRow(profile string, raw []byte, rowID string) (stremio.CatalogRowPreview, bool, error)
	SaveCatalogConfig(profile string, raw []byte, audit func(previous []byte) error) (stremio.CatalogLint, error)
	Playback(liveOnly bool) (live, history []stremio.PlaybackSession)
	Played() bool
	SharingAlerts() []stremio.ViewerSharingAlert
	PlaybackShield() stremio.PlaybackShieldStatus
	PersistQueues() []stremio.PersistQueueStats
	TerminatePlayback(sessionID string) (found bool, cancelled int)
	ClearSharedPlaybackHistory(context.Context) (int, error)
	Viewers() []stremio.ViewerLink
	AddViewer(name, profile string, expiresAt *time.Time) (stremio.ViewerLink, error)
	Readiness() []stremio.StreamingReadiness
	RetryPremeasure(context.Context, stremio.PremeasureRetryInput) (stremio.PremeasureRetryResult, error)
	PremeasureTonight(context.Context) (stremio.PremeasureTonightResult, error)
	LiveSettings() stremio.LiveSettings
	ApplyLiveSettings(stremio.LiveSettings) error
	ReleaseBans(ctx context.Context) ([]stremio.ReleaseBan, error)
	BanRelease(ctx context.Context, release, reason string) (stremio.ReleaseBan, error)
	UnbanRelease(ctx context.Context, key string) error
	ClearReleaseFailure(ctx context.Context, scopeKey, releaseKey string) error
	RotateViewer(name string) (stremio.ViewerLink, error)
	NuvioSync() stremio.NuvioSyncStatus
	RequestNuvioSync(mode string) (stremio.NuvioSyncOrder, error)
	Collections(ctx context.Context, profile string) ([]stremio.CollectionView, error)
	TileArt(profile, tile, kind string) (file string, err error)
	SetTileArt(ctx context.Context, profile, tile, kind string, picture []byte) error
	SetTileHero(ctx context.Context, profile, tile, hero string) error
	RemoveTileArt(ctx context.Context, profile, tile, kind string) error
	UpdateViewer(name string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (stremio.ViewerLink, error)
	RemoveViewer(name string) error
	SharedLinksEnabled() bool
	SetSharedLinksEnabled(enabled bool) error
}

// SetStremio connects the running addon; call it before serving requests.
func (server *Server) SetStremio(control StremioControl) {
	server.stremio = control
}

type playbackView struct {
	Live          []stremio.PlaybackSession     `json:"live"`
	History       []stremio.PlaybackSession     `json:"history"`
	Shield        *stremio.PlaybackShieldStatus `json:"shield,omitempty"`
	SharingAlerts []stremio.ViewerSharingAlert  `json:"sharing_alerts"`
}

type stremioViewerInput struct {
	Name    string `json:"name"`
	Profile string `json:"profile"`
	// ExpiresInHours makes a guest pass that stops working after this many
	// hours (1-8760). Absent or 0: the address works until removed.
	ExpiresInHours int `json:"expires_in_hours,omitempty"`
}

// maxGuestPassHours is the longest guest pass: one year.
const maxGuestPassHours = 8760

// guestPassEnd turns hours into an end time; 0 means no end (zero time).
func guestPassEnd(hours int, now time.Time) (time.Time, bool) {
	if hours < 0 || hours > maxGuestPassHours {
		return time.Time{}, false
	}
	if hours == 0 {
		return time.Time{}, true
	}
	return now.Add(time.Duration(hours) * time.Hour).UTC().Truncate(time.Second), true
}

func (server *Server) requireStremio(writer http.ResponseWriter) bool {
	if server.stremio == nil {
		writeErrorHint(writer, http.StatusConflict, "stremio_off", "the Stremio and Nuvio addon is not running", "Turn it on under Indstillinger → Stremio og Nuvio.")
		return false
	}
	return true
}
