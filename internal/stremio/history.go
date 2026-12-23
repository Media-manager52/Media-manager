package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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
	// seasonExtrasTag is a season's bonus material; seasonPartTag is a season
	// released in parts (S04.Part.1).
	seasonExtrasTag   = regexp.MustCompile(`(?i)(?:^|[.\s_])S[0-9]{1,3}[.\s_-]+(?:extras?|bonus|featurettes?|special[.\s_-]features)(?:[.\s_-]|$)`)
	seasonPartTag     = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]+(?:part|pt|vol|volume)[.\s_-]?(?:[0-9]{1,2}|i{1,3}|one|two|three|four)(?:[.\s_-]|$)`)
	seasonPackTag     = regexp.MustCompile(`(?i)(?:^|[.\s_-])S([0-9]{1,2})(?:[.\s_-]|$)`)
	episodeTag        = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]?E[0-9]{1,4}(?:[.\s_-]|$)`)
	episodeRangeTag   = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]?E[0-9]{1,4}(?:[.\s_-]*-[.\s_-]*[Ee][0-9]{1,4}|-[0-9]{1,3}|E[0-9]{1,4})(?:[.\s_-]|$)`)
	completeSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:complete[.\s_-]+(?:(?:first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|[0-9]{1,2}(?:st|nd|rd|th)?)[.\s_-]+)?seasons?|season[.\s_-]+(?:[0-9]{1,2}[.\s_-]+)?complete|complete[.\s_-]+series)(?:[.\s_-]|$)`)
	namedSeasonTag    = regexp.MustCompile(`(?i)(?:^|[.\s_-])season[.\s_-]+[0-9]{1,2}(?:[.\s_-]|$)`)
	namedEpisodeTag   = regexp.MustCompile(`(?i)(?:^|[.\s_-])episode[.\s_-]+[0-9]{1,4}(?:[.\s_-]|$)`)
)

func isSeasonPack(title string) bool {
	if seasonExtrasTag.MatchString(title) {
		return false
	}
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
