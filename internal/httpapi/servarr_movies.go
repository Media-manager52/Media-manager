package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/servarr"
)

func servarrMovie(movie postgres.ServarrMovie) servarr.Movie {
	year := 0
	if movie.Year != nil {
		year = int(*movie.Year)
	}
	tmdbID, _ := strconv.ParseInt(movie.TMDBID, 10, 64)
	return servarr.Movie{
		ID:        servarr.SyntheticID("movie", movie.TMDBID),
		Title:     movie.Title,
		TMDBID:    tmdbID,
		Year:      year,
		TitleSlug: servarr.Slug(movie.Title),
		Monitored: true,
		HasFile:   movie.HasFile,
		Tags:      []servarr.Tag{},
	}
}

func (server *Server) servarrMovies(writer http.ResponseWriter, request *http.Request) {
	if tmdbID := strings.TrimSpace(request.URL.Query().Get("tmdbId")); tmdbID != "" {
		movie, err := server.store.ServarrMovieByTMDB(request.Context(), tmdbID, servarrEdition(request))
		if errors.Is(err, postgres.ErrNotFound) {
			writeJSON(writer, http.StatusOK, []servarr.Movie{})
			return
		}
		if err != nil {
			writeError(writer, http.StatusInternalServerError, "internal_error", "could not load movie")
			return
		}
		writeJSON(writer, http.StatusOK, []servarr.Movie{servarrMovie(movie)})
		return
	}
	movies, err := server.store.ListServarrMovies(request.Context(), servarrEdition(request))
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load movies")
		return
	}
	result := make([]servarr.Movie, 0, len(movies))
	for _, movie := range movies {
		result = append(result, servarrMovie(movie))
	}
	writeJSON(writer, http.StatusOK, result)
}

func (server *Server) servarrMovieLookup(writer http.ResponseWriter, request *http.Request) {
	term := strings.TrimSpace(request.URL.Query().Get("term"))
	tmdbID, found := strings.CutPrefix(term, "tmdb:")
	tmdbID = strings.TrimSpace(tmdbID)
	if !found || tmdbID == "" {
		writeJSON(writer, http.StatusOK, []servarr.Movie{})
		return
	}
	movie, err := server.store.ServarrMovieByTMDB(request.Context(), tmdbID, servarrEdition(request))
	if errors.Is(err, postgres.ErrNotFound) {
		number, _ := strconv.ParseInt(tmdbID, 10, 64)
		writeJSON(writer, http.StatusOK, []servarr.Movie{{ID: 0, TMDBID: number, Monitored: false, HasFile: false, Tags: []servarr.Tag{}}})
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load movie")
		return
	}
	writeJSON(writer, http.StatusOK, []servarr.Movie{servarrMovie(movie)})
}

func (server *Server) servarrMovieByID(writer http.ResponseWriter, request *http.Request) {
	id, err := strconv.Atoi(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "movie id is invalid")
		return
	}
	movies, err := server.store.ListServarrMovies(request.Context(), servarrEdition(request))
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "internal_error", "could not load movies")
		return
	}
	for _, movie := range movies {
		if result := servarrMovie(movie); result.ID == id {
			writeJSON(writer, http.StatusOK, result)
			return
		}
	}
	writeError(writer, http.StatusNotFound, "not_found", "movie not found")
}

// servarrAddMovie acknowledges Seerr's add. Media Manager deliberately does not
// create a second catalog row here: Seerr has already persisted the request
// (including the chosen root folder and quality profile), and the existing
// Seerr intake turns that request into the workflow. The returned id only has
// to be stable for Seerr's own bookkeeping.
func (server *Server) servarrAddMovie(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TMDBID           int64  `json:"tmdbId"`
		Title            string `json:"title"`
		Year             int    `json:"year"`
		QualityProfileID int    `json:"qualityProfileId"`
		RootFolderPath   string `json:"rootFolderPath"`
	}
	if err := decodeServarrJSON(request, &body, 256<<10); err != nil || body.TMDBID <= 0 {
		writeError(writer, http.StatusBadRequest, "invalid_request", "movie body is invalid")
		return
	}
	value := strconv.FormatInt(body.TMDBID, 10)
	writeJSON(writer, http.StatusCreated, servarr.Movie{
		ID:               servarr.SyntheticID("movie", value),
		Title:            body.Title,
		TMDBID:           body.TMDBID,
		Year:             body.Year,
		TitleSlug:        servarr.Slug(body.Title),
		Monitored:        true,
		HasFile:          false,
		QualityProfileID: body.QualityProfileID,
		RootFolderPath:   body.RootFolderPath,
		Tags:             []servarr.Tag{},
	})
}

func (server *Server) servarrUpdateMovie(writer http.ResponseWriter, request *http.Request) {
	var body map[string]any
	if err := decodeServarrJSON(request, &body, 256<<10); err != nil || body == nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "movie body is invalid")
		return
	}
	body["monitored"] = true
	writeJSON(writer, http.StatusOK, body)
}

func (server *Server) servarrDeleteMovie(writer http.ResponseWriter, request *http.Request) {
	// Removal is reconciled through the Seerr request itself; there is no *arr
	// library row to delete.
	writeJSON(writer, http.StatusOK, map[string]any{})
}
