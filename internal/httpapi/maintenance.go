package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

const (
	defaultStaleOutboxDays = 30
	minStaleOutboxDays     = 30
	maxStaleOutboxDays     = 3650
)

func parseStaleOutboxDays(request *http.Request) (int, bool) {
	raw := request.URL.Query().Get("older_than_days")
	if raw == "" {
		return defaultStaleOutboxDays, true
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < minStaleOutboxDays || days > maxStaleOutboxDays {
		return 0, false
	}
	return days, true
}

func staleOutboxCutoff(now time.Time, days int) time.Time {
	return now.UTC().Add(-time.Duration(days) * 24 * time.Hour)
}

// staleOutboxSummary is a read-only report of old queued events so the owner
// can review the legacy backlog before choosing to retire it.
func (server *Server) staleOutboxSummary(writer http.ResponseWriter, request *http.Request) {
	days, ok := parseStaleOutboxDays(request)
	if !ok {
		writeError(writer, http.StatusBadRequest, "invalid_older_than_days", "older_than_days must be between 30 and 3650")
		return
	}
	now := time.Now().UTC()
	summary, err := server.store.StaleOutboxSummary(request.Context(), staleOutboxCutoff(now, days), now)
	if err != nil {
		writeDatabaseError(writer, err, "could not load the old queue events")
		return
	}
	summary.OlderThanDays = days
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: summary})
}

type retireStaleOutboxInput struct {
	OlderThanDays int  `json:"older_than_days"`
	Confirm       bool `json:"confirm"`
}

func (server *Server) retireStaleOutbox(writer http.ResponseWriter, request *http.Request) {
	var input retireStaleOutboxInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || !input.Confirm {
		writeError(writer, http.StatusBadRequest, "confirmation_required", "send confirm=true and older_than_days")
		return
	}
	days := input.OlderThanDays
	if days == 0 {
		days = defaultStaleOutboxDays
	}
	if days < minStaleOutboxDays || days > maxStaleOutboxDays {
		writeError(writer, http.StatusBadRequest, "invalid_older_than_days", "older_than_days must be between 30 and 3650")
		return
	}
	now := time.Now().UTC()
	retired, err := server.store.RetireStaleOutboxEvents(request.Context(), staleOutboxCutoff(now, days), now)
	if err != nil {
		writeDatabaseError(writer, err, "could not retire the old queue events")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]any{
		"retired":         retired,
		"older_than_days": days,
		"cutoff":          staleOutboxCutoff(now, days),
	}})
}

// Compile-time check that the public response type stays the postgres one.
var _ = postgres.StaleOutboxSummary{}
