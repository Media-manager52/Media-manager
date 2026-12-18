package stremio

import (
	"slices"
	"time"
)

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
