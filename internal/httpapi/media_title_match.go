package httpapi

import (
	"net/http"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

const (
	maxTitleMatchBatch     = 50
	maxTitleGuessRuneCount = 200
)

type mediaTitleGuessInput struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
}

type mediaTitleMatchInput struct {
	Kind    catalog.MediaKind      `json:"kind"`
	Guesses []mediaTitleGuessInput `json:"guesses"`
}

// matchMediaTitles answers, for one bounded batch of filename title guesses,
// which exact active library titles they belong to. The adoption review calls
// it once per page of visible rows instead of searching the library per row.
func (server *Server) matchMediaTitles(writer http.ResponseWriter, request *http.Request) {
	var input mediaTitleMatchInput
	if err := decodeJSON(request, &input, 128<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "request body is invalid")
		return
	}
	if input.Kind != catalog.KindMovie && input.Kind != catalog.KindSeries {
		writeError(writer, http.StatusBadRequest, "invalid_kind", "kind must be movie or series")
		return
	}
	if len(input.Guesses) == 0 || len(input.Guesses) > maxTitleMatchBatch {
		writeError(writer, http.StatusBadRequest, "invalid_guesses", "provide between 1 and 50 title guesses")
		return
	}
	guesses := make([]postgres.MediaTitleGuess, 0, len(input.Guesses))
	for _, guess := range input.Guesses {
		title := strings.TrimSpace(guess.Title)
		if title == "" || len([]rune(title)) > maxTitleGuessRuneCount {
			writeError(writer, http.StatusBadRequest, "invalid_guesses", "each title guess must contain 1 to 200 characters")
			return
		}
		if guess.Year != 0 && (guess.Year < 1800 || guess.Year > 9999) {
			writeError(writer, http.StatusBadRequest, "invalid_guesses", "each title guess year must be between 1800 and 9999")
			return
		}
		guesses = append(guesses, postgres.MediaTitleGuess{Title: title, Year: guess.Year})
	}
	matches, err := server.store.MatchMediaTitles(request.Context(), input.Kind, guesses)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not match library titles")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: matches})
}
