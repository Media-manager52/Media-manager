package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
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
	CatalogConfig(profile string) (stremio.CatalogConfig, error)
	BuiltinCatalogConfig(profile string) ([]byte, error)
	CheckCatalogConfig(profile string, raw []byte) (stremio.CatalogLint, error)
	LintCatalogConfig(profile string, raw []byte) (stremio.CatalogLintReport, error)
	PreviewCatalogRow(profile string, raw []byte, rowID string) (stremio.CatalogRowPreview, bool, error)
	SaveCatalogConfig(profile string, raw []byte, audit func(previous []byte) error) (stremio.CatalogLint, error)
	Playback(liveOnly bool) (live, history []stremio.PlaybackSession)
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

func (server *Server) stremioPlayback(writer http.ResponseWriter, request *http.Request) {
	if server.stremio == nil {
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: playbackView{Live: []stremio.PlaybackSession{}, History: []stremio.PlaybackSession{}, SharingAlerts: []stremio.ViewerSharingAlert{}}})
		return
	}
	days := 30
	if value, err := strconv.Atoi(request.URL.Query().Get("days")); err == nil && value > 0 && value <= 90 {
		days = value
	}
	liveOnly := request.URL.Query().Get("live_only") == "true"
	live, history := server.stremio.Playback(liveOnly)
	if liveOnly {
		history = nil
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	recent := []stremio.PlaybackSession{}
	for _, session := range history {
		if session.StartedAt.After(since) && len(recent) < 1000 {
			recent = append(recent, session)
		}
	}
	if live == nil {
		live = []stremio.PlaybackSession{}
	}
	sharing := server.stremio.SharingAlerts()
	if sharing == nil {
		sharing = []stremio.ViewerSharingAlert{}
	}
	view := playbackView{Live: live, History: recent, SharingAlerts: sharing}
	if !liveOnly {
		shield := server.stremio.PlaybackShield()
		view.Shield = &shield
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: view})
}

type terminatePlaybackInput struct {
	SessionID string `json:"session_id"`
}

type terminatePlaybackResult struct {
	Terminated        bool `json:"terminated"`
	CancelledRequests int  `json:"cancelled_requests"`
}

func (server *Server) terminateStremioPlayback(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input terminatePlaybackInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || input.SessionID == "" {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must specify session_id")
		return
	}
	found, cancelled := server.stremio.TerminatePlayback(input.SessionID)
	if !found {
		writeError(writer, http.StatusNotFound, "not_found", "no active playback session with that id")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: terminatePlaybackResult{Terminated: true, CancelledRequests: cancelled}})
}

func (server *Server) listStremioViewers(writer http.ResponseWriter, _ *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	viewers := server.stremio.Viewers()
	if viewers == nil {
		viewers = []stremio.ViewerLink{}
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewers})
}

func (server *Server) createStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioViewerInput
	if err := decodeJSON(request, &input, 4<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be one viewer")
		return
	}
	end, ok := guestPassEnd(input.ExpiresInHours, time.Now())
	if !ok {
		writeError(writer, http.StatusBadRequest, "invalid_expiry", "expires_in_hours must be between 0 (no end) and 8760")
		return
	}
	var expiresAt *time.Time
	if !end.IsZero() {
		expiresAt = &end
	}
	viewer, err := server.stremio.AddViewer(input.Name, input.Profile, expiresAt)
	switch {
	case errors.Is(err, stremio.ErrViewerExists):
		writeError(writer, http.StatusConflict, "viewer_exists", "a viewer with that name already exists")
	case errors.Is(err, stremio.ErrViewerInvalid):
		writeError(writer, http.StatusBadRequest, "invalid_viewer", "a viewer needs a name of 1-40 characters and a profile the addon has (main, or teen/kids when the kids profile is on)")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be saved")
	default:
		writeJSON(writer, http.StatusCreated, dataEnvelope{Data: viewer})
	}
}

func (server *Server) deleteStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	err := server.stremio.RemoveViewer(request.PathValue("name"))
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be removed")
	default:
		writer.WriteHeader(http.StatusNoContent)
	}
}

type stremioViewerRename struct {
	// Name renames the person; absent keeps the name.
	Name *string `json:"name,omitempty"`
	// DolbyVision is whether the person's TV shows Dolby Vision: "yes",
	// "no" or "" (not known); absent keeps the choice.
	DolbyVision *string `json:"dolby_vision,omitempty"`
	// Device sets playback preference. An empty string restores automatic ordering.
	Device *string `json:"device,omitempty"`
	// Language is the person's language preference: "danish_audio",
	// "danish_subtitles" or "" (no requirement); absent keeps the choice.
	Language *string `json:"language,omitempty"`
	// MaxConcurrentStreams limits simultaneous active watches for this viewer (0 = unlimited, 1-5).
	MaxConcurrentStreams *int `json:"max_concurrent_streams,omitempty"`
	// Profile moves a kids-addon viewer between "teen" (Unge) and "kids"
	// (Børn); the adult profile "main" cannot be changed.
	Profile *string `json:"profile,omitempty"`
	// ExpiresInHours sets a new end for the address counted from now
	// (1-8760); 0 removes the end so the address works until removed.
	ExpiresInHours *int `json:"expires_in_hours,omitempty"`
}

func (server *Server) renameStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioViewerRename
	if err := decodeJSON(request, &input, 4<<10); err != nil || (input.Name == nil && input.DolbyVision == nil && input.Device == nil && input.Language == nil && input.MaxConcurrentStreams == nil && input.Profile == nil && input.ExpiresInHours == nil) {
		writeError(writer, http.StatusBadRequest, "invalid_json", "provide a name, device, Dolby Vision choice, language, max_concurrent_streams, profile or expires_in_hours")
		return
	}
	if input.DolbyVision != nil && !stremio.ValidDolbyVision(*input.DolbyVision) {
		writeError(writer, http.StatusBadRequest, "invalid_dolby_vision", "dolby_vision must be yes, no or empty")
		return
	}
	if input.Device != nil && !stremio.ValidDevice(*input.Device) {
		writeError(writer, http.StatusBadRequest, "invalid_device", "device must be 4k, hd, mobile or empty")
		return
	}
	if input.Language != nil && !stremio.ValidLanguage(*input.Language) {
		writeError(writer, http.StatusBadRequest, "invalid_language", "language must be danish_audio, danish_subtitles or empty")
		return
	}
	if input.MaxConcurrentStreams != nil && !stremio.ValidMaxConcurrentStreams(*input.MaxConcurrentStreams) {
		writeError(writer, http.StatusBadRequest, "invalid_max_concurrent_streams", "max_concurrent_streams must be 0 (unlimited) or between 1 and 5")
		return
	}
	if input.Profile != nil && *input.Profile != "teen" && *input.Profile != "kids" {
		writeError(writer, http.StatusBadRequest, "invalid_profile", "profile can only move a kids-addon viewer between teen and kids")
		return
	}
	var expiresAt *time.Time
	if input.ExpiresInHours != nil {
		end, ok := guestPassEnd(*input.ExpiresInHours, time.Now())
		if !ok {
			writeError(writer, http.StatusBadRequest, "invalid_expiry", "expires_in_hours must be between 0 (no end) and 8760")
			return
		}
		expiresAt = &end
	}
	viewer, err := server.stremio.UpdateViewer(request.PathValue("name"), input.Name, input.DolbyVision, input.Device, input.MaxConcurrentStreams, input.Profile, expiresAt)
	if err == nil && input.Language != nil {
		if control, ok := server.stremio.(interface {
			UpdateViewerLanguage(string, *string) (stremio.ViewerLink, error)
		}); ok {
			viewer, err = control.UpdateViewerLanguage(viewer.Name, input.Language)
		} else {
			viewer.Language = *input.Language
		}
	}
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case errors.Is(err, stremio.ErrViewerExists):
		writeError(writer, http.StatusConflict, "viewer_exists", "a viewer with that name already exists")
	case errors.Is(err, stremio.ErrViewerInvalid):
		writeError(writer, http.StatusBadRequest, "invalid_viewer", "a viewer needs a name of 1-40 characters, and only Unge (teen) and Børn (kids) viewers can switch profile")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be saved")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewer})
	}
}

type stremioSettingsInput struct {
	SharedLinksEnabled *bool `json:"shared_links_enabled"`
}

func (server *Server) updateStremioSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioSettingsInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || input.SharedLinksEnabled == nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must specify shared_links_enabled")
		return
	}
	if err := server.stremio.SetSharedLinksEnabled(*input.SharedLinksEnabled); err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_not_saved", "the Stremio settings could not be saved")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: server.stremioAddonSnapshot()})
}

type sharedHistoryCleared struct {
	Removed int `json:"removed"`
}

// sharedHistoryClearConfirmTimeout stays below the API server's 60-second
// WriteTimeout so an owner receives an explicit failure response even while a
// database outage is still being retried in the persistence queue.
var sharedHistoryClearConfirmTimeout = 45 * time.Second

func (server *Server) clearSharedPlaybackHistory(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), sharedHistoryClearConfirmTimeout)
	defer cancel()
	removed, err := server.stremio.ClearSharedPlaybackHistory(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(writer, http.StatusGatewayTimeout, "history_clear_unconfirmed", "the shared playback history deletion could not be confirmed before the deadline")
			return
		}
		if errors.Is(err, stremio.ErrPlaybackHistoryWriteUnconfirmed) {
			writeError(writer, http.StatusServiceUnavailable, "history_clear_unconfirmed", "the shared playback history deletion is pending retry")
			return
		}
		writeError(writer, http.StatusInternalServerError, "history_not_cleared", "the shared playback history could not be cleared")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: sharedHistoryCleared{Removed: removed}})
}

func (s *Server) catalogProfiles(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	profiles, err := s.stremio.CatalogProfiles(r.Context(), r.URL.Query().Get("summary") == "true")
	if err != nil {
		writeError(w, 500, "catalog_unavailable", "could not read catalog status")
		return
	}
	writeJSON(w, 200, dataEnvelope{Data: profiles})
}

func (s *Server) catalogRow(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	row, ok := s.stremio.CatalogRow(r.PathValue("profile"), r.PathValue("row"))
	if !ok {
		writeError(w, 404, "catalog_missing", "unknown catalog row")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: row})
}

func (s *Server) startCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	profile := r.PathValue("profile")
	err := s.stremio.StartCatalog(profile, func() error { return s.store.RecordCatalogBuildRequest(r.Context(), profile) })
	switch {
	case errors.Is(err, stremio.ErrCatalogMissing):
		writeError(w, 404, "catalog_missing", "unknown catalog profile")
	case errors.Is(err, stremio.ErrCatalogBusy):
		writeError(w, 409, "catalog_busy", "another build is running")
	case errors.Is(err, stremio.ErrCatalogDisabled):
		writeError(w, 409, "catalog_disabled", "catalog builder is disabled")
	case err != nil:
		writeError(w, 500, "catalog_start_failed", "could not start the catalog build")
	default:
		writeJSON(w, http.StatusAccepted, dataEnvelope{Data: map[string]string{"profile": profile}})
	}
}

// streamingReadinessView is one profile's readiness plus when its next night
// run happens. next_premeasure is additive and read-only: nothing in this view
// moves the schedule or starts a run.
type streamingReadinessView struct {
	stremio.StreamingReadiness
	NextPremeasure *stremio.PremeasureSchedule `json:"next_premeasure,omitempty"`
}

// readinessSchedule is the part of a readiness entry the next-run answer needs,
// read through its JSON shape so this view does not depend on the addon's
// internal report types.
type readinessSchedule struct {
	Profile    string                        `json:"profile"`
	Shield     *stremio.PlaybackShieldStatus `json:"shield"`
	Premeasure *struct {
		Running  bool   `json:"running"`
		Finished string `json:"finished"`
		Missing  int    `json:"missing"`
		Personal *struct {
			Covered int `json:"covered"`
			Films   int `json:"films"`
		} `json:"personal"`
	} `json:"premeasure"`
}

func (server *Server) streamingReadiness(writer http.ResponseWriter, _ *http.Request) {
	if server.stremio == nil {
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: []streamingReadinessView{}})
		return
	}
	readiness := server.stremio.Readiness()
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingReadinessViews(readiness, server.stremio.LiveSettings(), time.Now())})
}

// streamingReadinessViews adds when each profile's next night run happens and
// how much it has to do, from that profile's own configured time. It only
// reads: no run is started and the schedule is never moved.
func streamingReadinessViews(entries []stremio.StreamingReadiness, settings stremio.LiveSettings, now time.Time) []streamingReadinessView {
	views := make([]streamingReadinessView, 0, len(entries))
	if len(entries) == 0 {
		return views
	}
	var shapes []readinessSchedule
	if raw, err := json.Marshal(entries); err == nil {
		_ = json.Unmarshal(raw, &shapes)
	}
	for i, entry := range entries {
		view := streamingReadinessView{StreamingReadiness: entry}
		if i < len(shapes) {
			view.NextPremeasure = nextPremeasureSchedule(shapes[i], settings, now)
		}
		views = append(views, view)
	}
	return views
}

func nextPremeasureSchedule(shape readinessSchedule, settings stremio.LiveSettings, now time.Time) *stremio.PremeasureSchedule {
	at := settings.Profiles[shape.Profile].PremeasureAt
	if strings.TrimSpace(at) == "" {
		return nil
	}
	var shield stremio.PlaybackShieldStatus
	if shape.Shield != nil {
		shield = *shape.Shield
	}
	run := stremio.PremeasureRunInput{}
	if shape.Premeasure != nil {
		// The last night run left the titles without a ready Danish upload
		// for the next one; personal ones are part of them.
		run.Counted, run.Running, run.Waiting = true, shape.Premeasure.Running, shape.Premeasure.Missing
		if shape.Premeasure.Personal != nil {
			run.WaitingPersonal = shape.Premeasure.Personal.Films - shape.Premeasure.Personal.Covered
		}
		if finished, err := time.Parse(time.RFC3339, shape.Premeasure.Finished); err == nil {
			run.Finished = finished
		}
	}
	return stremio.NextPremeasureSchedule(now, at, run, shield)
}

type premeasureRetryInput struct {
	Profile string `json:"profile"`
	IMDb    string `json:"imdb"`
	Kind    string `json:"kind,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
}

func (server *Server) premeasureTonight(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	result, err := server.stremio.PremeasureTonight(request.Context())
	switch {
	case errors.Is(err, stremio.ErrPremeasureBusy):
		writeError(writer, http.StatusConflict, "premeasure_busy", "another premeasure run is busy")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "premeasure_failed", "tonight's titles could not be queued now")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
	}
}

func (server *Server) retryPremeasure(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input premeasureRetryInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || strings.TrimSpace(input.Profile) == "" || strings.TrimSpace(input.IMDb) == "" {
		writeError(writer, http.StatusBadRequest, "invalid_request", "profile and imdb are required, with an optional kind, season and episode")
		return
	}
	result, err := server.stremio.RetryPremeasure(request.Context(), stremio.PremeasureRetryInput{
		Profile: input.Profile, IMDb: input.IMDb, Kind: input.Kind, Season: input.Season, Episode: input.Episode,
	})
	switch {
	case errors.Is(err, stremio.ErrPremeasureBusy):
		writeError(writer, http.StatusConflict, "premeasure_busy", "another premeasure run is busy")
	case errors.Is(err, stremio.ErrPremeasureProfile):
		writeError(writer, http.StatusNotFound, "not_found", "unknown streaming profile")
	case errors.Is(err, stremio.ErrPremeasureTarget):
		writeError(writer, http.StatusBadRequest, "invalid_request", "the title fields do not describe one catalog title")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "premeasure_failed", "the title could not be tried now")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
	}
}

func (server *Server) streamingInsights(writer http.ResponseWriter, request *http.Request) {
	insights, err := server.store.MeasurementInsights(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load measured insights")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: insights})
}

type nuvioSyncInput struct {
	// Mode is "check" (show what would change) or "apply" (update the profiles).
	Mode string `json:"mode"`
}

func (server *Server) nuvioSyncStatus(writer http.ResponseWriter, _ *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: server.stremio.NuvioSync()})
}

func (server *Server) requestNuvioSync(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input nuvioSyncInput
	if err := decodeJSON(request, &input, 1<<10); err != nil || (input.Mode != "check" && input.Mode != "apply") {
		writeError(writer, http.StatusBadRequest, "invalid_mode", "mode must be check or apply")
		return
	}
	order, err := server.stremio.RequestNuvioSync(input.Mode)
	switch {
	case errors.Is(err, stremio.ErrBridgeMissing):
		writeError(writer, http.StatusConflict, "bridge_missing", err.Error())
	case errors.Is(err, stremio.ErrBridgeBusy):
		writeError(writer, http.StatusConflict, "bridge_busy", err.Error())
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "bridge_failed", "the request could not be written")
	default:
		writeJSON(writer, http.StatusAccepted, dataEnvelope{Data: order})
	}
}

func (server *Server) rotateStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	viewer, err := server.stremio.RotateViewer(request.PathValue("name"))
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the new address could not be saved")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewer})
	}
}

type releaseBanInput struct {
	// Release is the exact release name, for example from a problem report.
	Release string `json:"release"`
	// Reason is shown in the list of bans (at most 200 characters).
	Reason string `json:"reason,omitempty"`
}

func (server *Server) listReleaseBans(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	bans, err := server.stremio.ReleaseBans(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "bans_unavailable", "the banned releases could not be read")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: bans})
}

func (server *Server) banRelease(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input releaseBanInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || strings.TrimSpace(input.Release) == "" || len(input.Release) > 500 {
		writeError(writer, http.StatusBadRequest, "invalid_release", "release must be a release name of at most 500 characters")
		return
	}
	ban, err := server.stremio.BanRelease(request.Context(), input.Release, input.Reason)
	switch {
	case errors.Is(err, stremio.ErrBansUnavailable):
		writeError(writer, http.StatusConflict, "bans_unavailable", err.Error())
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "ban_not_saved", "the ban could not be saved")
	default:
		writeJSON(writer, http.StatusCreated, dataEnvelope{Data: ban})
	}
}

func (server *Server) unbanRelease(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	if err := server.stremio.UnbanRelease(request.Context(), request.PathValue("key")); err != nil {
		writeError(writer, http.StatusInternalServerError, "ban_not_saved", "the ban could not be removed")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

// streamingSettingsKey keeps the owner's live addon settings (runtime_settings).
const streamingSettingsKey = "streaming"

type streamingSettingsView struct {
	stremio.LiveSettings
	// Saved is false while the server's .env values are in use.
	Saved bool `json:"saved"`
}

func (server *Server) getStreamingSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var saved stremio.LiveSettings
	found, err := server.store.RuntimeSetting(request.Context(), streamingSettingsKey, &saved)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_unavailable", "the settings could not be read")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingSettingsView{LiveSettings: server.stremio.LiveSettings(), Saved: found}})
}

func (server *Server) putStreamingSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremio.LiveSettings
	if err := decodeJSON(request, &input, 4<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be the streaming settings")
		return
	}
	// Profiles not sent keep what is in effect now.
	current := server.stremio.LiveSettings()
	for id, profile := range input.Profiles {
		current.Profiles[id] = profile
	}
	current.PlaybackShield = input.PlaybackShield
	if err := server.stremio.ApplyLiveSettings(current); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_settings", err.Error())
		return
	}
	if err := server.store.SetRuntimeSetting(request.Context(), streamingSettingsKey, current, time.Now()); err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_not_saved", "the settings apply now but could not be saved for the next start")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingSettingsView{LiveSettings: server.stremio.LiveSettings(), Saved: true}})
}

// ApplySavedStreamingSettings applies the owner's saved live settings once
// the addon runs (at start).
func (server *Server) ApplySavedStreamingSettings(ctx context.Context) error {
	if server.stremio == nil {
		return nil
	}
	var saved stremio.LiveSettings
	found, err := server.store.RuntimeSetting(ctx, streamingSettingsKey, &saved)
	if err != nil || !found {
		return err
	}
	return server.stremio.ApplyLiveSettings(saved)
}
