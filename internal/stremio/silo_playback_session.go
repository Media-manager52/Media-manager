package stremio

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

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
	session.LastActive = time.Now()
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
	session.LastActive = time.Now()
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
		InstallationID string   `json:"installation_id"`
		StopID         string   `json:"stop_id"`
		Position       *float64 `json:"position"`
		IsPaused       bool     `json:"is_paused"`
	}
	if !decodeOptionalJSONBody(w, r, &body) {
		return
	}
	if body.InstallationID != "" && body.InstallationID != session.InstallationID {
		siloProblem(w, http.StatusConflict, "installation_changed", "This installation is not the session's.")
		return
	}
	s.mu.Lock()
	position := session.Position
	if body.Position != nil && *body.Position >= 0 {
		position = *body.Position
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

// admitSiloStream gates GET /api/v2/stream/{id} through the shared playback
// tracker so Silo streams honour concurrent-stream limits, guest passes,
// owner termination, Playback Shield and live playback visibility.
func (s *siloServer) admitSiloStream(w http.ResponseWriter, r *http.Request, v Viewer, session *siloSession) (http.ResponseWriter, *http.Request, func(), bool) {
	noop := func() {}
	if s.tracker == nil || r.Method != http.MethodGet {
		return w, r, noop, true
	}
	startedAt := time.Now()
	viewer := requestViewer{
		ID: v.ID, Name: v.Name, Profile: addonProfile(v.Profile), ViewerProfile: v.Profile,
		DolbyVision: v.DolbyVision, Device: v.Device, Language: v.Language,
		MaxConcurrentStreams: v.MaxConcurrentStreams,
	}
	rest := "play/" + session.File.ID
	if session.PreparedRaw != "" {
		rest = "usenet/" + session.FileRef.FileID
	}
	key := playbackRequestKey(viewer, rest, r)
	info := playbackInfo{}
	if !s.tracker.known(key) {
		info = s.describeSiloPlayback(r.Context(), session)
	}
	streamCtx, cancelStream := context.WithCancel(r.Context())
	transferOutcome := &playbackTransferOutcome{}
	streamCtx = context.WithValue(streamCtx, playbackTransferOutcomeKey{}, transferOutcome)
	var finish sync.Once
	control := http.NewResponseController(w)
	stop := func() {
		finish.Do(func() {
			cancelStream()
			_ = control.SetWriteDeadline(time.Now())
		})
	}
	r = r.WithContext(streamCtx)
	report, status := s.tracker.admit(key, viewer, info, r, rangeStart(r), stop)
	switch status {
	case http.StatusGone:
		finish.Do(cancelStream)
		siloProblem(w, status, "terminated", "Afspilningen blev afsluttet af administratoren.")
		return nil, nil, noop, false
	case http.StatusTooManyRequests:
		finish.Do(cancelStream)
		message := streamLimitMessage(1)
		if counted, ok := s.tracker.limitMessageFor(viewer, info, clientAddress(r)); ok {
			message = counted
		}
		w.Header().Set("Retry-After", "30")
		siloProblem(w, status, "stream_limit", message)
		return nil, nil, noop, false
	}
	counter := &countingWriter{
		ResponseWriter: w,
		startedAt:      startedAt, ctx: streamCtx,
		onTotal:     func(total int64) { s.tracker.noteFileSize(key, total) },
		onFirstByte: func(ttfbMs int64) { s.tracker.noteTTFB(key, ttfbMs) },
		report:      report,
	}
	cleanup := func() {
		transferOutcome.completed = counter.completed()
		report(counter.sent, true)
		finish.Do(cancelStream)
	}
	return counter, r, cleanup, true
}

func (s *siloServer) describeSiloPlayback(ctx context.Context, session *siloSession) playbackInfo {
	if session.PreparedRaw != "" {
		info := session.UsenetInfo
		title := info.displayTitle
		if title == "" {
			title = info.title
		}
		return playbackInfo{
			Kind: info.target.Kind, Title: title, Year: info.year, IMDb: info.target.IMDb,
			Season: info.target.Season, Episode: info.target.Episode,
			Release: info.title, Source: "Usenet", Indexer: info.indexer,
			Quality: session.View.Resolution, SizeBytes: session.View.Size, DurationSeconds: float64(session.Duration),
		}
	}
	if session.Addon != nil {
		if described := session.Addon.describePlayback(ctx, "play/"+session.File.ID); described.Title != "" {
			return described
		}
	}
	kind := "movie"
	if session.FileRef.Kind == "episode" || session.FileRef.Kind == "series" {
		kind = "series"
	}
	title := strings.TrimSpace(session.File.DestinationRelative)
	if title == "" {
		title = session.ContentID
	}
	return playbackInfo{
		Kind: kind, Title: title, IMDb: session.FileRef.IMDb,
		Season: session.FileRef.Season, Episode: session.FileRef.Episode,
		Source: "Bibliotek", Quality: session.View.Resolution,
		SizeBytes: session.View.Size, DurationSeconds: float64(session.Duration),
	}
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
