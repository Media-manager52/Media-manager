package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// siloPlanFeatures are the protocol-v3 features this server honours. The apps
// refuse to start without all four.
var siloPlanFeatures = []string{
	"playback_plan_v3",
	"neutral_playback_v3_contract_v1",
	"header_authenticated_media_v1",
	"sequenced_progress_v1",
}

type siloSession struct {
	ID             string
	ViewerKey      string
	ProfileID      string
	InstallationID string
	AttemptID      string
	PlanID         string
	PlanAttemptKey string
	File           managedFile
	FileRef        siloFileRef
	View           siloFileView
	Addon          *addon
	Position       float64
	AudioPlace     int
	SubtitlePlace  int
	HasSubtitle    bool
	LastSequence   int
	PreparedRaw    string
	UsenetInfo     choiceInfo
	ContentID      string
	RequestedID    string
	Duration       int
	CreatedAt      time.Time
	LastActive     time.Time
}

func (s *siloServer) siloPlaybackRoutes() {
	s.mux.HandleFunc("GET /api/v2/playback/capabilities", s.authed(s.handlePlaybackCapabilities))
	s.mux.HandleFunc("POST /api/v2/playback/start", s.authed(s.handlePlaybackStart))
	s.mux.HandleFunc("POST /api/v2/playback/{id}/progress", s.authed(s.handlePlaybackProgress))
	s.mux.HandleFunc("POST /api/v2/playback/{id}/replan", s.authed(s.handlePlaybackReplan))
	s.mux.HandleFunc("DELETE /api/v2/playback/{id}", s.authed(s.handlePlaybackStop))
	s.mux.HandleFunc("POST /api/v2/playback/route-events", s.authed(s.handlePlaybackRouteEvent))
	s.mux.HandleFunc("GET /api/v2/stream/{id}", s.authed(s.handleStream))
	s.mux.HandleFunc("HEAD /api/v2/stream/{id}", s.authed(s.handleStream))
	s.mux.HandleFunc("GET /api/v2/stream/{id}/subtitles/{track}", s.authed(s.handleStreamSubtitle))
	s.mux.HandleFunc("HEAD /api/v2/stream/{id}/subtitles/{track}", s.authed(s.handleStreamSubtitle))
}

func (s *siloServer) handlePlaybackCapabilities(w http.ResponseWriter, _ *http.Request, v Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"state": "available", "allowed": true, "installation_id": s.installationID(v),
		"protocol_versions": []int{3}, "features": siloPlanFeatures,
		"deliveries": []string{"original_http"}, "revision": siloRevision,
	})
}

func siloTrackID(fileID, kind string, place int) string {
	return "file:" + fileID + ":" + kind + ":" + strconv.Itoa(place)
}

func siloTrackPlace(id string, index *int, kind string) (int, bool) {
	if index != nil {
		if *index < 0 {
			return -1, true
		}
		return *index, true
	}
	parts := strings.Split(strings.TrimSpace(id), ":")
	if len(parts) != 4 || parts[0] != "file" || parts[2] != kind {
		return 0, false
	}
	place, err := strconv.Atoi(parts[3])
	if err != nil || place < 0 {
		return 0, false
	}
	return place, true
}

func (s *siloServer) handlePlaybackStart(w http.ResponseWriter, r *http.Request, v Viewer) {
	var body struct {
		ProtocolVersion    int      `json:"protocol_version"`
		FileID             string   `json:"file_id"`
		ProfileID          string   `json:"profile_id"`
		InstallationID     string   `json:"installation_id"`
		PlaybackAttemptID  string   `json:"playback_attempt_id"`
		QualityPreference  string   `json:"quality_preference"`
		StartPosition      *float64 `json:"start_position"`
		AudioTrackID       string   `json:"audio_track_id"`
		AudioTrackIndex    *int     `json:"audio_track_index"`
		SubtitleTrackID    string   `json:"subtitle_track_id"`
		SubtitleTrackIndex *int     `json:"subtitle_track_index"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.ProtocolVersion != 3 {
		siloProblem(w, http.StatusUnprocessableEntity, "validation_failed", "This server plans protocol 3.")
		return
	}
	if body.ProfileID != "" && body.ProfileID != siloProfileID(v) {
		siloProblem(w, http.StatusForbidden, "permission_denied", "That profile is not the account's.")
		return
	}
	if body.InstallationID != "" && body.InstallationID != s.installationID(v) {
		siloProblem(w, http.StatusConflict, "installation_changed", "This installation is not the session's.")
		return
	}
	if body.FileID == "" {
		siloProblem(w, http.StatusUnprocessableEntity, "validation_failed", "file_id is required.")
		return
	}
	ref, ok := s.lookupFile(body.FileID)
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "File not found. Open the title again.")
		return
	}
	a := s.addonFor(v)
	if a == nil {
		siloProblem(w, http.StatusNotFound, "not_found", "Playback is not available.")
		return
	}
	ctx := siloViewerContext(r, v)
	// A repeated start with the same attempt id replays the stored decision
	// only if the title is still permitted for this viewer.
	if body.PlaybackAttemptID != "" {
		var replay *siloSession
		s.mu.Lock()
		for _, existing := range s.sessions {
			if existing.ViewerKey == siloViewerKey(v) && existing.AttemptID == body.PlaybackAttemptID {
				existing.LastActive = time.Now()
				clone := *existing
				replay = &clone
				break
			}
		}
		s.mu.Unlock()
		if replay != nil {
			if _, allowed := s.siloTitleAllowed(ctx, a, v, replay.FileRef.Kind, replay.FileRef.IMDb); !allowed {
				siloProblem(w, http.StatusNotFound, "not_found", "This title is not available.")
				return
			}
			writeSiloJSON(w, http.StatusCreated, s.buildDecision(replay))
			return
		}
	}
	resolved, allowed := s.siloTitleAllowed(ctx, a, v, ref.Kind, ref.IMDb)
	if !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "This title is not available.")
		return
	}
	var file managedFile
	var view siloFileView
	var preparedRaw string
	var usenetInfo choiceInfo
	if ref.URLKind == "usenet" {
		if a.usenet == nil {
			siloProblem(w, http.StatusNotFound, "not_found", "Usenet streaming is not enabled on this server.")
			return
		}
		info := a.usenet.choice(ref.FileID)
		if info.target.Kind == "" {
			siloProblem(w, http.StatusNotFound, "not_found", "The chosen release has expired. Refresh the title and pick again.")
			return
		}
		if _, ok := s.siloTitleAllowed(ctx, a, v, info.target.Kind, info.target.IMDb); !ok {
			siloProblem(w, http.StatusNotFound, "not_found", "This title is not available.")
			return
		}
		raw, preparedInfo, prepErr := s.prepareSiloUsenet(ctx, a, ref.FileID)
		itemID := siloContentIDForRef(siloContentRef{Kind: ref.Kind, IMDb: ref.IMDb, Season: ref.Season, Episode: ref.Episode})
		releaseKey := normalizeReleaseTitle(info.title)
		if prepErr != nil {
			logf("silo usenet prepare %s: %v", ref.FileID, prepErr)
			if errors.Is(prepErr, errDeadRelease) || blockablePrepareError(prepErr) || countablePrepareFailure(prepErr) {
				s.markFailedRelease(itemID, releaseKey)
			}
			// A broken or slow release should not block an episode that
			// already has a verified file in the library. Fall back to it
			// with the same title and episode, as the app accepts a server
			// chosen effective file.
			mediaKind := "movie"
			if ref.Kind == "episode" || ref.Kind == "series" {
				mediaKind = "series"
			}
			fallbackIMDb := resolved
			if strings.HasPrefix(info.target.IMDb, "tt") {
				fallbackIMDb = info.target.IMDb
			}
			fallbackViews, _ := s.fileViews(ctx, a, v, mediaKind, fallbackIMDb, ref.Season, ref.Episode)
			if len(fallbackViews) == 0 {
				siloProblem(w, http.StatusServiceUnavailable, "unavailable", prepErr.Error()+" Vælg en anden version.")
				return
			}
			view = fallbackViews[0]
			file = view.File
			preparedRaw = ""
			logf("silo usenet fallback to library file for %s", itemID)
		} else {
			actualKey := normalizeReleaseTitle(preparedInfo.title)
			if actualKey != "" && actualKey != releaseKey {
				s.markFailedRelease(itemID, releaseKey)
				s.clearFailedRelease(itemID, actualKey)
			} else {
				s.clearFailedRelease(itemID, releaseKey)
			}
			prepared, ok := preparedPath(raw)
			if !ok || !a.usenet.validPreparedSyntax(raw) {
				siloProblem(w, http.StatusBadGateway, "unavailable", "The release could not be prepared.")
				return
			}
			relative := strings.TrimPrefix(prepared, "/")
			filename := path.Base(prepared)
			size := siloWaitPreparedSize(ctx, a, relative)
			file = managedFile{ID: "usenet:" + ref.FileID, SourceRelative: relative, DestinationRelative: filename, SourceSizeBytes: size}
			view = s.fileView(ctx, a, file, ref.Kind, resolved, ref.Season, ref.Episode)
			preparedRaw = raw
			usenetInfo = preparedInfo
		}
	} else {
		var err error
		file, err = a.currentFile(ctx, ref.FileID)
		if err != nil {
			siloProblem(w, http.StatusNotFound, "not_found", "This file is no longer available.")
			return
		}
		if a.cfg.KidsMode && !a.kidsFileAllowed(ctx, file) {
			siloProblem(w, http.StatusNotFound, "not_found", "This title is not available.")
			return
		}
		view = s.fileView(ctx, a, file, ref.Kind, resolved, ref.Season, ref.Episode)
	}
	audioPlace := 0
	if place, ok := siloTrackPlace(body.AudioTrackID, body.AudioTrackIndex, "audio"); ok && place >= 0 {
		audioPlace = place
	}
	if len(view.AudioTracks) > 0 && audioPlace >= len(view.AudioTracks) {
		audioPlace = 0
	}
	subtitlePlace := -1
	hasSubtitle := false
	if place, ok := siloTrackPlace(body.SubtitleTrackID, body.SubtitleTrackIndex, "subtitle"); ok && place >= 0 && place < len(view.Probe.Subtitle) {
		subtitlePlace = place
		hasSubtitle = true
	}
	startPos := 0.0
	if body.StartPosition != nil {
		startPos = *body.StartPosition
	}
	now := time.Now()
	session := &siloSession{
		ID: siloUUID(), ViewerKey: siloViewerKey(v), ProfileID: siloProfileID(v),
		InstallationID: s.installationID(v), AttemptID: body.PlaybackAttemptID,
		File: file, FileRef: ref, View: view, Addon: a, Position: startPos,
		AudioPlace: audioPlace, SubtitlePlace: subtitlePlace, HasSubtitle: hasSubtitle,
		PreparedRaw: preparedRaw, UsenetInfo: usenetInfo,
		ContentID:   siloContentIDForRef(siloContentRef{Kind: ref.Kind, IMDb: ref.IMDb, Season: ref.Season, Episode: ref.Episode}),
		RequestedID: body.FileID, Duration: view.Duration,
		CreatedAt: now, LastActive: now,
	}
	if body.StartPosition == nil {
		if progress, ok := s.progressEntry(siloViewerKey(v), session.ContentID); ok && !progress.Played && progress.Position > 0 {
			session.Position = progress.Position
		}
	}
	if session.Position < 0 {
		session.Position = 0
	}
	decision := s.buildDecision(session)
	s.mu.Lock()
	if len(s.sessions) >= 256 {
		for id, old := range s.sessions {
			if time.Since(old.LastActive) > 2*time.Hour {
				delete(s.sessions, id)
			}
		}
	}
	if len(s.sessions) >= 512 {
		var oldestID string
		var oldestAt time.Time
		for id, old := range s.sessions {
			if oldestID == "" || old.LastActive.Before(oldestAt) {
				oldestID, oldestAt = id, old.LastActive
			}
		}
		if oldestID != "" {
			delete(s.sessions, oldestID)
		}
	}
	s.sessions[session.ID] = session
	s.mu.Unlock()
	writeSiloJSON(w, http.StatusCreated, decision)
}

func (s *siloServer) prepareSiloUsenet(ctx context.Context, a *addon, id string) (string, choiceInfo, error) {
	info := a.usenet.choice(id)
	selected := info
	if info.target.Kind == "" {
		return "", info, errors.New("The chosen release has expired. Refresh the title and pick again.")
	}
	reused := false
	raw := ""
	if info.seasonPack {
		raw, reused = a.usenet.packedEpisode(info)
	} else {
		raw, reused = a.usenet.preparedFor(info.title)
		if reused && !a.usenet.validPrepared(raw) {
			a.usenet.evictPrepared(info.title)
			raw, reused = "", false
		}
	}
	if reused && info.measured && !measuredUpload(info.measuredPath, raw, info.seasonPack) {
		raw, reused = "", false
	}
	if reused && a.usenet.sourceUnhealthy(ctx, raw) {
		a.usenet.markUnhealthyChoice(id, raw, info)
		raw, reused = "", false
	}
	prepared := false
	var prepErr error
	if !reused {
		raw, prepErr = a.usenet.prepare(ctx, id)
		if prepErr == nil && a.usenet.sourceUnhealthy(ctx, raw) {
			a.usenet.markUnhealthyChoice(id, raw, info)
			a.usenet.hideCorruptedUpload(raw, info)
			raw, prepErr = "", errDeadRelease
		}
		if prepErr == nil {
			prepared = true
		} else if fallback, actual, ok := a.usenet.tryFallback(ctx, id, prepErr); ok {
			logf("Usenet release unavailable; using exact-target fallback from %s", actual.indexer)
			raw, info = fallback, actual
			prepared = true
		} else {
			if blockablePrepareError(prepErr) {
				a.usenet.blockRelease(info.healthKey, info.indexer, info.title)
			}
			return "", info, prepErr
		}
	}
	if !reused {
		if prepErr == nil {
			a.usenet.markReleaseHealthy(info.healthKey)
		} else if blockablePrepareError(prepErr) {
			a.usenet.blockRelease(selected.healthKey, selected.indexer, selected.title)
		}
	}
	if !a.usenet.validPreparedSyntax(raw) {
		return "", info, errors.New("The source cannot be played right now. Choose another source.")
	}
	if prepared {
		if info.seasonPack {
			a.usenet.rememberPack(info, raw)
		} else {
			a.usenet.rememberPrepared(raw, info.title)
		}
	}
	a.usenet.recordPlayback(info)
	return raw, info, nil
}

func (s *siloServer) handleStream(w http.ResponseWriter, r *http.Request, v Viewer) {
	session, ok := s.sessionFor(w, r, v)
	if !ok {
		return
	}
	if _, allowed := s.siloTitleAllowed(r.Context(), session.Addon, v, session.FileRef.Kind, session.FileRef.IMDb); !allowed {
		siloProblem(w, http.StatusNotFound, "not_found", "This title is not available.")
		return
	}
	s.mu.Lock()
	session.LastActive = time.Now()
	s.mu.Unlock()
	streamW, streamR, cleanup, admitted := s.admitSiloStream(w, r, v, session)
	if !admitted {
		return
	}
	defer cleanup()
	if session.PreparedRaw != "" {
		if !session.Addon.servePreparedFromMount(streamW, streamR, session.PreparedRaw) {
			siloProblem(streamW, http.StatusBadGateway, "unavailable", "The prepared file is not readable yet.")
		}
		return
	}
	if !s.serveSiloFile(streamW, streamR, session.Addon, session.File.SourceRelative) {
		siloProblem(streamW, http.StatusNotFound, "not_found", "The media file is not readable.")
	}
}

func (s *siloServer) handleStreamSubtitle(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	siloProblem(w, http.StatusNotFound, "not_found", "External subtitle files are not served.")
}

// Keep context imported for helper symmetry when files are later served through
// a context-aware opener.
var _ = context.Background
var _ = json.Marshal
var _ = path.Base
