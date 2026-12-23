package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// cinemeta resolves Stremio's IMDb IDs to a title, year and TMDB ID. It is the
// same metadata source Stremio itself uses for tt IDs.
type cinemeta struct {
	base   string
	client *http.Client
}

type cinemetaMeta struct {
	Name string `json:"name"`
	Year string `json:"year"`
	// ReleaseInfo carries the year when "year" is missing, as on new IMDb
	// entries such as UFC Fight Night: Oliveira vs. Gamrot.
	ReleaseInfo string `json:"releaseInfo"`
	Poster      string `json:"poster"`
	MovieDBID   int64  `json:"moviedb_id"`
	// original is set by the TMDB resolver when Name is a Nordic title's
	// original name rather than TMDB's English one.
	original bool
	// englishName and originalLanguage are set by the TMDB resolver.
	englishName, originalLanguage string
}

func (c cinemeta) Meta(ctx context.Context, kind, imdb string) (cinemetaMeta, error) {
	endpoint := strings.TrimRight(c.base, "/") + "/meta/" + url.PathEscape(kind) + "/" + url.PathEscape(imdb) + ".json"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return cinemetaMeta{}, err
	}
	// Cinemeta's edge rejects requests without a client User-Agent.
	request.Header.Set("User-Agent", "Stremio/1.0")
	response, err := c.client.Do(request)
	if err != nil {
		return cinemetaMeta{}, fmt.Errorf("Cinemeta is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return cinemetaMeta{}, fmt.Errorf("Cinemeta returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Meta *cinemetaMeta `json:"meta"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&envelope); err != nil {
		return cinemetaMeta{}, fmt.Errorf("Cinemeta returned invalid JSON: %w", err)
	}
	if envelope.Meta == nil || envelope.Meta.Name == "" {
		return cinemetaMeta{}, fmt.Errorf("Cinemeta has no entry for %s", imdb)
	}
	return *envelope.Meta, nil
}

// FirstYear reads the start year from values such as "1999" or "2003–2020".
func (meta cinemetaMeta) FirstYear() int {
	for _, value := range []string{meta.Year, meta.ReleaseInfo} {
		if len(value) >= 4 {
			if year, err := strconv.Atoi(value[:4]); err == nil {
				return year
			}
		}
	}
	return 0
}
