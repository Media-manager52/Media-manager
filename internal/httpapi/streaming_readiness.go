package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

// streamingReadinessView is one profile's readiness plus when its next night
// run happens. next_premeasure is additive and read-only: nothing in this view
// moves the schedule or starts a run.
type streamingReadinessView struct {
	stremio.StreamingReadiness
	NextPremeasure *stremio.PremeasureSchedule `json:"next_premeasure,omitempty"`
}

// readinessSchedule is the part of a readiness entry the next-run answer needs,
// read through its JSON shape so this view does not depend on the addon's
// internal report types.
type readinessSchedule struct {
	Profile    string                        `json:"profile"`
	Shield     *stremio.PlaybackShieldStatus `json:"shield"`
	Premeasure *struct {
		Running  bool   `json:"running"`
		Finished string `json:"finished"`
		Missing  int    `json:"missing"`
		Personal *struct {
			Covered int `json:"covered"`
			Films   int `json:"films"`
		} `json:"personal"`
	} `json:"premeasure"`
}

func (server *Server) streamingReadiness(writer http.ResponseWriter, _ *http.Request) {
	if server.stremio == nil {
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: []streamingReadinessView{}})
		return
	}
	readiness := server.stremio.Readiness()
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingReadinessViews(readiness, server.stremio.LiveSettings(), time.Now())})
}

// streamingReadinessViews adds when each profile's next night run happens and
// how much it has to do, from that profile's own configured time. It only
// reads: no run is started and the schedule is never moved.
func streamingReadinessViews(entries []stremio.StreamingReadiness, settings stremio.LiveSettings, now time.Time) []streamingReadinessView {
	views := make([]streamingReadinessView, 0, len(entries))
	if len(entries) == 0 {
		return views
	}
	var shapes []readinessSchedule
	if raw, err := json.Marshal(entries); err == nil {
		_ = json.Unmarshal(raw, &shapes)
	}
	for i, entry := range entries {
		view := streamingReadinessView{StreamingReadiness: entry}
		if i < len(shapes) {
			view.NextPremeasure = nextPremeasureSchedule(shapes[i], settings, now)
		}
		views = append(views, view)
	}
	return views
}

func nextPremeasureSchedule(shape readinessSchedule, settings stremio.LiveSettings, now time.Time) *stremio.PremeasureSchedule {
	at := settings.Profiles[shape.Profile].PremeasureAt
	if strings.TrimSpace(at) == "" {
		return nil
	}
	var shield stremio.PlaybackShieldStatus
	if shape.Shield != nil {
		shield = *shape.Shield
	}
	run := stremio.PremeasureRunInput{}
	if shape.Premeasure != nil {
		// The last night run left the titles without a ready Danish upload
		// for the next one; personal ones are part of them.
		run.Counted, run.Running, run.Waiting = true, shape.Premeasure.Running, shape.Premeasure.Missing
		if shape.Premeasure.Personal != nil {
			run.WaitingPersonal = shape.Premeasure.Personal.Films - shape.Premeasure.Personal.Covered
		}
		if finished, err := time.Parse(time.RFC3339, shape.Premeasure.Finished); err == nil {
			run.Finished = finished
		}
	}
	return stremio.NextPremeasureSchedule(now, at, run, shield)
}

type premeasureRetryInput struct {
	Profile string `json:"profile"`
	IMDb    string `json:"imdb"`
	Kind    string `json:"kind,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
}

func (server *Server) premeasureTonight(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	result, err := server.stremio.PremeasureTonight(request.Context())
	switch {
	case errors.Is(err, stremio.ErrPremeasureBusy):
		writeError(writer, http.StatusConflict, "premeasure_busy", "another premeasure run is busy")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "premeasure_failed", "tonight's titles could not be queued now")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
	}
}

func (server *Server) retryPremeasure(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input premeasureRetryInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || strings.TrimSpace(input.Profile) == "" || strings.TrimSpace(input.IMDb) == "" {
		writeError(writer, http.StatusBadRequest, "invalid_request", "profile and imdb are required, with an optional kind, season and episode")
		return
	}
	result, err := server.stremio.RetryPremeasure(request.Context(), stremio.PremeasureRetryInput{
		Profile: input.Profile, IMDb: input.IMDb, Kind: input.Kind, Season: input.Season, Episode: input.Episode,
	})
	switch {
	case errors.Is(err, stremio.ErrPremeasureBusy):
		writeError(writer, http.StatusConflict, "premeasure_busy", "another premeasure run is busy")
	case errors.Is(err, stremio.ErrPremeasureProfile):
		writeError(writer, http.StatusNotFound, "not_found", "unknown streaming profile")
	case errors.Is(err, stremio.ErrPremeasureTarget):
		writeError(writer, http.StatusBadRequest, "invalid_request", "the title fields do not describe one catalog title")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "premeasure_failed", "the title could not be tried now")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
	}
}

func (server *Server) streamingInsights(writer http.ResponseWriter, request *http.Request) {
	insights, err := server.store.MeasurementInsights(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load measured insights")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: insights})
}
