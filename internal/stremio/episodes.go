package stremio

// "Nye afsnit" and "Kommende afsnit": episode rows built the way the owner's
// Plex gateway builds them. Per show, TMDB's
// /tv/{id} gives the last aired and the next announced episode; shows that
// still run are checked daily, the rest weekly, failures again after an hour.
// "Nye afsnit" lists shows with an episode aired in the last days (newest
// first), "Kommende afsnit" each show's next episode (soonest first). A Nuvio
// card shows a series, not an episode, so the air date and episode number go
// in releaseInfo, which Nuvio prints under the poster ("I morgen · S2 E5").
//
// The shows are the series of the snapshot libraries that have an episode
// row. The schedule is kept in memory and saved to the state directory, so a
// restart does not ask TMDB about every show again.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Europe/Copenhagen in a container without zoneinfo
)

const (
	episodesNew      = "new"
	episodesUpcoming = "upcoming"
	// The combined home rows: every series library with episode rows.
	newEpisodesRowID      = "new-episodes"
	upcomingEpisodesRowID = "upcoming-episodes"

	episodeActiveWindow = 120 * 24 * time.Hour
	// TMDB often adds the next episode on the day itself (the julekalendere
	// list one day at a time), so running shows are asked every few hours.
	episodeActiveStale = 3 * time.Hour
	// A show whose "next" episode has aired is asked again after an hour,
	// so Kommende afsnit gets the episode after it.
	episodeAiredStale  = time.Hour
	episodeIdleStale   = 7 * 24 * time.Hour
	episodeFailedRetry = time.Hour
	// A pass stops after this many failures in a row (TMDB or the network
	// is down) instead of marking every show failed.
	episodeMaxFailures  = 5
	episodeRefreshEvery = 15 * time.Minute
)

// tmdbEpisodeLanguage asks TMDB for Danish episode titles and overviews.
const tmdbEpisodeLanguage = "da-DK"

type airedEpisode struct {
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Name     string `json:"name,omitempty"`
	AirDate  string `json:"air_date"`
	Overview string `json:"overview,omitempty"`
}

type showSchedule struct {
	TMDBID    int           `json:"tmdb_id,omitempty"`
	Status    string        `json:"status,omitempty"`
	Backdrop  string        `json:"backdrop,omitempty"`
	Last      *airedEpisode `json:"last,omitempty"`
	Next      *airedEpisode `json:"next,omitempty"`
	CheckedAt time.Time     `json:"checked_at"`
	Error     string        `json:"error,omitempty"`
}

type episodeSchedule struct {
	mu    sync.RWMutex
	shows map[string]showSchedule // by snapshot id (IMDb or tmdb:N)
	path  string
	pace  time.Duration
	now   func() time.Time
}

func newEpisodeSchedule(stateDir string) *episodeSchedule {
	s := &episodeSchedule{shows: map[string]showSchedule{}, pace: 300 * time.Millisecond, now: time.Now}
	if stateDir == "" {
		return s
	}
	s.path = filepath.Join(stateDir, "episode-schedule.json")
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("episodes: %v", err)
		}
		return s
	}
	if err := json.Unmarshal(raw, &s.shows); err != nil {
		logf("episodes: ignoring %s: %v", s.path, err)
		s.shows = map[string]showSchedule{}
	}
	return s
}

func (s *episodeSchedule) save() {
	if s.path == "" {
		return
	}
	s.mu.RLock()
	raw, err := json.Marshal(s.shows)
	s.mu.RUnlock()
	if err == nil {
		tmp := s.path + ".tmp"
		if err = os.WriteFile(tmp, raw, 0o600); err == nil {
			err = os.Rename(tmp, s.path)
		}
	}
	if err != nil {
		logf("episodes: save: %v", err)
	}
}

func (s *episodeSchedule) get(id string) (showSchedule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	show, ok := s.shows[id]
	return show, ok
}

// copenhagen is the owner's calendar: "I dag" means today in Denmark.
var copenhagen = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Copenhagen"); err == nil {
		return loc
	}
	return time.Local
}()

func (s *episodeSchedule) today() time.Time {
	now := s.now().In(copenhagen)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func parseAirDate(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	return day, err == nil
}

// due reports whether a show should be asked about again: never checked
// first, failed ones after an hour, running ones daily, the rest weekly.
func (s *episodeSchedule) due(show showSchedule, known bool) bool {
	if !known || show.CheckedAt.IsZero() {
		return true
	}
	age := s.now().Sub(show.CheckedAt)
	if show.Error != "" {
		return age >= episodeFailedRetry
	}
	if show.Next != nil {
		if day, ok := parseAirDate(show.Next.AirDate); ok && !day.After(s.today()) {
			return age >= episodeAiredStale
		}
	}
	if show.active(s.today()) {
		return age >= episodeActiveStale
	}
	return age >= episodeIdleStale
}

func (show showSchedule) active(today time.Time) bool {
	switch show.Status {
	case "Returning Series", "In Production", "Planned", "Pilot":
		return true
	}
	if show.Next != nil {
		return true
	}
	if show.Last != nil {
		if day, ok := parseAirDate(show.Last.AirDate); ok && today.Sub(day) <= episodeActiveWindow {
			return true
		}
	}
	return false
}

// latest is the newest aired episode: the next one counts once its day has
// passed, so a show stays right between two daily checks. A Danish (Nordic)
// show's episode counts on its air date: it is out in Denmark that day (the
// julekalendere on 1 December). An American air date is US evening, so it
// is out in Denmark the day after.
func (show showSchedule) latest(today time.Time, sameDay bool) *airedEpisode {
	if show.Next != nil {
		if day, ok := parseAirDate(show.Next.AirDate); ok && (day.Before(today) || sameDay && day.Equal(today)) {
			return show.Next
		}
	}
	if show.Last != nil {
		if day, ok := parseAirDate(show.Last.AirDate); ok && !day.After(today) {
			return show.Last
		}
	}
	return nil
}

// upcoming is the next announced episode with a real date from today on;
// for a Danish show from tomorrow on, since today's is already out.
func (show showSchedule) upcoming(today time.Time, sameDay bool) *airedEpisode {
	if show.Next == nil {
		return nil
	}
	if day, ok := parseAirDate(show.Next.AirDate); ok && day.After(today) || ok && !sameDay && day.Equal(today) {
		return show.Next
	}
	return nil
}

// airsSameDay: Nordic shows are out in Denmark on their air date.
func airsSameDay(item catalogSnapshotItem) bool {
	return nordicLanguages[strings.ToLower(strings.TrimSpace(item.Language))]
}

// episodeShows lists the series behind the libraries' episode rows, each
// once, in library and row order. library "" means every such library.
func (a *addon) episodeShows(library string) []catalogSnapshotItem {
	snapshot := a.currentSnapshot()
	if snapshot == nil || a.cat() == nil {
		return nil
	}
	withEpisodes := map[string]bool{}
	for _, def := range a.cat().defs {
		if def.Episodes != "" && (library == "" || def.Library == library) {
			withEpisodes[def.Library] = true
		}
	}
	seen := map[string]bool{}
	out := []catalogSnapshotItem{}
	for _, lib := range a.cat().Libraries() {
		if !withEpisodes[lib.ID] || lib.Type != "series" {
			continue
		}
		for _, row := range lib.Rows {
			for _, item := range snapshot.Catalogs[row] {
				if item.ID == "" || seen[item.ID] || (item.Type != "" && item.Type != "series") || a.skipEpisodes(item) {
					continue
				}
				seen[item.ID] = true
				out = append(out, item)
			}
		}
	}
	return out
}

// episodeSkipGenres are the TMDB genres of shows with an episode nearly
// every day (talk shows, news, soaps) and, on the main profile, of
// children's programmes. They would fill both rows and push the series the
// rows are for out of sight. The kids profile's rows are for kids' series.
var episodeSkipGenres = map[string]bool{"talk": true, "news": true, "soap": true, "kids": true}

// nordicLanguages keep their reality shows (Robinson, Den store bagedyst) in
// the main profile's episode rows; foreign reality (The Voice, WWE Raw) goes.
var nordicLanguages = map[string]bool{"da": true, "sv": true, "no": true, "nb": true, "nn": true}

func (a *addon) skipEpisodes(item catalogSnapshotItem) bool {
	if a.cat() != nil && a.cat().episodesExclude[item.ID] {
		return true
	}
	return dailyShow(item, a.cfg.KidsMode)
}

func dailyShow(item catalogSnapshotItem, kids bool) bool {
	has := map[string]bool{}
	for _, genre := range item.Genres {
		genre = strings.ToLower(strings.TrimSpace(genre))
		if episodeSkipGenres[genre] && !(kids && genre == "kids") {
			return true
		}
		has[genre] = true
	}
	if kids {
		return false
	}
	// Cartoons for children (SpongeBob, Phineas and Ferb) on the main profile.
	if has["animation"] && has["family"] {
		return true
	}
	language := strings.ToLower(strings.TrimSpace(item.Language))
	return has["reality"] && language != "" && !nordicLanguages[language]
}

func (a *addon) episodeRowsEnabled() bool {
	return a.episodes != nil && a.tmdb != nil && len(a.episodeShows("")) > 0
}

func episodeRefreshLog(checked, failed int) string {
	if failed > 0 {
		return fmt.Sprintf("episodes: checked %d shows on TMDB (%d failed)", checked, failed)
	}
	return fmt.Sprintf("episodes: checked %d shows on TMDB", checked)
}

// runEpisodeSchedule refreshes the due shows now and every 15 minutes.
func (a *addon) runEpisodeSchedule(ctx context.Context) {
	if a.episodes == nil {
		return
	}
	for {
		if a.episodeRowsEnabled() {
			checked, failed, err := a.refreshEpisodes(ctx)
			switch {
			case err != nil && ctx.Err() == nil:
				logf("episodes: %v", err)
			case checked > 0:
				logf("%s", episodeRefreshLog(checked, failed))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(episodeRefreshEvery):
		}
	}
}

// refreshEpisodes asks TMDB about every due show, paced.
func (a *addon) refreshEpisodes(ctx context.Context) (checked, failed int, err error) {
	s := a.episodes
	shows := a.episodeShows("")
	defer func() {
		if checked > 0 {
			s.prune(shows)
			s.save()
		}
	}()
	streak := 0
	for _, item := range shows {
		previous, known := s.get(item.ID)
		if !s.due(previous, known) {
			continue
		}
		if checked > 0 && s.pace > 0 {
			select {
			case <-ctx.Done():
				return checked, failed, ctx.Err()
			case <-time.After(s.pace):
			}
		}
		show, fetchErr := a.fetchShowSchedule(ctx, item.ID, previous.TMDBID)
		if ctx.Err() != nil {
			return checked, failed, ctx.Err()
		}
		checked++
		show.CheckedAt = s.now()
		if fetchErr != nil {
			failed++
			streak++
			// Keep what was known; only the error and the check time change.
			previous.CheckedAt, previous.Error = show.CheckedAt, fetchErr.Error()
			show = previous
		} else {
			streak = 0
		}
		s.mu.Lock()
		s.shows[item.ID] = show
		s.mu.Unlock()
		if checked%50 == 0 {
			s.save()
		}
		if streak >= episodeMaxFailures {
			return checked, failed, fmt.Errorf("stopped after %d failures in a row (TMDB unreachable?): %v", streak, fetchErr)
		}
	}
	return checked, failed, nil
}

// prune forgets shows no library lists any more.
func (s *episodeSchedule) prune(shows []catalogSnapshotItem) {
	keep := make(map[string]bool, len(shows))
	for _, item := range shows {
		keep[item.ID] = true
	}
	s.mu.Lock()
	for id := range s.shows {
		if !keep[id] {
			delete(s.shows, id)
		}
	}
	s.mu.Unlock()
}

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

var (
	daWeekdays = []string{"Søn.", "Man.", "Tir.", "Ons.", "Tor.", "Fre.", "Lør."}
	daMonths   = []string{"jan.", "feb.", "mar.", "apr.", "maj", "jun.", "jul.", "aug.", "sep.", "okt.", "nov.", "dec."}
	// Episode titles that say nothing beyond the number.
	genericEpisodeTitle = regexp.MustCompile(`(?i)^(episode|afsnit|episodio|folge|aflevering|avsnitt|jakso)\s*\d+$|^(tba|tbd|tbc)$`)
)

// airLabel renders an air date relative to today the way the Plex rows do:
// "I dag", "I morgen", "I går", else "Søn. 11. okt." (year added outside
// the current one).
func airLabel(air string, today time.Time) string {
	day, ok := parseAirDate(air)
	if !ok {
		return ""
	}
	switch int(day.Sub(today).Hours() / 24) {
	case 0:
		return "I dag"
	case 1:
		return "I morgen"
	case -1:
		return "I går"
	}
	label := fmt.Sprintf("%s %d. %s", daWeekdays[day.Weekday()], day.Day(), daMonths[day.Month()-1])
	if day.Year() != today.Year() {
		label += fmt.Sprintf(" %d", day.Year())
	}
	return label
}

func episodeCode(e *airedEpisode) string { return fmt.Sprintf("S%d E%d", e.Season, e.Episode) }

func episodeTitle(e *airedEpisode) string {
	if e.Name == "" || genericEpisodeTitle.MatchString(e.Name) {
		return ""
	}
	return e.Name
}

type episodeCard struct {
	item    catalogSnapshotItem
	show    showSchedule
	episode *airedEpisode
	day     time.Time
}

// episodeCards lists the row's shows: "new" ones aired in the last days,
// newest first; "upcoming" ones in the coming days, soonest first.
func (a *addon) episodeCards(library, mode string, days int) []episodeCard {
	if a.episodes == nil {
		return nil
	}
	today := a.episodes.today()
	cards := []episodeCard{}
	for _, item := range a.episodeShows(library) {
		show, ok := a.episodes.get(item.ID)
		if !ok {
			continue
		}
		var episode *airedEpisode
		if mode == episodesNew {
			episode = show.latest(today, airsSameDay(item))
		} else {
			episode = show.upcoming(today, airsSameDay(item))
		}
		if episode == nil {
			continue
		}
		day, _ := parseAirDate(episode.AirDate)
		distance := day.Sub(today)
		if distance < 0 {
			distance = -distance
		}
		if days > 0 && distance > time.Duration(days)*24*time.Hour {
			continue
		}
		cards = append(cards, episodeCard{item: item, show: show, episode: episode, day: day})
	}
	// Same day: library order, so Danish series come before English ones.
	sort.SliceStable(cards, func(i, j int) bool {
		if mode == episodesNew {
			return cards[i].day.After(cards[j].day)
		}
		return cards[i].day.Before(cards[j].day)
	})
	return cards
}

func (a *addon) episodeMeta(card episodeCard, mode string) map[string]any {
	today := a.episodes.today()
	label := airLabel(card.episode.AirDate, today)
	code := episodeCode(card.episode)
	poster := card.item.Poster
	if poster == "" {
		poster = "https://images.metahub.space/poster/medium/" + card.item.ID + "/img"
	}
	lead := "Nyt afsnit"
	if mode == episodesUpcoming {
		lead = "Næste afsnit"
	}
	headline := lead + ": " + code
	if title := episodeTitle(card.episode); title != "" {
		headline += " «" + title + "»"
	}
	headline += " · " + label
	description := headline
	if overview := card.episode.Overview; overview != "" {
		description += "\n\n" + overview
	} else if card.item.Description != "" {
		description += "\n\n" + card.item.Description
	}
	meta := map[string]any{
		"id":          card.item.ID,
		"type":        "series",
		"name":        card.item.Name,
		"poster":      poster,
		"releaseInfo": label + " · " + code,
		"description": description,
	}
	if card.show.Backdrop != "" {
		meta["background"] = card.show.Backdrop
	}
	if len(card.item.Genres) > 0 {
		meta["genres"] = card.item.Genres
	}
	if card.item.IMDbRating != nil {
		meta["imdbRating"] = fmt.Sprintf("%.1f", *card.item.IMDbRating)
	}
	return meta
}

// episodeRow resolves a catalog id to an episode row: a library's own row
// or one of the combined home rows.
func (a *addon) episodeRow(id string) (library, mode string, days int, ok bool) {
	switch id {
	case newEpisodesRowID:
		return "", episodesNew, 30, true
	case upcomingEpisodesRowID:
		return "", episodesUpcoming, 365, true
	}
	if a.cat() == nil {
		return "", "", 0, false
	}
	def, found := a.cat().Lookup(id)
	if !found || def.Episodes == "" {
		return "", "", 0, false
	}
	return def.Library, def.Episodes, def.Days, true
}

func (a *addon) episodesCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	library, mode, days, ok := a.episodeRow(catalogID)
	if !ok || a.episodes == nil {
		return false
	}
	served := kind == "series"
	if def, found := a.cat().Lookup(catalogID); found && def.servesType(kind) {
		served = true // a library's own episode row, asked for by its shelf
	}
	if !served {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	cards := a.episodeCards(library, mode, days)
	metas := make([]map[string]any, 0, catalogPageSize)
	for index := max(skip, 0); index < len(cards) && len(metas) < catalogPageSize; index++ {
		metas = append(metas, a.episodeMeta(cards[index], mode))
	}
	writeJSON(w, http.StatusOK, 900, map[string]any{"metas": metas})
	return true
}

// episodeManifestRows are the two combined rows for the home screen.
func (a *addon) episodeManifestRows() []map[string]any {
	if !a.episodeRowsEnabled() {
		return nil
	}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	return []map[string]any{
		{"type": "series", "id": newEpisodesRowID, "name": "Nye afsnit", "showInHome": true, "extra": extra},
		{"type": "series", "id": upcomingEpisodesRowID, "name": "Kommende afsnit", "showInHome": true, "extra": extra},
	}
}

// episodeRowServed reports whether a library's episode row is listed: only
// with TMDB configured and shows to ask about.
func (a *addon) episodeRowServed(id string) bool {
	if _, _, _, ok := a.episodeRow(id); !ok || id == newEpisodesRowID || id == upcomingEpisodesRowID {
		return false
	}
	return a.episodeRowsEnabled()
}
