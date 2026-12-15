package httpapi

import (
	"net/http"
	"time"
)

func (server *Server) streamingIndexerROI(writer http.ResponseWriter, request *http.Request) {
	roi, err := server.store.IndexerROI(request.Context(), time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load indexer return on investment")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: roi})
}
