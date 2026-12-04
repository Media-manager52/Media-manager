package stremio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	watchHistoryVersion = 1
	maxWatchEntries     = 200
	maxSavedPacks       = 50
	watchHistoryFile    = "watch-history.json"
)

type watchEntry struct {
	Kind       string    `json:"kind"`
	IMDb       string    `json:"imdb"`
	Title      string    `json:"title"`
	Year       int       `json:"year,omitempty"`
	Season     int       `json:"season,omitempty"`
	Episode    int       `json:"episode,omitempty"`
	Release    string    `json:"release"`
	Indexer    string    `json:"indexer"`
	SeasonPack bool      `json:"season_pack,omitempty"`
	PlayedAt   time.Time `json:"played_at"`
}

type savedPack struct {
	Kind           string    `json:"kind"`
	IMDb           string    `json:"imdb"`
	Title          string    `json:"title"`
	Year           int       `json:"year,omitempty"`
	Season         int       `json:"season"`
	CompleteSeries bool      `json:"complete_series,omitempty"`
	Release        string    `json:"release"`
	Indexer        string    `json:"indexer"`
	URL            string    `json:"url"`
	Path           string    `json:"path"`
	Episode        int       `json:"episode"`
	PreparedAt     time.Time `json:"prepared_at"`
}

type watchHistory struct {
	Version   int          `json:"version"`
	UpdatedAt time.Time    `json:"updated_at"`
	Entries   []watchEntry `json:"entries"`
	Packs     []savedPack  `json:"packs"`
}

var (
	seasonPackTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])S([0-9]{1,2})(?:[.\s_-]|$)`)
	episodeTag    = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}E[0-9]{1,4}(?:[.\s_-]|$)`)
)

func isSeasonPack(title string) bool {
	return seasonPackTag.MatchString(title) && !episodeTag.MatchString(title)
}

func (u *usenetService) historyPath() string {
	return filepath.Join(u.a.cfg.UsenetStateDir, watchHistoryFile)
}

func (u *usenetService) loadWatchHistory() {
	raw, err := os.ReadFile(u.historyPath())
	if err != nil {
		return
	}
	var history watchHistory
	if json.Unmarshal(raw, &history) != nil || history.Version > watchHistoryVersion {
		return
	}
	now := time.Now()
	entries := history.Entries[:0]
	for _, entry := range history.Entries {
		if entry.IMDb == "" || entry.Title == "" || entry.PlayedAt.IsZero() || now.Sub(entry.PlayedAt) > 365*24*time.Hour {
			continue
		}
		entries = append(entries, entry)
	}
	packs := history.Packs[:0]
	scrubbed := false
	for _, pack := range history.Packs {
		if pack.IMDb == "" || pack.URL == "" || pack.Path == "" || now.Sub(pack.PreparedAt) > 30*24*time.Hour {
			continue
		}
		prepared, ok := preparedPath(pack.URL)
		if !ok {
			continue
		}
		if prepared != pack.URL {
			// Saved before Media Manager prepared streams: drop AltMount's
			// download key from the stored address.
			pack.URL, scrubbed = prepared, true
		}
		packs = append(packs, pack)
	}
	u.mu.Lock()
	u.history = watchHistory{Version: watchHistoryVersion, UpdatedAt: history.UpdatedAt, Entries: entries, Packs: packs}
	if scrubbed {
		u.saveWatchHistoryLocked()
	}
	u.mu.Unlock()
}

func (u *usenetService) saveWatchHistoryLocked() {
	u.history.Version = watchHistoryVersion
	u.history.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(u.history)
	if err != nil {
		return
	}
	if os.MkdirAll(u.a.cfg.UsenetStateDir, 0700) != nil {
		return
	}
	target := u.historyPath()
	temp := target + ".tmp"
	if os.WriteFile(temp, raw, 0600) == nil {
		_ = os.Rename(temp, target)
	}
}

func (u *usenetService) recordPlayback(info choiceInfo) {
	// The watch-history catalog shows IMDb posters and ids; a TMDB-only title
	// would render as a broken tile there.
	if !imdbPattern.MatchString(info.target.IMDb) || info.displayTitle == "" {
		return
	}
	entry := watchEntry{
		Kind:       info.target.Kind,
		IMDb:       info.target.IMDb,
		Title:      info.displayTitle,
		Year:       info.year,
		Season:     info.target.Season,
		Episode:    info.target.Episode,
		Release:    info.title,
		Indexer:    info.indexer,
		SeasonPack: info.seasonPack,
		PlayedAt:   time.Now().UTC(),
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, existing := range u.history.Entries {
		if existing.Kind == entry.Kind && existing.IMDb == entry.IMDb && existing.Season == entry.Season && existing.Episode == entry.Episode {
			// A player sends many range requests for the same episode. Do not
			// rewrite the history file for each one.
			if time.Since(existing.PlayedAt) < 2*time.Minute {
				return
			}
			entry.PlayedAt = time.Now().UTC()
			copy(u.history.Entries[1:i+1], u.history.Entries[:i])
			u.history.Entries[0] = entry
			u.saveWatchHistoryLocked()
			return
		}
	}
	u.history.Entries = append([]watchEntry{entry}, u.history.Entries...)
	if len(u.history.Entries) > maxWatchEntries {
		u.history.Entries = u.history.Entries[:maxWatchEntries]
	}
	u.saveWatchHistoryLocked()
}

func (u *usenetService) rememberPack(info choiceInfo, raw string) {
	if !info.seasonPack || info.target.Kind != "series" || info.target.IMDb == "" || info.target.Season < 1 {
		return
	}
	packPath, ok := preparedPath(raw)
	if !ok {
		return
	}
	completeSeries := multiSeasonTag.MatchString(info.title)
	season := info.target.Season
	pack := savedPack{
		Kind:           info.target.Kind,
		IMDb:           info.target.IMDb,
		Title:          info.displayTitle,
		Year:           info.year,
		Season:         season,
		CompleteSeries: completeSeries,
		Release:        info.title,
		Indexer:        info.indexer,
		URL:            packPath,
		Path:           packPath,
		Episode:        info.target.Episode,
		PreparedAt:     time.Now().UTC(),
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, existing := range u.history.Packs {
		if existing.Kind == pack.Kind && existing.IMDb == pack.IMDb && existing.Season == pack.Season && existing.CompleteSeries == pack.CompleteSeries && normalizeReleaseTitle(existing.Release) == normalizeReleaseTitle(pack.Release) {
			pack.PreparedAt = time.Now().UTC()
			u.history.Packs[i] = pack
			u.saveWatchHistoryLocked()
			return
		}
	}
	u.history.Packs = append([]savedPack{pack}, u.history.Packs...)
	if len(u.history.Packs) > maxSavedPacks {
		u.history.Packs = u.history.Packs[:maxSavedPacks]
	}
	u.saveWatchHistoryLocked()
}

func (u *usenetService) packedEpisode(info choiceInfo) (string, bool) {
	if !info.seasonPack || info.target.Kind != "series" || info.target.IMDb == "" {
		return "", false
	}
	u.mu.Lock()
	var pack savedPack
	found := false
	for _, candidate := range u.history.Packs {
		if candidate.Kind == info.target.Kind && candidate.IMDb == info.target.IMDb && (candidate.CompleteSeries || candidate.Season == info.target.Season) && normalizeReleaseTitle(candidate.Release) == normalizeReleaseTitle(info.title) {
			pack, found = candidate, true
			break
		}
	}
	u.mu.Unlock()
	if !found {
		return "", false
	}
	return u.episodeFromPack(pack, info.target.Season, info.target.Episode)
}

func episodeFilePattern(season, episode int) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`(?i)(?:^|[^0-9])S0?%dE0?%d(?:[^0-9]|$)`, season, episode))
}

func (u *usenetService) historyEntries(kind string) []watchEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	entries := make([]watchEntry, 0, len(u.history.Entries))
	for _, entry := range u.history.Entries {
		if entry.Kind == kind {
			entries = append(entries, entry)
		}
	}
	return entries
}

// A ready episode keeps the same opaque link across catalog refreshes. Include
// both its identity and exact path so different episodes/copies never alias.
func readyChoiceID(t target, prepared string) string {
	bytes := sha256.Sum256([]byte("ready-stream\x00" + t.Kind + "\x00" + t.stremioID() + "\x00" + prepared))
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16])
}

// savedPackStreams turns a previously played season pack into a stream before
// any provider search starts. This is the fast path for "next episode" after a
// pack has been prepared.
func (u *usenetService) savedPackStreams(t target) ([]map[string]any, bool) {
	if t.Kind != "series" || t.IMDb == "" || t.Season < 1 || t.Episode < 1 {
		return nil, false
	}
	u.mu.Lock()
	packs := append([]savedPack(nil), u.history.Packs...)
	u.mu.Unlock()
	sort.SliceStable(packs, func(i, j int) bool { return packs[i].PreparedAt.After(packs[j].PreparedAt) })
	for _, pack := range packs {
		if pack.Kind != t.Kind || pack.IMDb != t.IMDb || (!pack.CompleteSeries && pack.Season != t.Season) {
			continue
		}
		prepared, ok := u.episodeFromPack(pack, t.Season, t.Episode)
		if !ok {
			continue
		}
		id := readyChoiceID(t, prepared)
		info := choiceInfo{media: t.Kind + ":" + t.IMDb, indexer: pack.Indexer, title: pack.Release, displayTitle: pack.Title, year: pack.Year, target: t, seasonPack: true}
		// Save before exposing the URL: the player can make its first request
		// after this process restarts, without preparing the pack again.
		if err := u.persistReadyChoice(id, prepared, t, info); err != nil {
			continue
		}
		u.mu.Lock()
		if u.choices == nil || len(u.choices) >= 5000 {
			u.choices = map[string]choiceInfo{}
		}
		u.choices[id] = info
		u.mu.Unlock()
		packLabel := "Hele serien i én pakke"
		if !pack.CompleteSeries {
			packLabel = fmt.Sprintf("Hele sæson %d i én pakke", pack.Season)
		}
		release := usenetRelease{Title: pack.Release}
		card := streamCard{release: release, role: cardReady, ready: true, kids: u.a.cfg.KidsMode, pack: packLabel}
		hints := map[string]any{"notWebReady": true, "filename": pack.Release + ".mkv"}
		if group := releaseBingeGroup(release); group != "" {
			hints["bingeGroup"] = group
		}
		return []map[string]any{{
			"name":          card.name(),
			"title":         card.text(),
			"url":           u.a.baseURL() + "/usenet/" + id,
			"behaviorHints": hints,
		}}, true
	}
	return nil, false
}

// episodeFromPack returns the stream URL for one episode inside an already
// extracted pack. It only uses the AltMount mount path, never a provider.
func (u *usenetService) episodeFromPack(pack savedPack, season, episode int) (string, bool) {
	prepared, ok := preparedPath(pack.URL)
	if !ok {
		return "", false
	}
	relative := strings.TrimPrefix(prepared, "/")
	if _, err := containedPath(u.a.cfg.AltMountRoot, relative); err != nil {
		return "", false
	}
	if pack.Season == season && pack.Episode == episode {
		return prepared, true
	}
	// Search from the release root: AltMount puts each prepared NZB in its own
	// folder under the category (<category>/<release>/...), and the episode
	// files may sit directly in it, in a release-name folder or in Season N
	// folders. Never search above that folder: the category holds every other
	// prepared release, and a match there plays a different show.
	packRel, ok := packRootOf(relative)
	if !ok {
		return "", false
	}
	packRoot, err := containedPath(u.a.cfg.AltMountRoot, strings.TrimPrefix(packRel, "/"))
	if err != nil {
		return "", false
	}
	want := episodeFilePattern(season, episode)
	found := ""
	err = filepath.WalkDir(packRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			relativeToRoot, relErr := filepath.Rel(packRoot, current)
			if relErr == nil && strings.Count(relativeToRoot, string(filepath.Separator)) > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if videoTypes[strings.ToLower(path.Ext(entry.Name()))] == "" || !want.MatchString(entry.Name()) {
			return nil
		}
		found = current
		return fs.SkipAll
	})
	if err != nil || found == "" {
		return "", false
	}
	relativeToRoot, err := filepath.Rel(packRoot, found)
	if err != nil {
		return "", false
	}
	next := "/" + strings.TrimPrefix(path.Join(packRel, filepath.ToSlash(relativeToRoot)), "/")
	if u.validPrepared(next) {
		return next, true
	}
	return "", false
}

// historyCatalog exposes the local, owner-only playback history. It is not a
// provider catalog: it never calls Plex, Media Manager or an indexer.
func (a *addon) historyCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	if a.usenet == nil {
		http.NotFound(w, r)
		return
	}
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	entries := a.usenet.historyEntries(kind)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].PlayedAt.After(entries[j].PlayedAt) })
	seen := map[string]bool{}
	metas := make([]map[string]any, 0, catalogPageSize)
	for _, entry := range entries {
		if !a.kidsAllowed(target{Kind: entry.Kind, IMDb: entry.IMDb}) {
			continue
		}
		if seen[entry.IMDb] || (search != "" && !strings.Contains(strings.ToLower(entry.Title), search)) {
			continue
		}
		seen[entry.IMDb] = true
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= catalogPageSize {
			break
		}
		poster := "https://images.metahub.space/poster/medium/" + entry.IMDb + "/img"
		if event, ok := a.ufcEventByID(r.Context(), entry.IMDb); ok {
			meta, _ := a.ufcMeta(event, false)
			poster, _ = meta["poster"].(string)
		} else if show, ok := a.wrestlingEventByID(r.Context(), entry.IMDb); ok && show.Poster != "" {
			poster = show.Poster
		} else if fight, ok := a.boxingFightByID(entry.IMDb); ok {
			poster = firstNonEmpty(fight.Poster, boxingFallbackPoster)
		}
		releaseInfo := ""
		name := entry.Title
		if entry.Year > 0 {
			releaseInfo = strconv.Itoa(entry.Year)
		}
		description := entry.Release
		if entry.Kind == "series" {
			description = fmt.Sprintf("S%02dE%02d · %s", entry.Season, entry.Episode, entry.Release)
		}
		if item, ok := a.currentSnapshot().Lookup(entry.IMDb); ok {
			if item.Name != "" {
				name = item.Name
			}
			if item.Poster != "" {
				poster = item.Poster
			}
			if item.ReleaseInfo != "" {
				releaseInfo = item.ReleaseInfo
			}
		}
		meta := map[string]any{"id": entry.IMDb, "type": kind, "name": name, "poster": poster}
		if releaseInfo != "" {
			meta["releaseInfo"] = releaseInfo
		}
		if description != "" {
			meta["description"] = description
		}
		metas = append(metas, meta)
	}
	writeJSON(w, http.StatusOK, 0, map[string]any{"metas": metas})
}

func (a *addon) historyManifestRows(extra []map[string]any) []map[string]any {
	if a.usenet == nil {
		return nil
	}
	return []map[string]any{
		{"type": "movie", "id": "history-movies", "name": "Fortsæt film", "extra": extra},
		{"type": "series", "id": "history-series", "name": "Fortsæt serier", "extra": extra},
	}
}

// packRootOf returns the release folder (<category>/<release>) that holds a
// prepared file, so sibling episodes are only looked up inside the same pack.
func packRootOf(relative string) (string, bool) {
	parts := strings.Split(strings.Trim(path.Clean(relative), "/"), "/")
	// category, release folder and at least the file itself.
	if len(parts) < 3 || parts[0] == "." || parts[0] == ".." || parts[1] == ".." {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}
