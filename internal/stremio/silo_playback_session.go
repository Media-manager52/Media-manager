package stremio

import "net/http"

func (s *siloServer) sessionFor(w http.ResponseWriter, r *http.Request, v Viewer) (*siloSession, bool) {
	id := r.PathValue("id")
	s.mu.Lock()
	session, ok := s.sessions[id]
	s.mu.Unlock()
	if !ok || session.ViewerKey != siloViewerKey(v) {
		siloProblem(w, http.StatusNotFound, "not_found", "Playback session not found.")
		return nil, false
	}
	return session, true
}

func (s *siloServer) handlePlaybackProgress(w http.ResponseWriter, r *http.Request, v Viewer) {
	session, ok := s.sessionFor(w, r, v)
	if !ok {
		return
	}
	var body struct {
		InstallationID string  `json:"installation_id"`
		Sequence       int     `json:"sequence"`
		Position       float64 `json:"position"`
		IsPaused       bool    `json:"is_paused"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.InstallationID != "" && body.InstallationID != session.InstallationID {
		siloProblem(w, http.StatusConflict, "installation_changed", "This installation is not the session's.")
		return
	}
	s.mu.Lock()
	outcome := "applied"
	switch {
	case body.Sequence < session.LastSequence:
		outcome = "stale_sample"
	case body.Sequence == session.LastSequence && session.LastSequence > 0:
		outcome = "replayed"
	default:
		session.LastSequence = body.Sequence
		if body.Position >= 0 {
			session.Position = body.Position
		}
	}
	viewerKey, contentID, position, duration := session.ViewerKey, session.ContentID, session.Position, float64(session.Duration)
	s.mu.Unlock()
	if outcome == "applied" {
		s.setProgress(viewerKey, contentID, position, duration, nil)
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"outcome": outcome})
}

func (s *siloServer) handlePlaybackReplan(w http.ResponseWriter, r *http.Request, v Viewer) {
	session, ok := s.sessionFor(w, r, v)
	if !ok {
		return
	}
	var body map[string]any
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if inst := siloString(body["installation_id"]); inst != "" && inst != session.InstallationID {
		siloProblem(w, http.StatusConflict, "installation_changed", "This installation is not the session's.")
		return
	}
	s.mu.Lock()
	if pos, ok := body["position_seconds"].(float64); ok && pos >= 0 {
		session.Position = pos
	}
	if tracks, ok := body["selected_tracks"].(map[string]any); ok {
		if raw, present := tracks["subtitle"]; present {
			if raw == nil {
				session.HasSubtitle = false
			} else if track, ok := raw.(map[string]any); ok {
				id := siloString(track["id"])
				var index *int
				if value, ok := track["index"].(float64); ok {
					n := int(value)
					index = &n
				}
				if place, ok := siloTrackPlace(id, index, "subtitle"); ok {
					if place < 0 {
						session.HasSubtitle = false
					} else if place < len(session.View.Probe.Subtitle) {
						session.SubtitlePlace = place
						session.HasSubtitle = true
					}
				}
			}
		}
		if raw, present := tracks["audio"]; present {
			if track, ok := raw.(map[string]any); ok {
				id := siloString(track["id"])
				var index *int
				if value, ok := track["index"].(float64); ok {
					n := int(value)
					index = &n
				}
				if place, ok := siloTrackPlace(id, index, "audio"); ok && place >= 0 && place < len(session.View.AudioTracks) {
					session.AudioPlace = place
				}
			}
		}
	}
	clone := *session
	s.mu.Unlock()
	decision := s.buildDecision(&clone)
	s.mu.Lock()
	session.PlanID = clone.PlanID
	session.PlanAttemptKey = clone.PlanAttemptKey
	s.mu.Unlock()
	writeSiloJSON(w, http.StatusOK, decision)
}

func (s *siloServer) handlePlaybackStop(w http.ResponseWriter, r *http.Request, v Viewer) {
	session, ok := s.sessionFor(w, r, v)
	if !ok {
		return
	}
	var body struct {
		InstallationID string  `json:"installation_id"`
		StopID         string  `json:"stop_id"`
		Position       float64 `json:"position"`
		IsPaused       bool    `json:"is_paused"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.InstallationID != "" && body.InstallationID != session.InstallationID {
		siloProblem(w, http.StatusConflict, "installation_changed", "This installation is not the session's.")
		return
	}
	s.mu.Lock()
	position := session.Position
	if body.Position > 0 {
		position = body.Position
	}
	viewerKey, contentID, duration := session.ViewerKey, session.ContentID, float64(session.Duration)
	delete(s.sessions, session.ID)
	s.mu.Unlock()
	if contentID != "" {
		s.setProgress(viewerKey, contentID, position, duration, nil)
	}
	resp := map[string]any{"outcome": "stopped"}
	if body.StopID != "" {
		resp["stop_id"] = body.StopID
	}
	writeSiloJSON(w, http.StatusOK, resp)
}

func (s *siloServer) handlePlaybackRouteEvent(w http.ResponseWriter, r *http.Request, _ Viewer) {
	var body struct {
		EventID string `json:"event_id"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	writeSiloJSON(w, http.StatusAccepted, map[string]any{"event_id": body.EventID, "outcome": "accepted"})
}

// prepareSiloUsenet prepares a chosen release for a Silo playback start using
// the addon's own health, reuse, block and exact-target fallback rules.
