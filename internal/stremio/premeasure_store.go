package stremio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// What pre-measuring keeps in the kids state folder (premeasure/): the
// covered films with their prepared file, each night's report, and a line per
// kids movie list a viewer opened.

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
		if film.Release == "" || isSeasonPack(film.Release) {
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
	u.premeasured.mu.Lock()
	for imdb, film := range u.premeasured.films {
		films[imdb] = film
	}
	u.premeasured.films = films
	u.premeasured.mu.Unlock()
	if restored > 0 {
		// Lists built before the files were restored showed them not ready.
		u.a.invalidateStreams()
	}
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
		ready = ok && (info.measuredPath == "" || info.measuredPath == raw) && u.validPrepared(raw)
	}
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
	record := firstListRecord{At: now.UTC(), Viewer: viewer, IMDb: t.IMDb, FirstToday: first, ReadyDanish: ready, LibraryDanish: libraryDanish, Premeasured: premeasured}
	if err := u.appendPremeasureLine("first-lists.jsonl", record, firstListsMaxBytes); err != nil {
		logf("premeasure: could not record a list: %v", err)
	}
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
	}
	return summary
}
