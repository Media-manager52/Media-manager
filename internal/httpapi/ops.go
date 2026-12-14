package httpapi

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/media-manager/media-manager/internal/ops"
)

func (s *Server) systemLogs(w http.ResponseWriter, r *http.Request) {
	if s.config.LogRing == nil {
		writeJSON(w, http.StatusOK, dataEnvelope{Data: []ops.LogEntry{}})
		return
	}
	limit := 300
	if value, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && value > 0 && value <= 1000 {
		limit = value
	}
	level := slog.LevelInfo
	if name := r.URL.Query().Get("level"); name != "" {
		if err := level.UnmarshalText([]byte(name)); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_level", "level must be DEBUG, INFO, WARN or ERROR")
			return
		}
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: s.config.LogRing.Recent(limit, level, r.URL.Query().Get("q"))})
}

func (s *Server) systemHost(w http.ResponseWriter, _ *http.Request) {
	if s.config.Host == nil {
		writeError(w, http.StatusConflict, "host_unavailable", "host measurements are not available")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: s.config.Host.Read()})
}
