package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type tmdbStatusError struct{ status int }

func (e tmdbStatusError) Error() string { return fmt.Sprintf("TMDB returned HTTP %d", e.status) }

// tmdbGet is getJSON with the status kept, so a 404 (TMDB has no such show)
// is an answer and not a failure.
func (a *addon) tmdbGet(ctx context.Context, endpoint string, into any) error {
	r := a.tmdb
	if r == nil {
		return errors.New("TMDB is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+endpoint, nil)
	if err != nil {
		return err
	}
	response, err := r.do(req)
	if err != nil {
		return fmt.Errorf("TMDB is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return tmdbStatusError{response.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(into)
}

func isTMDBNotFound(err error) bool {
	var status tmdbStatusError
	return errors.As(err, &status) && status.status == http.StatusNotFound
}

type tmdbEpisode struct {
	Season   int    `json:"season_number"`
	Episode  int    `json:"episode_number"`
	Name     string `json:"name"`
	AirDate  string `json:"air_date"`
	Overview string `json:"overview"`
}

func (e *tmdbEpisode) aired() *airedEpisode {
	if e == nil || e.Season <= 0 || e.Episode <= 0 {
		return nil
	}
	if _, ok := parseAirDate(e.AirDate); !ok {
		return nil // an episode without a date is "TBA"
	}
	return &airedEpisode{Season: e.Season, Episode: e.Episode, Name: strings.TrimSpace(e.Name), AirDate: e.AirDate, Overview: strings.TrimSpace(e.Overview)}
}

// snapshotIMDbID reports whether a snapshot id looks like an IMDb id ("tt"
// followed by digits). Snapshot ids come from the owner's catalogs as-is and
// are not necessarily full IMDb ids; imdbPattern stays the stricter check for
// ids TMDB returns.
func snapshotIMDbID(id string) bool {
	if !strings.HasPrefix(id, "tt") || len(id) < 3 {
		return false
	}
	for _, character := range id[2:] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// fetchShowSchedule reads one show from TMDB. A show TMDB does not know
// comes back empty without an error: it is an answer, checked again weekly.
func (a *addon) fetchShowSchedule(ctx context.Context, id string, tmdbID int) (showSchedule, error) {
	if tmdbID == 0 {
		if rest, ok := strings.CutPrefix(id, tmdbIDPrefix); ok {
			tmdbID, _ = strconv.Atoi(rest)
		} else if snapshotIMDbID(id) {
			var found struct {
				Shows []struct {
					ID int `json:"id"`
				} `json:"tv_results"`
			}
			if err := a.tmdbGet(ctx, "/find/"+url.PathEscape(id)+"?external_source=imdb_id", &found); err != nil && !isTMDBNotFound(err) {
				return showSchedule{}, err
			}
			if len(found.Shows) > 0 {
				tmdbID = found.Shows[0].ID
			}
		}
	}
	if tmdbID <= 0 {
		return showSchedule{}, nil
	}
	var show struct {
		Status   string       `json:"status"`
		Backdrop string       `json:"backdrop_path"`
		Last     *tmdbEpisode `json:"last_episode_to_air"`
		Next     *tmdbEpisode `json:"next_episode_to_air"`
	}
	err := a.tmdbGet(ctx, "/tv/"+strconv.Itoa(tmdbID)+"?language="+tmdbEpisodeLanguage, &show)
	if isTMDBNotFound(err) {
		return showSchedule{}, nil
	}
	if err != nil {
		return showSchedule{}, err
	}
	out := showSchedule{TMDBID: tmdbID, Status: show.Status, Last: show.Last.aired(), Next: show.Next.aired()}
	if strings.HasPrefix(show.Backdrop, "/") {
		out.Backdrop = tmdbImageBase + show.Backdrop
	}
	return out, nil
}
