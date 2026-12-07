package httpapi

import (
	"net/http"

	"github.com/media-manager/media-manager/internal/acquisition"
)

type sourceProbeInput struct {
	Path string `json:"path"`
}

func (s *Server) streamingProbe(w http.ResponseWriter, r *http.Request) {
	var in sourceProbeInput
	if decodeJSON(r, &in, 8192) != nil || !acquisition.ValidSourceProbePath(in.Path) {
		writeError(w, 400, "invalid_streaming_path", "Provide a canonical mount-relative file path")
		return
	}
	if !s.config.StreamPreparer.Configured() {
		writeError(w, 503, "streaming_preparation_unavailable", "Stream preparation is not configured")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, dataEnvelope{Data: s.config.StreamPreparer.Probe(r.Context(), in.Path)})
}

func (s *Server) streamingHealth(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if !acquisition.ValidSourceProbePath(path) {
		writeError(w, 400, "invalid_streaming_path", "Provide a canonical mount-relative file path")
		return
	}
	if !s.config.StreamPreparer.Configured() {
		writeError(w, 503, "streaming_preparation_unavailable", "Stream preparation is not configured")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, dataEnvelope{Data: s.config.StreamPreparer.FileHealth(r.Context(), path)})
}
