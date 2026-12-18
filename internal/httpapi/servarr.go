package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/servarr"
)

// Media Manager implements the subset of the Radarr and Sonarr APIs that Seerr
// uses to configure a server, add requests, and scan availability. Seerr talks
// to /radarr/api/v3 and /sonarr/api/v3 (and /radarr4k, /sonarr4k for its 4K
// servers) on the API container, so Radarr and
// Sonarr are no longer part of the stack. The actual acquisition stays in
// Media Manager's own workflow engine: Seerr still records the request and the
// existing Seerr intake (webhook/poll) turns it into a workflow.

func (server *Server) requireServarr(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		configured := strings.TrimSpace(server.config.ServarrAPIKey)
		if configured == "" {
			writeError(writer, http.StatusServiceUnavailable, "not_configured", "Media Manager's Radarr/Sonarr-compatible API is not configured")
			return
		}
		provided := strings.TrimSpace(request.Header.Get("X-Api-Key"))
		if provided == "" {
			provided = strings.TrimSpace(request.URL.Query().Get("apikey"))
		}
		if !secureEqual(provided, configured) {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "apikey is required")
			return
		}
		next(writer, request)
	}
}

func servarrFlavor(request *http.Request) string {
	if strings.HasPrefix(request.URL.Path, "/sonarr") {
		return "sonarr"
	}
	return "radarr"
}

// servarrEdition is the library edition a Servarr endpoint answers for. Seerr
// keeps a separate 4K Radarr/Sonarr server; pointing it at /radarr4k and
// /sonarr4k makes its availability scan see only the 4K edition, while the
// standard server at /radarr and /sonarr sees only the standard edition.
func servarrEdition(request *http.Request) string {
	if strings.HasPrefix(request.URL.Path, "/radarr4k/") || strings.HasPrefix(request.URL.Path, "/sonarr4k/") {
		return postgres.Edition4K
	}
	return postgres.EditionStandard
}

func (server *Server) registerServarrRoutes() {
	for _, prefix := range []string{"/radarr", "/sonarr", "/radarr4k", "/sonarr4k"} {
		server.mux.HandleFunc("GET "+prefix+"/api/v3/system/status", server.requireServarr(server.servarrSystemStatus))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/qualityProfile", server.requireServarr(server.servarrQualityProfiles))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/qualityprofile", server.requireServarr(server.servarrQualityProfiles))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/rootfolder", server.requireServarr(server.servarrRootFolders))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/tag", server.requireServarr(server.servarrTags))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/queue", server.requireServarr(server.servarrQueue))
		server.mux.HandleFunc("POST "+prefix+"/api/v3/command", server.requireServarr(server.servarrCommand))
	}
	for _, prefix := range []string{"/radarr", "/radarr4k"} {
		server.mux.HandleFunc("GET "+prefix+"/api/v3/movie", server.requireServarr(server.servarrMovies))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/movie/lookup", server.requireServarr(server.servarrMovieLookup))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/movie/{id}", server.requireServarr(server.servarrMovieByID))
		server.mux.HandleFunc("POST "+prefix+"/api/v3/movie", server.requireServarr(server.servarrAddMovie))
		server.mux.HandleFunc("PUT "+prefix+"/api/v3/movie", server.requireServarr(server.servarrUpdateMovie))
		server.mux.HandleFunc("DELETE "+prefix+"/api/v3/movie/{id}", server.requireServarr(server.servarrDeleteMovie))
	}
	for _, prefix := range []string{"/sonarr", "/sonarr4k"} {
		server.mux.HandleFunc("GET "+prefix+"/api/v3/languageprofile", server.requireServarr(server.servarrLanguageProfiles))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/series", server.requireServarr(server.servarrSeries))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/series/lookup", server.requireServarr(server.servarrSeriesLookup))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/series/{id}", server.requireServarr(server.servarrSeriesByID))
		server.mux.HandleFunc("POST "+prefix+"/api/v3/series", server.requireServarr(server.servarrAddSeries))
		server.mux.HandleFunc("PUT "+prefix+"/api/v3/series", server.requireServarr(server.servarrUpdateSeries))
		server.mux.HandleFunc("DELETE "+prefix+"/api/v3/series/{id}", server.requireServarr(server.servarrDeleteSeries))
		server.mux.HandleFunc("GET "+prefix+"/api/v3/episode", server.requireServarr(server.servarrEpisodes))
		server.mux.HandleFunc("PUT "+prefix+"/api/v3/episode/monitor", server.requireServarr(server.servarrMonitorEpisodes))
	}
}

func (server *Server) servarrSystemStatus(writer http.ResponseWriter, request *http.Request) {
	if servarrFlavor(request) == "sonarr" {
		writeJSON(writer, http.StatusOK, servarr.NewSystemStatus("Sonarr", servarr.SonarrVersion))
		return
	}
	writeJSON(writer, http.StatusOK, servarr.NewSystemStatus("Radarr", servarr.RadarrVersion))
}

func (server *Server) servarrQualityProfiles(writer http.ResponseWriter, request *http.Request) {
	kind := catalog.KindMovie
	if servarrFlavor(request) == "sonarr" {
		kind = catalog.KindSeries
	}
	profiles, err := server.store.ListQualityProfiles(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load quality profiles")
		return
	}
	sortServarrProfiles(profiles)
	result := []servarr.QualityProfile{}
	for _, profile := range profiles {
		if !profile.Enabled || profile.MediaKind != kind {
			continue
		}
		result = append(result, servarr.QualityProfile{
			ID:             servarr.SyntheticID("profile", profile.ID.String()),
			Name:           profile.Name,
			UpgradeAllowed: profile.UpgradesEnabled,
			Cutoff:         1,
			Items:          []struct{}{},
		})
	}
	writeJSON(writer, http.StatusOK, result)
}

// sortServarrProfiles orders profiles as Seerr lists them: the default first,
// then by name.
func sortServarrProfiles(profiles []postgres.QualityProfile) {
	sort.SliceStable(profiles, func(i, j int) bool {
		if profiles[i].Default != profiles[j].Default {
			return profiles[i].Default
		}
		return strings.ToLower(profiles[i].Name) < strings.ToLower(profiles[j].Name)
	})
}

func (server *Server) servarrRootFolders(writer http.ResponseWriter, request *http.Request) {
	kind := catalog.KindMovie
	if servarrFlavor(request) == "sonarr" {
		kind = catalog.KindSeries
	}
	roots, err := server.store.ListLibraryRoots(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load root folders")
		return
	}
	usable := false
	for _, root := range roots {
		if root.Enabled && root.MediaKind == kind && root.Edition == servarrEdition(request) && strings.TrimSpace(root.PlexLibraryID) != "" {
			usable = true
			break
		}
	}
	if !usable {
		writeJSON(writer, http.StatusOK, []servarr.RootFolder{})
		return
	}
	// Seerr sees exactly one root folder. Choosing it delegates routing to
	// Media Manager, which picks the themed library root from metadata.
	writeJSON(writer, http.StatusOK, []servarr.RootFolder{{
		ID:              servarr.SyntheticID("root", "auto"),
		Path:            servarr.AutoRootPath,
		Accessible:      true,
		FreeSpace:       0,
		UnmappedFolders: []struct{}{},
	}})
}

// decodeServarrJSON accepts the payloads a real Radarr/Sonarr client sends.
// Those clients include fields Media Manager does not need (profileId,
// minimumAvailability, addOptions, searchNow, seasonFolder, movieIds, ...), so
// unknown fields are ignored while malformed or multi-document bodies stay
// rejected. Only the fields the handler consumes are validated.
func decodeServarrJSON(request *http.Request, output any, limit int64) error {
	decoder := json.NewDecoder(io.LimitReader(request.Body, limit+1))
	if err := decoder.Decode(output); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("multiple JSON documents")
	}
	return nil
}

func (server *Server) servarrTags(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, []servarr.Tag{})
}

func (server *Server) servarrQueue(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, servarr.EmptyQueue())
}

func (server *Server) servarrCommand(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeServarrJSON(request, &body, 64<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "command body is invalid")
		return
	}
	writeJSON(writer, http.StatusCreated, servarr.CommandResponse{ID: 1, Name: body.Name, Status: "completed"})
}
