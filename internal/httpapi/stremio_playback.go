package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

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
