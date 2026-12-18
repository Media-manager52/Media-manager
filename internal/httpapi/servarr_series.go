package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/servarr"
)

func servarrSeries(series postgres.ServarrSeries) servarr.Series {
	year := 0
	if series.Year != nil {
		year = int(*series.Year)
	}
	tvdbID, _ := strconv.ParseInt(series.TVDBID, 10, 64)
	seasons := make([]servarr.SeriesSeason, 0, len(series.Seasons))
	for _, season := range series.Seasons {
		seasons = append(seasons, servarr.SeriesSeason{
			SeasonNumber: int(season.Number),
			Monitored:    season.Monitored,
			Statistics: servarr.SeasonStatistics{
				EpisodeFileCount:  season.EpisodeFiles,
				EpisodeCount:      season.TotalEpisodes,
				TotalEpisodeCount: season.TotalEpisodes,
			},
		})
	}
	return servarr.Series{
		ID:           servarr.SyntheticID("series", series.TVDBID),
		Title:        series.Title,
		TVDBID:       tvdbID,
		Year:         year,
		TitleSlug:    servarr.Slug(series.Title),
		Monitored:    true,
		SeasonFolder: true,
		Seasons:      seasons,
		Tags:         []servarr.Tag{},
	}
}

func (server *Server) servarrSeries(writer http.ResponseWriter, request *http.Request) {
	if tvdbID := strings.TrimSpace(request.URL.Query().Get("tvdbId")); tvdbID != "" {
		series, err := server.store.ServarrSeriesByTVDB(request.Context(), tvdbID, servarrEdition(request))
		if errors.Is(err, postgres.ErrNotFound) {
			writeJSON(writer, http.StatusOK, []servarr.Series{})
			return
		}
		if err != nil {
			writeError(writer, http.StatusInternalServerError, "internal_error", "could not load series")
			return
		}
		writeJSON(writer, http.StatusOK, []servarr.Series{servarrSeries(series)})
		return
	}
	series, err := server.store.ListServarrSeries(request.Context(), servarrEdition(request))
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load series")
		return
	}
	result := make([]servarr.Series, 0, len(series))
	for _, item := range series {
		result = append(result, servarrSeries(item))
	}
	writeJSON(writer, http.StatusOK, result)
}

func (server *Server) servarrSeriesLookup(writer http.ResponseWriter, request *http.Request) {
	term := strings.TrimSpace(request.URL.Query().Get("term"))
	tvdbID, found := strings.CutPrefix(term, "tvdb:")
	tvdbID = strings.TrimSpace(tvdbID)
	if !found || tvdbID == "" {
		writeJSON(writer, http.StatusOK, []servarr.Series{})
		return
	}
	series, err := server.store.ServarrSeriesByTVDB(request.Context(), tvdbID, servarrEdition(request))
	if errors.Is(err, postgres.ErrNotFound) {
		number, _ := strconv.ParseInt(tvdbID, 10, 64)
		writeJSON(writer, http.StatusOK, []servarr.Series{{ID: 0, TVDBID: number, Monitored: false, Seasons: []servarr.SeriesSeason{}, Tags: []servarr.Tag{}}})
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load series")
		return
	}
	writeJSON(writer, http.StatusOK, []servarr.Series{servarrSeries(series)})
}

func (server *Server) servarrSeriesByID(writer http.ResponseWriter, request *http.Request) {
	id, err := strconv.Atoi(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "series id is invalid")
		return
	}
	series, err := server.store.ListServarrSeries(request.Context(), servarrEdition(request))
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load series")
		return
	}
	for _, item := range series {
		if result := servarrSeries(item); result.ID == id {
			writeJSON(writer, http.StatusOK, result)
			return
		}
	}
	writeError(writer, http.StatusNotFound, "not_found", "series not found")
}

func (server *Server) servarrAddSeries(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TVDBID            int64  `json:"tvdbId"`
		Title             string `json:"title"`
		QualityProfileID  int    `json:"qualityProfileId"`
		LanguageProfileID int    `json:"languageProfileId"`
		RootFolderPath    string `json:"rootFolderPath"`
	}
	if err := decodeServarrJSON(request, &body, 256<<10); err != nil || body.TVDBID <= 0 {
		writeError(writer, http.StatusBadRequest, "invalid_request", "series body is invalid")
		return
	}
	value := strconv.FormatInt(body.TVDBID, 10)
	writeJSON(writer, http.StatusCreated, servarr.Series{
		ID:                servarr.SyntheticID("series", value),
		Title:             body.Title,
		TVDBID:            body.TVDBID,
		TitleSlug:         servarr.Slug(body.Title),
		Monitored:         true,
		SeasonFolder:      true,
		QualityProfileID:  body.QualityProfileID,
		LanguageProfileID: body.LanguageProfileID,
		RootFolderPath:    body.RootFolderPath,
		Seasons:           []servarr.SeriesSeason{},
		Tags:              []servarr.Tag{},
	})
}

func (server *Server) servarrUpdateSeries(writer http.ResponseWriter, request *http.Request) {
	var body map[string]any
	if err := decodeServarrJSON(request, &body, 256<<10); err != nil || body == nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "series body is invalid")
		return
	}
	body["monitored"] = true
	writeJSON(writer, http.StatusOK, body)
}

func (server *Server) servarrDeleteSeries(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{})
}

// servarrEpisodes returns no synthetic episodes: Seerr only uses the episode
// list to re-monitor seasons on an existing series, and Media Manager's intake
// already knows the exact expected episodes from the Seerr request.
func (server *Server) servarrEpisodes(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, []servarr.Episode{})
}

func (server *Server) servarrMonitorEpisodes(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, []servarr.Episode{})
}

func (server *Server) servarrLanguageProfiles(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, []servarr.LanguageProfile{{ID: 1, Name: "English"}})
}
