package httpapi

import (
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

// StreamingBudget is one indexer's rolling-window grabs and queries: what a
// background job of the Stremio/Nuvio addon (pre-measuring) needs to leave
// enough for viewers. Names match the indexer of a stream release.
type StreamingBudget struct {
	Indexer string                    `json:"indexer"`
	Enabled bool                      `json:"enabled"`
	Grabs   postgres.IndexerAllowance `json:"grabs"`
	Queries postgres.IndexerAllowance `json:"queries"`
}

func (server *Server) streamingBudgets(writer http.ResponseWriter, request *http.Request) {
	items, err := server.store.StreamingBudgets(request.Context(), time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load indexer budgets")
		return
	}
	budgets := make([]StreamingBudget, 0, len(items))
	for _, item := range items {
		if item.EffectiveBudget == nil {
			continue
		}
		budgets = append(budgets, StreamingBudget{Indexer: item.Name, Enabled: item.Enabled, Grabs: item.EffectiveBudget.Grabs, Queries: item.EffectiveBudget.Queries})
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: budgets})
}
