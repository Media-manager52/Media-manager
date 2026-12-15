package stremio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// What pre-measuring keeps in the kids state folder (premeasure/): the
// covered films with their prepared file, each night's report, and a line per
// kids movie list a viewer opened.

// premeasuredFilm is a covered film's prepared upload.
type premeasuredFilm struct {
	Pack      *savedPack `json:"pack,omitempty"`
	Release   string     `json:"release"`
	Path      string     `json:"path"`
	CoveredAt time.Time  `json:"covered_at"`
	// Season and Episode identify a prepared episode of a series. Missing
	// values in an older file mean its first episode.
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
}

func effectiveEpisode(season, episode int) (int, int) {
	if season < 1 {
		season = 1
	}
	if episode < 1 {
		episode = 1
	}
	return season, episode
}

func (film premeasuredFilm) matchesTarget(t target) bool {
	if t.Kind != "series" {
		return true
	}
	if film.Pack != nil {
		// A saved pack covers its whole season, or every season when it is
		// a complete-series pack.
		return film.Pack.CompleteSeries || film.Pack.Season == t.Season
	}
	season, episode := effectiveEpisode(film.Season, film.Episode)
	wantSeason, wantEpisode := effectiveEpisode(t.Season, t.Episode)
	return season == wantSeason && episode == wantEpisode
}

// premeasureCheckKey keeps the historical IMDb key for a series' first
// episode and gives every other episode its own history key.
func premeasureCheckKey(t target) string {
	if t.Kind == "series" {
		season, episode := effectiveEpisode(t.Season, t.Episode)
		if season != 1 || episode != 1 {
			return fmt.Sprintf("%s:%d:%d", t.IMDb, season, episode)
		}
	}
	return t.IMDb
}

func premeasureResultKey(result premeasureResult) string {
	return premeasureCheckKey(target{Kind: "series", IMDb: result.IMDb, Season: result.Season, Episode: result.Episode})
}

func premeasureResultFor(film premeasureFilm) premeasureResult {
	t := film.target()
	result := premeasureResult{IMDb: film.ID, Name: film.Name, Kind: t.Kind, Places: film.Places, Phase: film.Phase}
	if t.Kind == "series" {
		result.Season, result.Episode = t.Season, t.Episode
	}
	return result
}

type premeasureStore struct {
	mu        sync.Mutex
	version   uint64
	films     map[string]premeasuredFilm
	checked   map[string]premeasureCheck
	measure   *premeasureMeasureSet
	firstSeen map[string]bool
	writeMu   sync.Mutex
}

func (u *usenetService) premeasurePath(name string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, premeasureDir, name)
}

// loadPremeasured marks the covered films' files ready again after a restart,
// as long as they are still on the mount. A film whose file is missing stays
// listed (the mount may not be up yet); the next night covers it again.
func (u *usenetService) loadPremeasured() {
	films := map[string]premeasuredFilm{}
	if raw, err := os.ReadFile(u.premeasurePath("covered.json")); err == nil {
		if json.Unmarshal(raw, &films) != nil {
			logf("premeasure: could not read the covered films")
		}
	}
	restored := 0
	for imdb, film := range films {
		if film.Release == "" {
			delete(films, imdb)
			continue
		}
		if !u.validPrepared(film.Path) {
			if time.Since(film.CoveredAt) > premeasureForget {
				delete(films, imdb)
			}
			continue
		}
		// A preparation made since the restart wins over the saved one.
		if !u.isPrepared(film.Release) {
			u.rememberPrepared(film.Path, film.Release)
			restored++
		}
	}
	checked := map[string]premeasureCheck{}
	if raw, err := os.ReadFile(u.premeasurePath("checked.json")); err == nil && json.Unmarshal(raw, &checked) != nil {
		logf("premeasure: could not read the checked films")
	}
	var measure *premeasureMeasureSet
	if raw, err := os.ReadFile(u.premeasurePath("measure-set.json")); err == nil {
		measure = &premeasureMeasureSet{}
		if json.Unmarshal(raw, measure) != nil {
			measure = nil
		}
	}
	u.premeasured.mu.Lock()
	for imdb, film := range u.premeasured.films {
		films[imdb] = film
	}
	u.premeasured.films = films
	u.premeasured.version++
	for imdb, check := range u.premeasured.checked {
		checked[imdb] = check
	}
	u.premeasured.checked = checked
	if u.premeasured.measure == nil {
		u.premeasured.measure = measure
	}
	u.premeasured.mu.Unlock()
	if restored > 0 {
		// Lists built before the files were restored showed them not ready.
		u.a.invalidateStreams()
	}
}

// Catalogue coverage outlives the 50 recently played packs. Keep only the
// measured upload for this title. Callers still resolve the requested episode
// through episodeFromPack, including its containment and existence checks.
func (u *usenetService) coveredPack(t target) (savedPack, bool) {
	if !u.a.cfg.KidsMode || t.Kind != "series" || t.IMDb == "" {
		return savedPack{}, false
	}
	u.premeasured.mu.Lock()
	film := u.premeasured.films[t.IMDb]
	u.premeasured.mu.Unlock()
	p := film.Pack
	if p == nil || p.Kind != t.Kind || p.IMDb != t.IMDb || (!p.CompleteSeries && p.Season != t.Season) || p.Release != film.Release ||
		p.URL != p.Path || p.Path != film.Path || !film.matchesTarget(t) || !p.Measured || !measuredUpload(p.MeasuredPath, p.Path, true) ||
		time.Since(p.PreparedAt) > 30*24*time.Hour {
		return savedPack{}, false
	}
	return *p, true
}

func (u *usenetService) rememberCoveredPackMeasurement(info choiceInfo) {
	if !u.a.cfg.KidsMode || info.target.IMDb == "" {
		return
	}
	u.premeasured.mu.Lock()
	film, ok := u.premeasured.films[info.target.IMDb]
	if !ok || film.Pack == nil {
		u.premeasured.mu.Unlock()
		return
	}
	prev := *film.Pack
	if prev.Kind != info.target.Kind || prev.IMDb != info.target.IMDb || (!prev.CompleteSeries && prev.Season != info.target.Season) ||
		normalizeReleaseTitle(prev.Release) != normalizeReleaseTitle(info.title) || !measuredUpload(info.measuredPath, prev.Path, true) {
		u.premeasured.mu.Unlock()
		return
	}
	updated := prev
	updated.Measured, updated.MeasuredPath, updated.MeasuredSeason = true, info.measuredPath, info.target.Season
	updated.AudioLanguages, updated.SubtitleLanguages = info.audio, info.subtitles
	updated.MeasuredResolution = info.resolution
	updated.keepTracks(prev)
	film.Pack = &updated
	u.premeasured.films[info.target.IMDb] = film
	u.premeasured.version++
	u.premeasured.mu.Unlock()
	u.saveCovered()
}

func (u *usenetService) rememberPremeasured(t target, release string) {
	imdb := t.IMDb
	raw := u.readyPathFor(t, usenetRelease{Title: release})
	if raw == "" {
		return
	}
	film := premeasuredFilm{Release: release, Path: raw, CoveredAt: time.Now().UTC()}
	if t.Kind == "series" {
		film.Season, film.Episode = effectiveEpisode(t.Season, t.Episode)
	}
	if t.Kind == "series" {
		if p, ok := u.packFor(t, release); ok && p.Measured && measuredUpload(p.Path, raw, true) && normalizeReleaseTitle(p.Release) == normalizeReleaseTitle(release) {
			p.URL, p.Path, p.Episode, p.Release = raw, raw, t.Episode, release
			film.Pack = &p
		}
	}
	u.premeasured.mu.Lock()
	if u.premeasured.films == nil {
		u.premeasured.films = map[string]premeasuredFilm{}
	}
	u.premeasured.films[imdb] = film
	u.premeasured.version++
	u.premeasured.mu.Unlock()
	u.saveCovered()
}

// forgetPremeasured drops covered films whose file was found broken or gone
// (a ready mark was evicted), by release name or by path.
func (u *usenetService) forgetPremeasured(release, path string) {
	name := normalizeReleaseTitle(release)
	changed := false
	u.premeasured.mu.Lock()
	for imdb, film := range u.premeasured.films {
		if release != "" && normalizeReleaseTitle(film.Release) == name || path != "" && film.Path == path {
			delete(u.premeasured.films, imdb)
			changed = true
		}
	}
	if changed {
		u.premeasured.version++
	}
	u.premeasured.mu.Unlock()
	if changed {
		u.saveCovered()
	}
}

// saveCovered writes the covered films; the newest state always wins, also
// when two films are covered at once.
func (u *usenetService) saveCovered() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.MarshalIndent(u.premeasured.films, "", "  ")
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("covered.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the covered films: %v", err)
	}
}

func (u *usenetService) writePremeasureFile(name string, body []byte) error {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	return u.writePremeasureFileLocked(name, body)
}

func (u *usenetService) writePremeasureFileLocked(name string, body []byte) error {
	path := u.premeasurePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", body, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (u *usenetService) appendPremeasureLine(name string, value any, maxBytes int64) error {
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	path := u.premeasurePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && maxBytes > 0 && info.Size() > maxBytes {
		// Keep the newer half.
		if raw, err := os.ReadFile(path); err == nil {
			keep := raw[len(raw)/2:]
			if cut := bytes.IndexByte(keep, '\n'); cut >= 0 {
				keep = keep[cut+1:]
			}
			if err := os.WriteFile(path+".tmp", keep, 0o600); err == nil {
				_ = os.Rename(path+".tmp", path)
			}
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(append(line, '\n'))
	return err
}

// savePremeasureReport writes the run's report; a finished run also adds a
// summary line to history.jsonl.
func (u *usenetService) savePremeasureReport(report premeasureReport, final bool) error {
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := u.writePremeasureFile("report.json", body); err != nil || !final {
		return err
	}
	summary := report
	summary.Films = nil
	return u.appendPremeasureLine("history.jsonl", summary, firstListsMaxBytes)
}

// premeasureCheck is a film's last checked outcome.
type premeasureCheck struct {
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason"`
	Release string    `json:"release,omitempty"`
	Limited bool      `json:"limited,omitempty"`
}

// premeasureShortcut is an earlier outcome that still holds: outside the
// first screen a film still covered (its file is on the mount), a library
// file checked within a week, or a film missing and checked within a week (a
// day when an indexer was at its limit or something failed). On the first
// screen only a covered film checked in the last 12 hours, so a restart does
// not search the whole first screen again.
func (u *usenetService) premeasureShortcut(film premeasureFilm, now time.Time) (premeasureResult, bool) {
	result := premeasureResultFor(film)
	u.premeasured.mu.Lock()
	covered, isCovered := u.premeasured.films[film.ID]
	if isCovered && !covered.matchesTarget(film.target()) {
		isCovered = false
	}
	check, isChecked := u.premeasured.checked[premeasureCheckKey(film.target())]
	u.premeasured.mu.Unlock()
	age := now.Sub(check.At)
	if premeasurePriorityPhase(film.Phase) && (!isChecked || age >= premeasureFirstScreenRecheck || !coveredOutcome(check.Outcome)) {
		return result, false
	}
	if isCovered {
		if raw := u.readyPathFor(film.target(), usenetRelease{Title: covered.Release}); raw != "" && raw == covered.Path && u.validPrepared(raw) {
			reason := "Klar udgave fra en tidligere kørsel"
			if u.a.cfg.KidsMode {
				reason = "Klar dansk udgave fra en tidligere kørsel"
			}
			result.Outcome, result.Reason, result.Release, result.Checked = premeasureReady, reason, covered.Release, covered.CoveredAt
			return result, true
		}
	}
	if !isChecked {
		return result, false
	}
	switch {
	case check.Outcome == premeasureLibrary && age < premeasureRecheck:
	case check.Outcome == premeasureMissing && (age < premeasureRecheckLimited || !check.Limited && age < premeasureRecheck):
	default:
		return result, false
	}
	result.Outcome, result.Reason, result.Limited, result.Checked = check.Outcome, check.Reason, check.Limited, check.At
	return result, true
}

// rememberChecked keeps a film's outcome for the next runs.
func (u *usenetService) rememberChecked(result premeasureResult) {
	u.premeasured.mu.Lock()
	if u.premeasured.checked == nil {
		u.premeasured.checked = map[string]premeasureCheck{}
	}
	u.premeasured.checked[premeasureResultKey(result)] = premeasureCheck{At: time.Now().UTC(), Outcome: result.Outcome, Reason: result.Reason, Release: result.Release, Limited: result.Limited}
	u.premeasured.mu.Unlock()
	u.saveChecked()
}

func (u *usenetService) saveChecked() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.Marshal(u.premeasured.checked)
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("checked.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the checked films: %v", err)
	}
}

// premeasureMeasureSet is the first run's first screen: the films the
// improvement is measured on. Before says, per film, whether it had a ready
// Danish choice the first time pre-measuring looked at it, before it did
// anything for it.
type premeasureMeasureSet struct {
	Since  time.Time       `json:"since"`
	Films  []string        `json:"films"`
	Before map[string]bool `json:"before"`
}

// startMeasureSet makes the first run's first screen the measure set.
func (u *usenetService) startMeasureSet(films []premeasureFilm, first []int) {
	u.premeasured.mu.Lock()
	if u.premeasured.measure != nil || len(first) == 0 {
		u.premeasured.mu.Unlock()
		return
	}
	set := &premeasureMeasureSet{Since: time.Now().UTC(), Before: map[string]bool{}}
	for _, i := range first {
		set.Films = append(set.Films, films[i].ID)
	}
	u.premeasured.measure = set
	u.premeasured.mu.Unlock()
	u.saveMeasureSet()
}

// rememberMeasureBefore notes a measure-set film's state the first time
// pre-measuring checked it; a run cut short keeps the films it reached.
func (u *usenetService) rememberMeasureBefore(result premeasureResult) {
	u.premeasured.mu.Lock()
	set := u.premeasured.measure
	if set == nil || !slices.Contains(set.Films, result.IMDb) {
		u.premeasured.mu.Unlock()
		return
	}
	if _, known := set.Before[result.IMDb]; known {
		u.premeasured.mu.Unlock()
		return
	}
	if set.Before == nil {
		set.Before = map[string]bool{}
	}
	set.Before[result.IMDb] = result.Outcome == premeasureLibrary || result.Outcome == premeasureReady
	u.premeasured.mu.Unlock()
	u.saveMeasureSet()
}

func (u *usenetService) saveMeasureSet() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.MarshalIndent(u.premeasured.measure, "", "  ")
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("measure-set.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the measure set: %v", err)
	}
}

// measureSetNow counts the measure set's films with a ready Danish choice:
// this run's outcome when it has one, else a library file or a covered upload
// still on the mount.
func (u *usenetService) measureSetNow(outcomes map[string]string) premeasureMeasure {
	u.premeasured.mu.Lock()
	set := u.premeasured.measure
	if set == nil {
		u.premeasured.mu.Unlock()
		return premeasureMeasure{}
	}
	result := premeasureMeasure{Since: set.Since, Films: len(set.Films)}
	for _, before := range set.Before {
		if before {
			result.CoveredBefore++
		}
	}
	type earlier struct {
		outcome string
		film    premeasuredFilm
		covered bool
	}
	rest := map[string]earlier{}
	for _, id := range set.Films {
		if outcome, ok := outcomes[id]; ok {
			if coveredOutcome(outcome) {
				result.CoveredNow++
			}
			continue
		}
		film, covered := u.premeasured.films[id]
		rest[id] = earlier{outcome: u.premeasured.checked[id].Outcome, film: film, covered: covered}
	}
	u.premeasured.mu.Unlock()
	for _, film := range rest {
		if film.outcome == premeasureLibrary || film.covered && u.validPrepared(film.film.Path) {
			result.CoveredNow++
		}
	}
	return result
}

func (u *usenetService) inMeasureSet(imdb string) bool {
	u.premeasured.mu.Lock()
	defer u.premeasured.mu.Unlock()
	if u.premeasured.measure == nil {
		return false
	}
	for _, id := range u.premeasured.measure.Films {
		if id == imdb {
			return true
		}
	}
	return false
}

// firstListRecord is one kids movie list built for a viewer: whether it had
// at least one ready upload with measured Danish speech (or a library file
// with Danish speech) when it was shown.
type firstListRecord struct {
	At            time.Time `json:"at"`
	Viewer        string    `json:"viewer"`
	IMDb          string    `json:"imdb"`
	FirstToday    bool      `json:"first_today"`
	ReadyDanish   bool      `json:"ready_danish"`
	LibraryDanish bool      `json:"library_danish"`
	Premeasured   bool      `json:"premeasured"`
	MeasureSet    bool      `json:"measure_set"`
}

// firstListsSummary counts the first lists of the day (per viewer and film).
type firstListsSummary struct {
	Opened                 int `json:"opened"`
	WithReadyDanish        int `json:"with_ready_danish"`
	PremeasuredOpened      int `json:"premeasured_opened"`
	PremeasuredReadyDanish int `json:"premeasured_with_ready_danish"`
	MeasureSetOpened       int `json:"measure_set_opened"`
	MeasureSetReadyDanish  int `json:"measure_set_with_ready_danish"`
}

// noteList records a freshly built kids movie list (first-lists.jsonl).
//
// The time and the day's first-list mark are taken at once; reading the
// mount and writing the record are left to the returned function, which the
// stream answer does not wait for.
func (u *usenetService) noteList(ctx context.Context, t target, streams []map[string]any, libraryDanish bool) func() {
	viewer := viewerFrom(ctx).Name
	now := time.Now()
	day := now.In(copenhagen).Format("2006-01-02")
	u.loadFirstSeen(day)
	u.premeasured.mu.Lock()
	if len(u.premeasured.firstSeen) >= 4096 {
		u.premeasured.firstSeen = map[string]bool{}
	}
	seenKey := viewer + "|" + t.IMDb + "|" + day
	first := !u.premeasured.firstSeen[seenKey]
	u.premeasured.firstSeen[seenKey] = true
	_, premeasured := u.premeasured.films[t.IMDb]
	u.premeasured.mu.Unlock()
	record := firstListRecord{At: now.UTC(), Viewer: viewer, IMDb: t.IMDb, FirstToday: first, LibraryDanish: libraryDanish, Premeasured: premeasured, MeasureSet: u.inMeasureSet(t.IMDb)}
	return func() {
		record.ReadyDanish = libraryDanish || u.listHasReadyDanish(streams)
		if err := u.appendPremeasureLine("first-lists.jsonl", record, firstListsMaxBytes); err != nil {
			logf("premeasure: could not record a list: %v", err)
		}
	}
}

// listHasReadyDanish reports a card whose own measured file has Danish
// speech and is ready on the mount.
func (u *usenetService) listHasReadyDanish(streams []map[string]any) bool {
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) {
			continue
		}
		info := u.choice(id)
		if !info.measured || !info.danishAudio || info.needsDolbyVision {
			continue
		}
		var raw string
		var ok bool
		if info.seasonPack {
			raw, ok = u.packedEpisode(info)
		} else {
			raw, ok = u.preparedFor(info.title)
		}
		if ok && (info.measuredPath == "" || measuredUpload(info.measuredPath, raw, info.seasonPack)) && u.validPrepared(raw) {
			return true
		}
	}
	return false
}

// loadFirstSeen fills, once per process, the first lists already recorded
// today, so a restart does not count them again.
func (u *usenetService) loadFirstSeen(day string) {
	u.premeasured.mu.Lock()
	loaded := u.premeasured.firstSeen != nil
	u.premeasured.mu.Unlock()
	if loaded {
		return
	}
	seen := map[string]bool{}
	if file, err := os.Open(u.premeasurePath("first-lists.jsonl")); err == nil {
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			var record firstListRecord
			if json.Unmarshal(scanner.Bytes(), &record) == nil && record.At.In(copenhagen).Format("2006-01-02") == day {
				seen[record.Viewer+"|"+record.IMDb+"|"+day] = true
			}
		}
		file.Close()
	}
	u.premeasured.mu.Lock()
	if u.premeasured.firstSeen == nil {
		u.premeasured.firstSeen = seen
	}
	u.premeasured.mu.Unlock()
}

// firstListsSince counts the day's first lists recorded since a moment.
func (u *usenetService) firstListsSince(since time.Time) firstListsSummary {
	var summary firstListsSummary
	file, err := os.Open(u.premeasurePath("first-lists.jsonl"))
	if err != nil {
		return summary
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var record firstListRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil || record.At.Before(since) || !record.FirstToday {
			continue
		}
		summary.Opened++
		if record.ReadyDanish {
			summary.WithReadyDanish++
		}
		if record.Premeasured {
			summary.PremeasuredOpened++
			if record.ReadyDanish {
				summary.PremeasuredReadyDanish++
			}
		}
		if record.MeasureSet {
			summary.MeasureSetOpened++
			if record.ReadyDanish {
				summary.MeasureSetReadyDanish++
			}
		}
	}
	return summary
}
