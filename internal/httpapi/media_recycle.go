package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) listRecycle(writer http.ResponseWriter, request *http.Request) {
	items, err := server.store.ListRecycleEntries(request.Context(), 1000)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load recycle entries")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: items})
}

func (server *Server) restoreRecycle(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "recycle entry")
	if !ok {
		return
	}
	if err := server.store.RequestRecycleRestore(request.Context(), id, time.Now().UTC()); errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "recycle entry was not found")
		return
	} else if err != nil {
		writeError(writer, http.StatusConflict, "restore_failed", "entry is not restorable")
		return
	}
	writeJSON(writer, http.StatusAccepted, dataEnvelope{Data: map[string]string{"status": "restore_queued", "id": id.String()}})
}

func (server *Server) confirmRealFilePurge(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "recycle entry")
	if !ok {
		return
	}
	var input confirmRealFilePurgeInput
	if err := decodeJSON(request, &input, 8<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "request body is invalid")
		return
	}
	if err := server.store.RequestRealFilePurge(request.Context(), id, input.Confirmation, time.Now().UTC()); errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "recycle entry was not found")
		return
	} else if err != nil {
		writeError(writer, http.StatusConflict, "purge_not_confirmed", err.Error())
		return
	}
	writeJSON(writer, http.StatusAccepted, dataEnvelope{Data: map[string]string{"status": "real_file_purge_queued", "id": id.String()}})
}

// discoveryDetail is the GET /api/v1/discovery/{kind}/{id} response. The
// Stremio/Nuvio addon reads it to request titles (nuvio_addon_contract_test.go).
type discoveryDetail struct {
	Kind            catalog.MediaKind          `json:"kind"`
	Title           string                     `json:"title"`
	Year            *uint16                    `json:"year"`
	Identities      []catalog.ExternalIdentity `json:"identities"`
	TMDBID          int64                      `json:"tmdb_id"`
	Metadata        *catalog.MediaMetadata     `json:"metadata"`
	EnrichmentState string                     `json:"enrichment_state"`
	ProviderStates  map[string]string          `json:"provider_states"`
	Season          *discoverySeason           `json:"season,omitempty"`
}

type discoverySeason struct {
	Number   int16              `json:"number"`
	Episodes []discoveryEpisode `json:"episodes"`
}

type discoveryEpisode struct {
	Number     int16  `json:"number"`
	ProviderID string `json:"provider_id"`
	Title      string `json:"title"`
	AirDate    string `json:"air_date"`
}
