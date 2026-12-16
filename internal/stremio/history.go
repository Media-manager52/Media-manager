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
	"slices"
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
	Kind           string       `json:"kind"`
	IMDb           string       `json:"imdb"`
	Title          string       `json:"title"`
	Year           int          `json:"year,omitempty"`
	Season         int          `json:"season"`
	CompleteSeries bool         `json:"complete_series,omitempty"`
	Release        string       `json:"release"`
	Indexer        string       `json:"indexer"`
	URL            string       `json:"url"`
	Path           string       `json:"path"`
	Episode        int          `json:"episode"`
	PreparedAt     time.Time    `json:"prepared_at"`
	Evidence       string       `json:"evidence,omitempty"`
	DanishAudio    bool         `json:"danish_audio,omitempty"`
	Size           int64        `json:"size,omitempty"`
	OtherTracks    []packTracks `json:"other_tracks,omitempty"`
	// The latest measurement belongs to MeasuredPath.
	Measured     bool   `json:"measured,omitempty"`
	MeasuredPath string `json:"measured_path,omitempty"`
	// MeasuredSeason: a whole-series pack's measurement holds only for the
	// season it was read from.
	MeasuredSeason     int      `json:"measured_season,omitempty"`
	MeasuredResolution string   `json:"measured_resolution,omitempty"`
	AudioLanguages     []string `json:"audio_languages,omitempty"`
	SubtitleLanguages  []string `json:"subtitle_languages,omitempty"`
}

type watchHistory struct {
	Version   int          `json:"version"`
	UpdatedAt time.Time    `json:"updated_at"`
	Entries   []watchEntry `json:"entries"`
	Packs     []savedPack  `json:"packs"`
}

var (
	seasonPackTag     = regexp.MustCompile(`(?i)(?:^|[.\s_-])S([0-9]{1,2})(?:[.\s_-]|$)`)
	episodeTag        = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]?E[0-9]{1,4}(?:[.\s_-]|$)`)
	episodeRangeTag   = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]?E[0-9]{1,4}(?:[.\s_-]*-[.\s_-]*[Ee][0-9]{1,4}|-[0-9]{1,3}|E[0-9]{1,4})(?:[.\s_-]|$)`)
	completeSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:complete[.\s_-]+(?:(?:first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|[0-9]{1,2}(?:st|nd|rd|th)?)[.\s_-]+)?seasons?|season[.\s_-]+(?:[0-9]{1,2}[.\s_-]+)?complete|complete[.\s_-]+series)(?:[.\s_-]|$)`)
	namedSeasonTag    = regexp.MustCompile(`(?i)(?:^|[.\s_-])season[.\s_-]+[0-9]{1,2}(?:[.\s_-]|$)`)
	namedEpisodeTag   = regexp.MustCompile(`(?i)(?:^|[.\s_-])episode[.\s_-]+[0-9]{1,4}(?:[.\s_-]|$)`)
)

func isSeasonPack(title string) bool {
	if episodeRangeTag.MatchString(title) || completeSeasonTag.MatchString(title) {
		return true
	}
	if episodeTag.MatchString(title) || namedEpisodeTag.MatchString(title) {
		return false
	}
	return seasonPackTag.MatchString(title) || namedSeasonTag.MatchString(title)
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
	var version uint64
	var snapshot watchHistory
	if scrubbed {
		version, snapshot = u.queueWatchHistoryLocked()
	}
	u.mu.Unlock()
	u.writeWatchHistory(version, snapshot)
}

// queueWatchHistoryLocked updates the history stamp and returns a snapshot
// for the caller to write after releasing u.mu.
func (u *usenetService) queueWatchHistoryLocked() (uint64, watchHistory) {
	u.history.Version = watchHistoryVersion
	u.history.UpdatedAt = time.Now().UTC()
	u.historyFileVersion++
	snapshot := u.history
	snapshot.Entries = append([]watchEntry(nil), u.history.Entries...)
	snapshot.Packs = append([]savedPack(nil), u.history.Packs...)
	return u.historyFileVersion, snapshot
}

// writeWatchHistory writes a history snapshot outside u.mu. Ordered versions
// ensure an older snapshot can never overwrite a newer one.
func (u *usenetService) writeWatchHistory(version uint64, snapshot watchHistory) {
	if version == 0 {
		return
	}
	save := func() error {
		if err := os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
			return err
		}
		return writeJSONState(u.historyPath(), snapshot, 0o600)
	}
	if err := u.historyFileWriter.write(version, save); err != nil {
		logf("watch-history snapshot failed: %v", err)
		u.historyRetrier.schedule(version, func() error { return u.historyFileWriter.write(version, save) })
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
	var version uint64
	var snapshot watchHistory
	updated := false
	for i, existing := range u.history.Entries {
		if existing.Kind == entry.Kind && existing.IMDb == entry.IMDb && existing.Season == entry.Season && existing.Episode == entry.Episode {
			// A player sends many range requests for the same episode. Do not
			// rewrite the history file for each one.
			if time.Since(existing.PlayedAt) < 2*time.Minute {
				u.mu.Unlock()
				return
			}
			entry.PlayedAt = time.Now().UTC()
			copy(u.history.Entries[1:i+1], u.history.Entries[:i])
			u.history.Entries[0] = entry
			updated = true
			break
		}
	}
	if !updated {
		u.history.Entries = append([]watchEntry{entry}, u.history.Entries...)
		if len(u.history.Entries) > maxWatchEntries {
			u.history.Entries = u.history.Entries[:maxWatchEntries]
		}
	}
	version, snapshot = u.queueWatchHistoryLocked()
	u.mu.Unlock()
	u.writeWatchHistory(version, snapshot)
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
		Evidence:       info.evidence,
		DanishAudio:    info.danishAudio,
		Size:           info.size,
	}
	if info.measured {
		// What the card showed was measured, not named: it must not stand
		// as the pack's name evidence (a whole-series pack's other seasons
		// fall back to that).
		pack.Evidence, pack.DanishAudio = "", false
	}
	if info.measured && measuredUpload(info.measuredPath, packPath, true) {
		// Preserve the measured file separately from the playback path.
		pack.Measured, pack.MeasuredPath, pack.MeasuredSeason = true, info.measuredPath, season
		pack.AudioLanguages, pack.SubtitleLanguages = info.audio, info.subtitles
		pack.MeasuredResolution = info.resolution
	}
	u.mu.Lock()
	var version uint64
	var snapshot watchHistory
	replaced := false
	for i, existing := range u.history.Packs {
		if existing.Kind == pack.Kind && existing.IMDb == pack.IMDb && existing.CompleteSeries == pack.CompleteSeries && (existing.CompleteSeries || existing.Season == pack.Season) && normalizeReleaseTitle(existing.Release) == normalizeReleaseTitle(pack.Release) {
			// Only the same prepared upload keeps what was known about the
			// saved one: a same-named copy from another NZB may differ.
			if measuredUpload(existing.Path, pack.Path, true) {
				if pack.Evidence == "" {
					pack.Evidence = existing.Evidence
				}
				if !pack.DanishAudio {
					pack.DanishAudio = existing.DanishAudio
				}
				if pack.Size == 0 {
					pack.Size = existing.Size
				}
				pack.keepTracks(existing)
			}
			pack.PreparedAt = time.Now().UTC()
			u.history.Packs[i] = pack
			replaced = true
			break
		}
	}
	if !replaced {
		u.history.Packs = append([]savedPack{pack}, u.history.Packs...)
		if len(u.history.Packs) > maxSavedPacks {
			u.history.Packs = u.history.Packs[:maxSavedPacks]
		}
	}
	version, snapshot = u.queueWatchHistoryLocked()
	u.mu.Unlock()
	u.writeWatchHistory(version, snapshot)
}

// rememberPackMeasurement gives a saved pack the languages Media Manager
// measured from one of its episode files after the pack was saved.
func (u *usenetService) rememberPackMeasurement(info choiceInfo) {
	if !info.seasonPack || !info.measured || info.target.Kind != "series" {
		return
	}
	u.mu.Lock()
	changed := false
	var version uint64
	var snapshot watchHistory
	for i, pack := range u.history.Packs {
		if pack.Kind != info.target.Kind || pack.IMDb != info.target.IMDb || (!pack.CompleteSeries && pack.Season != info.target.Season) ||
			normalizeReleaseTitle(pack.Release) != normalizeReleaseTitle(info.title) || !measuredUpload(info.measuredPath, pack.Path, true) {
			continue
		}
		if pack.Measured && measuredUpload(pack.MeasuredPath, info.measuredPath, false) && pack.MeasuredSeason == info.target.Season && pack.MeasuredResolution == info.resolution && slices.Equal(pack.AudioLanguages, info.audio) && slices.Equal(pack.SubtitleLanguages, info.subtitles) {
			continue
		}
		pack.Measured, pack.MeasuredPath, pack.MeasuredSeason = true, info.measuredPath, info.target.Season
		pack.AudioLanguages, pack.SubtitleLanguages = info.audio, info.subtitles
		pack.MeasuredResolution = info.resolution
		pack.keepTracks(u.history.Packs[i])
		u.history.Packs[i] = pack
		changed = true
	}
	if changed {
		version, snapshot = u.queueWatchHistoryLocked()
	}
	u.mu.Unlock()
	u.writeWatchHistory(version, snapshot)
	u.rememberCoveredPackMeasurement(info)
}

// A more recent copy in watch history takes precedence over catalogue state.
func (u *usenetService) packFor(t target, title string) (savedPack, bool) {
	name := normalizeReleaseTitle(title)
	u.mu.Lock()
	for _, p := range u.history.Packs {
		if p.Kind == t.Kind && p.IMDb == t.IMDb && (p.CompleteSeries || p.Season == t.Season) && normalizeReleaseTitle(p.Release) == name {
			u.mu.Unlock()
			return p, true
		}
	}
	u.mu.Unlock()
	p, ok := u.coveredPack(t)
	return p, ok && normalizeReleaseTitle(p.Release) == name
}

func (u *usenetService) packedEpisode(info choiceInfo) (string, bool) {
	if !info.seasonPack || info.target.Kind != "series" || info.target.IMDb == "" {
		return "", false
	}
	pack, found := u.packFor(info.target, info.title)
	if !found {
		return "", false
	}
	return u.episodeFromPack(pack, info.target.Season, info.target.Episode)
}

var (
	packEpisodeToken   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S0*([0-9]{1,3})[.\s_-]?E0*([0-9]{1,4})((?:[.\s_-]*-[.\s_-]*(?:E0*[0-9]{1,4}|0*[0-9]{1,3})|[.\s_-]*E0*[0-9]{1,4})*)(?:[^a-z0-9]|$)`)
	packEpisodeTail    = regexp.MustCompile(`(?i)(-[.\s_-]*E?|E)0*([0-9]{1,4})`)
	packAlwaysExtraTag = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:samples?|featurettes?)(?:$|[^a-z0-9])`)
	packNamedExtraTag  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:trailers?|extras?)(?:$|[^a-z0-9])`)
)

func isPackExtraDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "trailer", "trailers", "extra", "extras", "featurette", "featurettes":
		return true
	}
	return false
}

func isPackExtraFile(name, release string, matchStart int) bool {
	stem := strings.TrimSuffix(name, path.Ext(name))
	if packAlwaysExtraTag.MatchString(stem) {
		return true
	}
	if matchStart >= 0 && matchStart <= len(stem) && packNamedExtraTag.MatchString(stem[matchStart:]) {
		return true
	}
	return packNamedExtraTag.MatchString(stem) && !packNamedExtraTag.MatchString(release)
}

func matchPackEpisode(name string, season, episode int) (bool, int) {
	stem := strings.TrimSuffix(name, path.Ext(name))
	for offset := 0; offset < len(stem); {
		loc := packEpisodeToken.FindStringSubmatchIndex(stem[offset:])
		if loc == nil {
			return false, -1
		}
		s, sErr := strconv.Atoi(stem[offset+loc[2] : offset+loc[3]])
		first, eErr := strconv.Atoi(stem[offset+loc[4] : offset+loc[5]])
		tail := stem[offset+loc[6] : offset+loc[7]]
		if sErr == nil && eErr == nil && s == season && episodeRangeContains(first, tail, episode) {
			return true, offset + loc[0]
		}
		next := offset + loc[5]
		if loc[7] > loc[5] {
			next = offset + loc[7]
		}
		if next <= offset {
			next = offset + 1
		}
		offset = next
	}
	return false, -1
}

func episodeRangeContains(first int, tail string, want int) bool {
	if want == first {
		return true
	}
	if tail == "" {
		return false
	}
	for _, match := range packEpisodeTail.FindAllStringSubmatch(tail, -1) {
		sep := strings.ToLower(match[1])
		num, err := strconv.Atoi(match[2])
		if err != nil || num <= first {
			continue
		}
		if strings.HasPrefix(sep, "-") {
			if !strings.Contains(sep, "e") && num-first > 30 {
				continue
			}
			if first <= want && want <= num {
				return true
			}
		} else if want == num {
			return true
		}
	}
	return false
}

func savedPackRelease(pack savedPack, season int) usenetRelease {
	release := usenetRelease{Title: pack.Release}
	if pack.Measured && (!pack.CompleteSeries || pack.MeasuredSeason == season) {
		// What the measured episode's file holds, not the name.
		release.Facts = append(release.Facts, releaseFact{Name: measuredFactName, Values: []string{"ffprobe"}, State: "observed"},
			releaseFact{Name: measuredPathName, Values: []string{pack.MeasuredPath}, State: "observed"})
		if len(pack.AudioLanguages) > 0 {
			release.Facts = append(release.Facts, releaseFact{Name: "audio_languages", Values: pack.AudioLanguages, State: "observed"})
		}
		if len(pack.SubtitleLanguages) > 0 {
			release.Facts = append(release.Facts, releaseFact{Name: "subtitle_languages", Values: pack.SubtitleLanguages, State: "observed"})
		}
		if pack.Size > 0 {
			release.Facts = append(release.Facts, releaseFact{Name: "size", Values: []string{strconv.FormatInt(pack.Size, 10)}, State: "observed"})
		}
		return release
	}
	switch {
	case strings.Contains(pack.Evidence, "Indexer reported") || strings.Contains(pack.Evidence, "Verified"):
		release.Facts = append(release.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"})
	case strings.Contains(pack.Evidence, "Release tag"):
		release.Facts = append(release.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"da"}, State: "inferred"})
	case strings.Contains(pack.Evidence, "Conflicting"):
		release.Facts = append(release.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"da"}, State: "conflicting"})
	case strings.Contains(pack.Evidence, "Not listed by indexer"):
		release.Facts = append(release.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"und"}, State: "observed"})
	}
	if pack.DanishAudio {
		release.Facts = append(release.Facts, releaseFact{Name: "audio_languages", Values: []string{"da"}, State: "observed"})
	}
	if pack.Size > 0 {
		release.Facts = append(release.Facts, releaseFact{Name: "size", Values: []string{strconv.FormatInt(pack.Size, 10)}, State: "observed"})
	}
	return release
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
	return u.savedPackCards(t, false)
}

func (u *usenetService) savedPackCards(t target, requireDanishSpeech bool) ([]map[string]any, bool) {
	if t.Kind != "series" || t.IMDb == "" || t.Season < 1 || t.Episode < 1 {
		return nil, false
	}
	u.mu.Lock()
	packs := append([]savedPack(nil), u.history.Packs...)
	u.mu.Unlock()
	if covered, ok := u.coveredPack(t); ok && !slices.ContainsFunc(packs, func(p savedPack) bool {
		return p.IMDb == t.IMDb && (p.CompleteSeries || p.Season == t.Season) && normalizeReleaseTitle(p.Release) == normalizeReleaseTitle(covered.Release)
	}) {
		packs = append(packs, covered)
	}
	sort.SliceStable(packs, func(i, j int) bool { return packs[i].PreparedAt.After(packs[j].PreparedAt) })
	for _, pack := range packs {
		if pack.Kind != t.Kind || pack.IMDb != t.IMDb || (!pack.CompleteSeries && pack.Season != t.Season) {
			continue
		}
		if releaseBannedFor(t, pack.Release) || releaseFailedFor(t, pack.Release) {
			continue
		}
		prepared, ok := u.episodeFromPack(pack, t.Season, t.Episode)
		if !ok {
			continue
		}
		id := readyChoiceID(t, prepared)
		release, inherited := pack.episodeRelease(t.Season, prepared)
		if requireDanishSpeech && (!isMeasured(release) || !hasDanishAudio(release)) {
			continue
		}
		info := choiceInfo{resolution: qualityFromFacts(release), needsDolbyVision: needsDolbyVision(release), media: t.Kind + ":" + t.IMDb, indexer: pack.Indexer, title: pack.Release, displayTitle: pack.Title, evidence: release.subtitleLabel(), size: pack.Size, year: pack.Year, target: t, seasonPack: true,
			danishAudio: hasDanishAudio(release), measured: isMeasured(release), measuredPath: measuredPath(release), audio: release.values("audio_languages"), subtitles: release.values("subtitle_languages")}
		// Save before exposing the URL: the player can make its first request
		// after this process restarts, without preparing the pack again.
		if err := u.persistReadyChoice(id, prepared, t, info); err != nil {
			continue
		}
		u.mu.Lock()
		u.capChoicesLocked(false)
		info.seenAt = time.Now()
		u.choices[id] = info
		u.mu.Unlock()
		packLabel := "Hele serien i én pakke"
		if !pack.CompleteSeries {
			packLabel = fmt.Sprintf("Hele sæson %d i én pakke", pack.Season)
		}
		if inherited {
			packLabel += " · Sprog fra sæsonpakken"
		}
		card := streamCard{inherited: inherited, compact: u.a.cfg.ReadyFirst, release: release, role: cardReady, ready: true, kids: u.a.cfg.KidsMode, size: pack.Size, pack: packLabel}
		hints := map[string]any{"notWebReady": true, "filename": pack.Release + ".mkv"}
		if pack.Size > 0 {
			hints["videoSize"] = pack.Size
		}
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
		if u.isBlocked(fileHealthKey(prepared)) {
			return "", false
		}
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
	found := ""
	bestSize := int64(-1)
	err = filepath.WalkDir(packRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			if current != packRoot && isPackExtraDir(entry.Name()) {
				return filepath.SkipDir
			}
			relativeToRoot, relErr := filepath.Rel(packRoot, current)
			if relErr == nil && strings.Count(relativeToRoot, string(filepath.Separator)) > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if videoTypes[strings.ToLower(path.Ext(entry.Name()))] == "" {
			return nil
		}
		matched, matchStart := matchPackEpisode(entry.Name(), season, episode)
		if !matched || isPackExtraFile(entry.Name(), pack.Release, matchStart) {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		if found == "" || info.Size() > bestSize {
			found, bestSize = current, info.Size()
		}
		return nil
	})
	if err != nil || found == "" {
		return "", false
	}
	relativeToRoot, err := filepath.Rel(packRoot, found)
	if err != nil {
		return "", false
	}
	next := "/" + strings.TrimPrefix(path.Join(packRel, filepath.ToSlash(relativeToRoot)), "/")
	if u.validPrepared(next) && !u.isBlocked(fileHealthKey(next)) {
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
