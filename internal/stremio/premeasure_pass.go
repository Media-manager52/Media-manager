package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// A pre-measuring run goes through the kids films in this order:
//
//  0. the first screen of the home rows (the first STREMIO_KIDS_PREMEASURE_
//     DEPTH films of each row in STREMIO_KIDS_PREMEASURE_ROWS), each film once;
//  1. the rest of those rows;
//  2. with STREMIO_KIDS_PREMEASURE_SCOPE=catalog, every other film of the
//     catalog, row by row (teen rows last).
//
// The first screen is checked in full every run (unless it was checked and
// covered in the last 12 hours, so a restart does not search it all again).
// The rest is skipped while it is covered (its file is on the mount) or was
// checked within a week (a day when an indexer was at its limit, slow, or a
// preparation failed). A run starts when the addon starts and then every day
// at STREMIO_KIDS_PREMEASURE_AT; a run still going at that time stops taking
// new films, so the next run checks the first screen again and then goes on
// where the catalog was left. It works on two films at a time at night
// (22-07) and one during the day, so a viewer's own preparation is never
// queued behind many of them.
//
// The films of the first run's first screen are the measure set: every report
// says how many of them had a ready Danish upload before pre-measuring touched
// them and how many have one now, and the first-list records say whether a
// child's first list of such a film had one.

const premeasureSlotPoll = 2 * time.Second

// Phases of a run.
const (
	phaseFirstScreen = 0
	phaseHomeRows    = 1
	phaseCatalog     = 2
)

// premeasureFilm is one kids film or series in the order of a run. A series
// is measured at its first episode, the one a child opens first.
type premeasureFilm struct {
	ID       string
	Kind     string // "movie" (default) or "series"
	Name     string
	Language string
	Places   []string // "row #position"
	Phase    int
}

// premeasureParallelNow is how many films are worked on at once.
func premeasureParallelNow(now time.Time) int {
	if hour := now.In(copenhagen).Hour(); hour >= 22 || hour < 7 {
		return 2
	}
	return 1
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

// runPremeasure keeps the covered films ready, runs once at start and then
// every day at the configured time.
// premeasureStartDelay is the wait before the first run after a start.
var premeasureStartDelay = 30 * time.Second

// premeasureCatchUpAfter is how old the last finished run must be before a
// start runs one at once.
const premeasureCatchUpAfter = 20 * time.Hour

// premeasuredRecently reports whether a run finished within
// premeasureCatchUpAfter, from the saved report.
func (a *addon) premeasuredRecently(now time.Time) bool {
	raw, err := os.ReadFile(a.usenet.premeasurePath("report.json"))
	if err != nil {
		return false
	}
	var report premeasureReport
	if json.Unmarshal(raw, &report) != nil || report.Running || report.Finished.IsZero() {
		return false
	}
	return now.Sub(report.Finished) < premeasureCatchUpAfter
}

func (a *addon) runPremeasure(ctx context.Context) {
	if a.usenet == nil || a.cfg.AltMountRoot == "" || a.cfg.MMBaseURL == "" {
		return
	}
	a.usenet.loadPremeasured()
	var wake <-chan struct{}
	if a.live != nil {
		wake = a.live.wake
	}
	// After a start a run catches up only when none finished recently: an
	// update or restart must not search every first-screen film again (each
	// restart used to cost hundreds of indexer queries for no new result).
	// Then a run starts at the chosen time each night. A changed time only
	// moves the next run; it never starts an extra one. The short wait lets
	// the owner's saved settings (which may turn the night run off) apply.
	select {
	case <-ctx.Done():
		return
	case <-time.After(premeasureStartDelay):
	}
	runNow := !a.premeasuredRecently(time.Now())
	if !runNow {
		logf("premeasure: a run finished less than %s ago; waiting for the next night", premeasureCatchUpAfter)
	}
	for {
		at := a.premeasureAt()
		if at == "" {
			// Off: wait until the owner sets a time on the website.
			select {
			case <-ctx.Done():
				return
			case <-wake:
				runNow = false
				continue
			}
		}
		next := nextPremeasure(time.Now(), at)
		if runNow {
			a.premeasurePass(ctx, next)
		}
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
			runNow = false
		case <-timer.C:
			runNow = true
		}
	}
}

// premeasureRows are the rows whose first screen is pre-measured.
func (a *addon) premeasureRows() []string {
	if len(a.cfg.PremeasureRows) > 0 {
		return a.cfg.PremeasureRows
	}
	if a.cat() == nil {
		return nil
	}
	teen := a.teenLibraries()
	var rows []string
	for _, def := range a.cat().defs {
		if def.Home && (def.Type == "movie" || def.Type == "series") && !def.Search && def.Episodes == "" && !teen[def.Library] {
			rows = append(rows, def.ID)
		}
	}
	return rows
}

func (a *addon) teenLibraries() map[string]bool {
	teen := map[string]bool{}
	for _, library := range a.cat().Libraries() {
		if library.Teen {
			teen[library.ID] = true
		}
	}
	return teen
}

// catalogRows are every other row of the catalog: the configured rows'
// libraries order first, teen rows last, rows the configuration does not
// know (sorted) at the end.
func (a *addon) catalogRows(snapshot *catalogSnapshot) []string {
	seen := map[string]bool{}
	var rows, teenRows []string
	if a.cat() != nil {
		teen := a.teenLibraries()
		for _, def := range a.cat().defs {
			if def.Search || def.Episodes != "" || seen[def.ID] {
				continue
			}
			seen[def.ID] = true
			if teen[def.Library] {
				teenRows = append(teenRows, def.ID)
			} else {
				rows = append(rows, def.ID)
			}
		}
	}
	var rest []string
	for id := range snapshot.Catalogs {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(append(rows, teenRows...), rest...)
}

// premeasureFilms lists the kids films in the order of a run, each once.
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
	add := func(row string, position int, item catalogSnapshotItem, phase int) {
		kind := item.Type
		if kind == "" {
			kind = "movie"
		}
		if kind != "movie" && kind != "series" || !imdbIDPattern.MatchString(item.ID) {
			return
		}
		place := fmt.Sprintf("%s #%d", row, position+1)
		if i, ok := index[item.ID]; ok {
			if phase == phaseFirstScreen || films[i].Phase != phaseFirstScreen {
				films[i].Places = append(films[i].Places, place)
			}
			return
		}
		if !a.kidsAllowed(target{Kind: kind, IMDb: item.ID}) {
			return
		}
		index[item.ID] = len(films)
		films = append(films, premeasureFilm{ID: item.ID, Kind: kind, Name: item.Name, Language: item.Language, Places: []string{place}, Phase: phase})
	}
	// Titles people saved on Min liste come first: they asked for them.
	for position, item := range a.premeasureFavorites(snapshot) {
		add("Min liste", position, item, phaseFirstScreen)
	}
	rows := a.premeasureRows()
	for _, row := range rows {
		for position, item := range snapshot.Catalogs[row] {
			if position < depth {
				add(row, position, item, phaseFirstScreen)
			}
		}
	}
	// On main, "home" scope stays bounded to the first screen of each home row
	// so nightly preparation finishes quickly with minimal grabs.
	if a.cfg.KidsMode || a.cfg.PremeasureCatalog {
		for _, row := range rows {
			for position, item := range snapshot.Catalogs[row] {
				if position >= depth {
					add(row, position, item, phaseHomeRows)
				}
			}
		}
	}
	if a.cfg.PremeasureCatalog {
		home := map[string]bool{}
		for _, row := range rows {
			home[row] = true
		}
		for _, row := range a.catalogRows(snapshot) {
			if home[row] {
				continue
			}
			for position, item := range snapshot.Catalogs[row] {
				add(row, position, item, phaseCatalog)
			}
		}
	}
	return films
}

// premeasureReport is one run's result, saved as premeasure/report.json in
// the profile's state folder while the run goes on (and one line in
// history.jsonl when it ends).
type premeasureReport struct {
	Started  time.Time          `json:"started"`
	Finished time.Time          `json:"finished,omitzero"`
	Running  bool               `json:"running"`
	Catalog  bool               `json:"catalog"`
	Rows     []string           `json:"rows"`
	Depth    int                `json:"depth"`
	Total    int                `json:"total"`
	Done     int                `json:"done"`
	Films    []premeasureResult `json:"films"`
	// Covered counts films with a ready Danish choice (library, ready
	// before, covered in this run); FirstScreen the same for the first
	// screen.
	Covered        int               `json:"covered"`
	CoveredThisRun int               `json:"covered_this_run"`
	Missing        int               `json:"missing"`
	FirstScreen    premeasureCount   `json:"first_screen"`
	MeasureSet     premeasureMeasure `json:"measure_set"`
	// Preparations are the uploads tried in this run, also those that
	// failed: each is at most one grab (none when Media Manager's NZB cache
	// already holds it, or when the indexer refused it).
	Preparations          int               `json:"preparations"`
	PreparationsByIndexer map[string]int    `json:"preparations_by_indexer"`
	FirstLists            firstListsSummary `json:"first_lists_last_24h"`
}

type premeasureCount struct {
	Films   int `json:"films"`
	Covered int `json:"covered"`
}

// premeasureMeasure compares the measure set now with before the first run.
type premeasureMeasure struct {
	Since         time.Time `json:"since,omitzero"`
	Films         int       `json:"films"`
	CoveredBefore int       `json:"covered_before"`
	CoveredNow    int       `json:"covered_now"`
}

type premeasureResult struct {
	IMDb    string   `json:"imdb"`
	Name    string   `json:"name"`
	Places  []string `json:"places"`
	Phase   int      `json:"phase"`
	Outcome string   `json:"outcome"`
	Reason  string   `json:"reason"`
	Release string   `json:"release,omitempty"`
	Limited bool     `json:"limited,omitempty"`
	// Checked is when an earlier run checked a film this run skipped.
	Checked  time.Time           `json:"checked,omitzero"`
	Attempts []premeasureAttempt `json:"attempts,omitempty"`
}

type premeasureAttempt struct {
	Release string   `json:"release"`
	Indexer string   `json:"indexer"`
	Result  string   `json:"result"`
	Audio   []string `json:"audio,omitempty"`
	// Explored marks an upload measured although its name gave no hint of
	// Danish speech (premeasure_explore.go).
	Explored bool `json:"explored,omitempty"`
}

func coveredOutcome(outcome string) bool {
	return outcome == premeasureLibrary || outcome == premeasureReady || outcome == premeasureCovered
}

// premeasurePass is one run. It checks the whole first screen, then takes
// further films until the next run is due.
func (a *addon) premeasurePass(ctx context.Context, until time.Time) {
	u := a.usenet
	u.exploreLeft.Store(premeasureExplorePerRun)
	u.exploreGroups = a.loadExploreGroups(ctx)
	films := a.premeasureFilms()
	report := premeasureReport{Started: time.Now().UTC(), Running: true, Catalog: a.cfg.PremeasureCatalog, Rows: a.premeasureRows(),
		Depth: a.cfg.PremeasureDepth, Total: len(films), PreparationsByIndexer: map[string]int{}}
	var first, rest []int
	for i, film := range films {
		if film.Phase == phaseFirstScreen {
			first = append(first, i)
		} else {
			rest = append(rest, i)
		}
	}
	logf("premeasure: run started: %d films, %d on the first screen", len(films), len(first))
	// The first run's first screen becomes the measure set.
	u.startMeasureSet(films, first)
	results := make([]premeasureResult, len(films))
	var mu, saving sync.Mutex
	save := func(final bool) {
		saving.Lock()
		defer saving.Unlock()
		mu.Lock()
		snapshot := report
		snapshot.Films = nil
		for i, result := range results {
			if result.Outcome == "" {
				if !final {
					continue
				}
				result = premeasureResult{IMDb: films[i].ID, Name: films[i].Name, Places: films[i].Places, Phase: films[i].Phase,
					Outcome: premeasureMissing, Reason: "Kørslen blev afbrudt, før filmen kom til"}
			}
			snapshot.Films = append(snapshot.Films, result)
		}
		mu.Unlock()
		u.summarizePremeasure(&snapshot, films)
		snapshot.Running = !final
		if final {
			snapshot.Finished = time.Now().UTC()
		}
		if err := u.savePremeasureReport(snapshot, final); err != nil {
			logf("premeasure: could not save the report: %v", err)
		}
		if final {
			what := "a ready upload"
			if a.cfg.KidsMode {
				what = "a ready upload with Danish speech"
			}
			logf("premeasure: run ended: %d of %d films have %s (%d covered in this run), first screen %d of %d, %d preparations",
				snapshot.Covered, snapshot.Total, what, snapshot.CoveredThisRun, snapshot.FirstScreen.Covered, snapshot.FirstScreen.Films, snapshot.Preparations)
		}
	}
	finished := 0
	done := func(i int, result premeasureResult) {
		mu.Lock()
		results[i] = result
		finished++
		count := finished
		mu.Unlock()
		if result.Phase == phaseFirstScreen && result.Checked.IsZero() {
			u.rememberMeasureBefore(result)
		}
		if len(result.Attempts) > 0 || result.Phase == phaseFirstScreen {
			logf("premeasure: %s (%s): %s, %s", result.Name, result.IMDb, result.Outcome, result.Reason)
		}
		if count%20 == 0 {
			save(false)
		}
	}
	a.premeasureRun(ctx, films, first, time.Time{}, done)
	if ctx.Err() == nil {
		save(false)
		a.premeasureRun(ctx, films, rest, until, done)
	}
	save(true)
}

// premeasureRun works on the films at the given indexes, a few at a time,
// and takes no new film after until (zero: no end). A film whose earlier
// outcome still holds is answered at once.
func (a *addon) premeasureRun(ctx context.Context, films []premeasureFilm, indexes []int, until time.Time, done func(int, premeasureResult)) {
	var wg sync.WaitGroup
	var active atomic.Int32
	freed := make(chan struct{}, 1)
	for _, i := range indexes {
		if ctx.Err() != nil || !until.IsZero() && time.Now().After(until) {
			break
		}
		if earlier, ok := a.usenet.premeasureShortcut(films[i], time.Now()); ok {
			done(i, earlier)
			continue
		}
		// The first screen (no end) yields only under multi-stream pressure;
		// background catalog sweeps yield whenever any live stream is active.
		if !until.IsZero() && !a.usenet.waitForQueries(ctx, until) {
			break
		}
		shieldThreshold := 1
		if until.IsZero() {
			shieldThreshold = 2
		}
		if !a.waitForPlaybackShield(ctx, until, shieldThreshold) {
			break
		}
		for int(active.Load()) >= premeasureParallelNow(time.Now()) {
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case <-freed:
			case <-time.After(premeasureSlotPoll):
			}
		}
		if !until.IsZero() && time.Now().After(until) {
			break
		}
		active.Add(1)
		wg.Add(1)
		go func(i int) {
			defer func() {
				active.Add(-1)
				wg.Done()
				select {
				case freed <- struct{}{}:
				default:
				}
			}()
			var result premeasureResult
			if a.cfg.KidsMode {
				result = a.premeasureOne(ctx, films[i])
			} else {
				result = a.premeasureOneMain(ctx, films[i])
			}
			if ctx.Err() == nil {
				done(i, result)
			}
		}(i)
	}
	wg.Wait()
}

// summarizePremeasure fills a report's counts from its films.
func (u *usenetService) summarizePremeasure(report *premeasureReport, films []premeasureFilm) {
	report.Done, report.Covered, report.CoveredThisRun, report.Missing, report.Preparations = 0, 0, 0, 0, 0
	report.PreparationsByIndexer = map[string]int{}
	report.FirstScreen = premeasureCount{}
	for _, film := range films {
		if film.Phase == phaseFirstScreen {
			report.FirstScreen.Films++
		}
	}
	outcomes := map[string]string{}
	for _, result := range report.Films {
		if result.Reason == "Kørslen blev afbrudt, før filmen kom til" {
			continue
		}
		report.Done++
		outcomes[result.IMDb] = result.Outcome
		switch {
		case result.Outcome == premeasureCovered:
			report.CoveredThisRun++
			report.Covered++
		case coveredOutcome(result.Outcome):
			report.Covered++
		default:
			report.Missing++
		}
		if result.Phase == phaseFirstScreen && coveredOutcome(result.Outcome) {
			report.FirstScreen.Covered++
		}
		for _, attempt := range result.Attempts {
			report.Preparations++
			report.PreparationsByIndexer[attempt.Indexer]++
		}
	}
	report.MeasureSet = u.measureSetNow(outcomes)
	report.FirstLists = u.firstListsSince(time.Now().Add(-24 * time.Hour))
}

// target is what a run measures: the film, or a series' first episode.
func (film premeasureFilm) target() target {
	if film.Kind == "series" {
		return target{Kind: "series", IMDb: film.ID, Season: 1, Episode: 1}
	}
	return target{Kind: "movie", IMDb: film.ID}
}
