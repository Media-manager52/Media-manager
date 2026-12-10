package stremio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Pre-measuring (kids profile only). Measuring when a list opens (measure.go)
// comes too late for the list a child sees first: preparing and reading a file
// takes seconds to a minute, and Nuvio does not fetch an open list again. So
// each night the kids profile goes through the films on the first screen of
// its home rows and makes sure each has one upload that is prepared in
// AltMount and whose Danish speech was measured from the file itself:
//
//   - A film whose library file has a measured Danish track is covered.
//   - A list that already has a ready, measured Danish card (not Dolby Vision
//     without an HDR10 fallback) is covered.
//   - A measured Danish upload that is no longer ready is prepared again.
//   - Otherwise the most promising unmeasured upload is prepared, which makes
//     Media Manager measure it exactly as for a viewer. Promising: a Danish
//     original, a Danish voice track named by the name or the indexer, or a
//     NORDiC.ENG upload; after those, a Danish name tag (DANiSH, DAN.ENG).
//     1080p comes before 720p and 2160p, and a Dolby Vision name last. If its
//     file has no Danish speech, the next promising upload is tried, until
//     the film is covered or no promising upload is left.
//
// Searches, grabs and preparations go through Media Manager exactly as for a
// viewer, so every indexer's own limits, pauses and Media Manager's grab
// allowances apply. treasure-maps copies and season packs are never prepared
// (skipMeasuring). Each night writes a report with every film's outcome, the
// reason a film is still missing, and the preparations per indexer.
//
// A covered film is remembered with its prepared file: after a restart its
// card is still "ready" as long as the file is on the AltMount mount, not only
// for the 24 hours a viewer's preparation is kept.
const (
	premeasureDefaultDepth = 8
	premeasureParallel     = 2
	premeasureDir          = "premeasure"
	firstListsMaxBytes     = 2 << 20
)

var (
	// premeasureMeasureWait bounds the wait for Media Manager's measurement
	// of a prepared upload (it gives up reading after 90 seconds).
	premeasureMeasureWait = 100 * time.Second
	premeasurePoll        = 4 * time.Second
	// premeasureIncompleteWait is how long a search that left a slow
	// provider (OldBoys) loading is given before it is asked again; Media
	// Manager keeps such a list for 30 seconds.
	premeasureIncompleteWait = 35 * time.Second
)

// Outcomes of one film in a night's report.
const (
	premeasureLibrary = "library" // a library file has Danish speech
	premeasureReady   = "ready"   // a ready, measured Danish upload was there already
	premeasureCovered = "covered" // covered tonight
	premeasureMissing = "missing" // still no ready Danish upload; see the reason
)

// Results of one tried upload.
const (
	attemptDanish        = "Dansk tale"
	attemptDanishDV      = "Dansk tale, men kræver Dolby Vision-tv"
	attemptNoDanish      = "Ingen dansk tale"
	attemptNotMeasured   = "Klargjort, men ikke målt"
	attemptPreparedAgain = "Målt dansk udgave klargjort igen"
	attemptFailedPrefix  = "Klargøring fejlede: "
)

var (
	premeasureClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	// danishNameTag is a Danish tag in an upload's name that does not by
	// itself say the voice is Danish (DANiSH also marks Danish subtitles).
	danishNameTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:danish|dansk|dkdub|dan[.\s_-]eng|eng[.\s_-]dan)(?:[.\s_-]|$)`)
)

// loadPremeasureSettings reads STREMIO_KIDS_PREMEASURE_AT, _ROWS and _DEPTH.
func loadPremeasureSettings(cfg *config) error {
	at := strings.TrimSpace(getenv("KIDS_PREMEASURE_AT"))
	if at != "" && !premeasureClock.MatchString(at) {
		return errors.New("STREMIO_KIDS_PREMEASURE_AT must be a time of day such as 05:30")
	}
	cfg.PremeasureAt = at
	cfg.PremeasureRows = nil
	for _, row := range strings.Split(getenv("KIDS_PREMEASURE_ROWS"), ",") {
		if row = strings.TrimSpace(row); row != "" {
			cfg.PremeasureRows = append(cfg.PremeasureRows, row)
		}
	}
	cfg.PremeasureDepth = premeasureDefaultDepth
	if raw := strings.TrimSpace(getenv("KIDS_PREMEASURE_DEPTH")); raw != "" {
		depth, err := strconv.Atoi(raw)
		if err != nil || depth < 1 || depth > catalogPageSize {
			return fmt.Errorf("STREMIO_KIDS_PREMEASURE_DEPTH must be a number from 1 to %d", catalogPageSize)
		}
		cfg.PremeasureDepth = depth
	}
	return nil
}

// nextPremeasure is the next time of day at (HH:MM, Copenhagen) after now.
func nextPremeasure(now time.Time, at string) time.Time {
	loc := copenhagen
	local := now.In(loc)
	hour, _ := strconv.Atoi(at[:2])
	minute, _ := strconv.Atoi(at[3:])
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(local) {
		next = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, loc)
	}
	return next
}

// runPremeasure keeps the covered films ready and runs the nightly
// pre-measuring at the configured time.
func (a *addon) runPremeasure(ctx context.Context) {
	if !a.cfg.KidsMode || a.usenet == nil || a.cfg.AltMountRoot == "" || a.cfg.MMBaseURL == "" {
		return
	}
	a.usenet.loadPremeasured()
	if a.cfg.PremeasureAt == "" {
		return
	}
	for {
		next := nextPremeasure(time.Now(), a.cfg.PremeasureAt)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		a.premeasureNight(ctx)
	}
}

// premeasureFilm is one film on the first screen of the home rows.
type premeasureFilm struct {
	ID       string
	Name     string
	Language string
	Places   []string // "row #position"
}

// premeasureRows are the rows whose first screen is pre-measured.
func (a *addon) premeasureRows() []string {
	if len(a.cfg.PremeasureRows) > 0 {
		return a.cfg.PremeasureRows
	}
	if a.catalogs == nil {
		return nil
	}
	teen := map[string]bool{}
	for _, library := range a.catalogs.Libraries() {
		if library.Teen {
			teen[library.ID] = true
		}
	}
	var rows []string
	for _, def := range a.catalogs.defs {
		if def.Home && def.Type == "movie" && !def.Search && def.Episodes == "" && !teen[def.Library] {
			rows = append(rows, def.ID)
		}
	}
	return rows
}

// premeasureFilms lists the films on the first screen of the rows, each once,
// in row order.
func (a *addon) premeasureFilms() []premeasureFilm {
	snapshot := a.currentSnapshot()
	if snapshot == nil {
		return nil
	}
	depth := a.cfg.PremeasureDepth
	if depth < 1 {
		depth = premeasureDefaultDepth
	}
	index := map[string]int{}
	var films []premeasureFilm
	for _, row := range a.premeasureRows() {
		for position, item := range snapshot.Catalogs[row] {
			if position >= depth {
				break
			}
			if item.Type != "" && item.Type != "movie" || !imdbIDPattern.MatchString(item.ID) {
				continue
			}
			place := fmt.Sprintf("%s #%d", row, position+1)
			if i, ok := index[item.ID]; ok {
				films[i].Places = append(films[i].Places, place)
				continue
			}
			if !a.kidsAllowed(target{Kind: "movie", IMDb: item.ID}) {
				continue
			}
			index[item.ID] = len(films)
			films = append(films, premeasureFilm{ID: item.ID, Name: item.Name, Language: item.Language, Places: []string{place}})
		}
	}
	return films
}

// premeasureReport is one night's result, saved as premeasure/report.json in
// the profile's state folder (and one line in history.jsonl).
type premeasureReport struct {
	Started  time.Time          `json:"started"`
	Finished time.Time          `json:"finished"`
	Rows     []string           `json:"rows"`
	Depth    int                `json:"depth"`
	Films    []premeasureResult `json:"films"`
	// Covered counts films with a ready Danish choice after the night
	// (library, ready before, covered tonight).
	Covered        int `json:"covered"`
	CoveredTonight int `json:"covered_tonight"`
	Missing        int `json:"missing"`
	// Preparations are the uploads tried tonight, also those that failed:
	// each is at most one grab (none when Media Manager's NZB cache already
	// holds it, or when the indexer refused it).
	Preparations          int               `json:"preparations"`
	PreparationsByIndexer map[string]int    `json:"preparations_by_indexer"`
	FirstLists            firstListsSummary `json:"first_lists_last_24h"`
}

type premeasureResult struct {
	IMDb     string              `json:"imdb"`
	Name     string              `json:"name"`
	Places   []string            `json:"places"`
	Outcome  string              `json:"outcome"`
	Reason   string              `json:"reason"`
	Release  string              `json:"release,omitempty"`
	Attempts []premeasureAttempt `json:"attempts,omitempty"`
}

type premeasureAttempt struct {
	Release string   `json:"release"`
	Indexer string   `json:"indexer"`
	Result  string   `json:"result"`
	Audio   []string `json:"audio,omitempty"`
}

func (a *addon) premeasureNight(ctx context.Context) {
	u := a.usenet
	films := a.premeasureFilms()
	report := premeasureReport{Started: time.Now().UTC(), Rows: a.premeasureRows(), Depth: a.cfg.PremeasureDepth, PreparationsByIndexer: map[string]int{}}
	logf("premeasure: %d films on the first screen of %d rows", len(films), len(report.Rows))
	results := make([]premeasureResult, len(films))
	slots := make(chan struct{}, premeasureParallel)
	var wg sync.WaitGroup
	for i, film := range films {
		select {
		case <-ctx.Done():
		case slots <- struct{}{}:
			wg.Add(1)
			go func(i int, film premeasureFilm) {
				defer func() { <-slots; wg.Done() }()
				results[i] = a.premeasureOne(ctx, film)
				logf("premeasure: %s (%s): %s, %s", film.Name, film.ID, results[i].Outcome, results[i].Reason)
			}(i, film)
			continue
		}
		break
	}
	wg.Wait()
	for i, result := range results {
		if result.Outcome == "" {
			result = premeasureResult{IMDb: films[i].ID, Name: films[i].Name, Places: films[i].Places, Outcome: premeasureMissing, Reason: "Natjobbet blev afbrudt, før filmen kom til"}
		}
		report.Films = append(report.Films, result)
		switch result.Outcome {
		case premeasureMissing:
			report.Missing++
		case premeasureCovered:
			report.CoveredTonight++
			report.Covered++
		default:
			report.Covered++
		}
		for _, attempt := range result.Attempts {
			report.Preparations++
			report.PreparationsByIndexer[attempt.Indexer]++
		}
	}
	report.Finished = time.Now().UTC()
	report.FirstLists = u.firstListsSince(report.Started.Add(-24 * time.Hour))
	if err := u.savePremeasureReport(report); err != nil {
		logf("premeasure: could not save the report: %v", err)
	}
	logf("premeasure: %d of %d films have a ready upload with Danish speech (%d covered tonight), %d missing, %d preparations",
		report.Covered, len(report.Films), report.CoveredTonight, report.Missing, report.Preparations)
}

// premeasureOne covers one film, or says why it could not.
func (a *addon) premeasureOne(ctx context.Context, film premeasureFilm) premeasureResult {
	u := a.usenet
	t := target{Kind: "movie", IMDb: film.ID}
	result := premeasureResult{IMDb: film.ID, Name: film.Name, Places: film.Places}
	// The next list for the film is built from what tonight found.
	defer a.dropStreams(t)
	if a.libraryHasDanishSpeech(ctx, t) {
		result.Outcome, result.Reason = premeasureLibrary, "Biblioteksfil med dansk tale"
		return result
	}
	danishOriginal := strings.EqualFold(film.Language, "da")
	tried := map[string]bool{}
	for {
		if ctx.Err() != nil {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		entries, err := u.premeasureSearch(ctx, t)
		if err != nil {
			result.Outcome, result.Reason = premeasureMissing, "Søgningen hos indexerne fejlede"
			return result
		}
		if entry, ok := u.readyDanishEntry(entries); ok {
			result.Outcome, result.Reason = premeasureReady, "Der var allerede en klar udgave med målt dansk tale"
			if len(result.Attempts) > 0 {
				result.Outcome, result.Reason = premeasureCovered, "Udgave med dansk tale målt og klargjort i nat"
			}
			result.Release = entry.release.Title
			u.rememberPremeasured(film.ID, entry.release.Title)
			return result
		}
		next, again, ok := pickPremeasureCandidate(entries, tried, danishOriginal)
		if !ok {
			result.Outcome, result.Reason = premeasureMissing, premeasureMissingReason(entries, result.Attempts)
			return result
		}
		tried[normalizeReleaseTitle(next.release.Title)] = true
		attempt := premeasureAttempt{Release: next.release.Title, Indexer: next.release.Indexer}
		if _, err := u.premeasurePrepare(ctx, next.release.ID); err != nil {
			attempt.Result = attemptFailedPrefix + err.Error()
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		if again {
			attempt.Result = attemptPreparedAgain
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		measured, ok := u.waitMeasured(ctx, t, next.release.Title)
		switch {
		case !ok:
			attempt.Result = attemptNotMeasured
		case hasDanishAudio(measured) && needsDolbyVision(measured):
			attempt.Result = attemptDanishDV
		case hasDanishAudio(measured):
			attempt.Result = attemptDanish
		default:
			attempt.Result = attemptNoDanish
		}
		if ok {
			attempt.Audio = measured.values("audio_languages")
		}
		result.Attempts = append(result.Attempts, attempt)
	}
}

// libraryHasDanishSpeech reports a current library file of t whose measured
// tracks include Danish speech.
func (a *addon) libraryHasDanishSpeech(ctx context.Context, t target) bool {
	status, err := a.status(ctx, t)
	return err == nil && filesHaveDanishSpeech(status.Files)
}

func filesHaveDanishSpeech(files []managedFile) bool {
	for _, file := range files {
		if file.QualityEvidence != nil && hasDanish(file.QualityEvidence.Facts.AudioLanguages) {
			return true
		}
	}
	return false
}

// noteKidsList records a kids movie list a viewer opened: how often a child's
// first list has a ready Danish upload.
func (a *addon) noteKidsList(ctx context.Context, t target, streams []map[string]any) {
	if !a.cfg.KidsMode || a.usenet == nil || t.Kind != "movie" || ctx.Value(noListPrewarm{}) != nil {
		return
	}
	library, _ := a.libraryDanish.Load(t.Kind + ":" + t.stremioID())
	danish, _ := library.(bool)
	a.usenet.noteList(ctx, t, streams, danish)
}

// premeasureSearch is the film's search, asked again when a slow provider
// was still loading, so its Danish uploads are not missed.
func (u *usenetService) premeasureSearch(ctx context.Context, t target) ([]streamEntry, error) {
	entries, err := u.searchEntries(ctx, t)
	key := t.Kind + ":" + t.stremioID()
	for again := 0; err == nil && again < 2 && u.wasIncomplete(key); again++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(premeasureIncompleteWait):
		}
		entries, err = u.searchEntries(ctx, t)
	}
	return entries, err
}

// playableDanish is a measured upload with Danish speech that every TV shows
// right (not Dolby Vision without an HDR10 fallback).
func playableDanish(r usenetRelease) bool {
	return isMeasured(r) && hasDanishAudio(r) && !needsDolbyVision(r)
}

// readyDanishEntry is a ready card of the list whose own file was measured
// with Danish speech and is still on the mount.
func (u *usenetService) readyDanishEntry(entries []streamEntry) (streamEntry, bool) {
	for _, entry := range entries {
		if !entry.ready || !playableDanish(entry.release) || isPackEntry(entry) {
			continue
		}
		raw, ok := u.preparedFor(entry.release.Title)
		if ok && u.validPrepared(raw) {
			return entry, true
		}
	}
	return streamEntry{}, false
}

func isPackEntry(entry streamEntry) bool {
	return entry.release.value("release_scope") == "season_pack" || isSeasonPack(entry.release.Title) || multiSeasonTag.MatchString(entry.release.Title)
}

// pickPremeasureCandidate is the next upload to prepare: a measured Danish
// upload that is no longer ready (again = true), else the most promising
// unmeasured upload. tried holds the normalized names already tried.
func pickPremeasureCandidate(entries []streamEntry, tried map[string]bool, danishOriginal bool) (streamEntry, bool, bool) {
	usable := func(entry streamEntry) bool {
		r := entry.release
		return releaseIDPattern.MatchString(r.ID) && !tried[normalizeReleaseTitle(r.Title)] && !isPackEntry(entry) &&
			!skipMeasuring(r.Indexer) && fightPart(r.Title) <= 1
	}
	for _, entry := range entries {
		if usable(entry) && !entry.ready && playableDanish(entry.release) {
			return entry, true, true
		}
	}
	best, bestKey := streamEntry{}, [3]int{}
	found := false
	for position, entry := range entries {
		if !usable(entry) || isMeasured(entry.release) {
			continue
		}
		tier := premeasureTier(entry.release, danishOriginal)
		if tier == 0 {
			continue
		}
		key := [3]int{-tier, premeasureResolutionRank(entry.release), position}
		if !found || less3(key, bestKey) {
			best, bestKey, found = entry, key, true
		}
	}
	return best, false, found
}

// premeasureTier: 2 for an upload whose Danish speech is likely, 1 for a
// Danish name tag only, 0 for one that gives no reason to expect it.
func premeasureTier(r usenetRelease, danishOriginal bool) int {
	switch {
	case danishOriginal || hasDanishAudio(r) || nordicEnglishTag.MatchString(r.Title):
		return 2
	case danishNameTag.MatchString(r.Title):
		return 1
	}
	return 0
}

// premeasureResolutionRank prefers 1080p, then 720p, then 2160p; a Dolby
// Vision name comes after the rest of its resolution.
func premeasureResolutionRank(r usenetRelease) int {
	rank := 6
	switch qualityFromFacts(r) {
	case "1080p":
		rank = 0
	case "720p":
		rank = 2
	case "2160p":
		rank = 4
	}
	if hasDolbyVision(r) {
		rank++
	}
	return rank
}

func less3(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// premeasureMissingReason says, in Danish for the owner, why a film still has
// no ready upload with Danish speech.
func premeasureMissingReason(entries []streamEntry, attempts []premeasureAttempt) string {
	if len(entries) == 0 {
		return "Ingen udgaver fundet hos indexerne"
	}
	noDanish, dolbyVision, failed, notMeasured := 0, 0, 0, 0
	for _, attempt := range attempts {
		switch {
		case attempt.Result == attemptNoDanish:
			noDanish++
		case attempt.Result == attemptDanishDV:
			dolbyVision++
		case attempt.Result == attemptNotMeasured:
			notMeasured++
		case strings.HasPrefix(attempt.Result, attemptFailedPrefix):
			failed++
		}
	}
	if len(attempts) == 0 {
		return fmt.Sprintf("Ingen af de %d udgaver tyder på dansk tale (hverken navn eller indexer)", len(entries))
	}
	var parts []string
	if noDanish > 0 {
		parts = append(parts, fmt.Sprintf("%d uden dansk tale", noDanish))
	}
	if dolbyVision > 0 {
		parts = append(parts, fmt.Sprintf("%d med dansk tale, men kun i Dolby Vision uden HDR10-reserve", dolbyVision))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke klargøres", failed))
	}
	if notMeasured > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke måles", notMeasured))
	}
	return fmt.Sprintf("Alle %d lovende udgaver prøvet: %s", len(attempts), strings.Join(parts, ", "))
}

// premeasurePrepare prepares exactly this choice, like measuring a list does
// (measureOne): never another release instead.
func (u *usenetService) premeasurePrepare(ctx context.Context, id string) (string, error) {
	work, cancel := context.WithTimeout(ctx, prewarmTimeout)
	defer cancel()
	info := u.choice(id)
	raw, err := u.prepare(work, id)
	if err != nil {
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		return "", err
	}
	u.rememberPrepared(raw, info.title)
	u.markReleaseHealthy(info.healthKey)
	return raw, nil
}

// waitMeasured waits until Media Manager has stored the measurement of the
// upload just prepared and returns it as the list now shows it.
func (u *usenetService) waitMeasured(ctx context.Context, t target, title string) (usenetRelease, bool) {
	deadline := time.Now().Add(premeasureMeasureWait)
	name := normalizeReleaseTitle(title)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return usenetRelease{}, false
		case <-time.After(premeasurePoll):
		}
		entries, err := u.searchEntries(ctx, t)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if normalizeReleaseTitle(entry.release.Title) == name && isMeasured(entry.release) {
				return entry.release, true
			}
		}
	}
	return usenetRelease{}, false
}

// premeasuredFilm is a covered film's prepared upload.
type premeasuredFilm struct {
	Release   string    `json:"release"`
	Path      string    `json:"path"`
	CoveredAt time.Time `json:"covered_at"`
}

type premeasureStore struct {
	mu        sync.Mutex
	films     map[string]premeasuredFilm
	firstSeen map[string]bool
	writeMu   sync.Mutex
}

func (u *usenetService) premeasurePath(name string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, premeasureDir, name)
}

// loadPremeasured marks the covered films' files ready again after a restart,
// as long as they are still on the mount.
func (u *usenetService) loadPremeasured() {
	films := map[string]premeasuredFilm{}
	if raw, err := os.ReadFile(u.premeasurePath("covered.json")); err == nil {
		if json.Unmarshal(raw, &films) != nil {
			logf("premeasure: could not read the covered films")
		}
	}
	for imdb, film := range films {
		if film.Release == "" || isSeasonPack(film.Release) || !u.validPrepared(film.Path) {
			delete(films, imdb)
			continue
		}
		u.rememberPrepared(film.Path, film.Release)
	}
	u.premeasured.mu.Lock()
	u.premeasured.films = films
	u.premeasured.mu.Unlock()
}

func (u *usenetService) isPremeasured(imdb string) bool {
	u.premeasured.mu.Lock()
	defer u.premeasured.mu.Unlock()
	_, ok := u.premeasured.films[imdb]
	return ok
}

func (u *usenetService) rememberPremeasured(imdb, release string) {
	raw, ok := u.preparedFor(release)
	if !ok {
		return
	}
	u.premeasured.mu.Lock()
	if u.premeasured.films == nil {
		u.premeasured.films = map[string]premeasuredFilm{}
	}
	u.premeasured.films[imdb] = premeasuredFilm{Release: release, Path: raw, CoveredAt: time.Now().UTC()}
	body, err := json.MarshalIndent(u.premeasured.films, "", "  ")
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFile("covered.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the covered films: %v", err)
	}
}

func (u *usenetService) writePremeasureFile(name string, body []byte) error {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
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

func (u *usenetService) savePremeasureReport(report premeasureReport) error {
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := u.writePremeasureFile("report.json", body); err != nil {
		return err
	}
	summary := report
	summary.Films = nil
	return u.appendPremeasureLine("history.jsonl", summary, firstListsMaxBytes)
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
}

// firstListsSummary counts the first lists of the day (per viewer and film).
type firstListsSummary struct {
	Opened                 int `json:"opened"`
	WithReadyDanish        int `json:"with_ready_danish"`
	PremeasuredOpened      int `json:"premeasured_opened"`
	PremeasuredReadyDanish int `json:"premeasured_with_ready_danish"`
}

// noteList records a freshly built kids movie list (first-lists.jsonl).
func (u *usenetService) noteList(ctx context.Context, t target, streams []map[string]any, libraryDanish bool) {
	ready := libraryDanish
	for _, stream := range streams {
		if ready {
			break
		}
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) {
			continue
		}
		info := u.choice(id)
		if info.seasonPack || !info.measured || !info.danishAudio || info.needsDolbyVision {
			continue
		}
		raw, ok := u.preparedFor(info.title)
		ready = ok && (info.measuredPath == "" || info.measuredPath == raw)
	}
	viewer := viewerFrom(ctx).Name
	now := time.Now()
	day := now.In(copenhagen).Format("2006-01-02")
	u.premeasured.mu.Lock()
	if u.premeasured.firstSeen == nil || len(u.premeasured.firstSeen) >= 4096 {
		u.premeasured.firstSeen = map[string]bool{}
	}
	seenKey := viewer + "|" + t.IMDb + "|" + day
	first := !u.premeasured.firstSeen[seenKey]
	u.premeasured.firstSeen[seenKey] = true
	_, premeasured := u.premeasured.films[t.IMDb]
	u.premeasured.mu.Unlock()
	record := firstListRecord{At: now.UTC(), Viewer: viewer, IMDb: t.IMDb, FirstToday: first, ReadyDanish: ready, LibraryDanish: libraryDanish, Premeasured: premeasured}
	if err := u.appendPremeasureLine("first-lists.jsonl", record, firstListsMaxBytes); err != nil {
		logf("premeasure: could not record a list: %v", err)
	}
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
	}
	return summary
}
