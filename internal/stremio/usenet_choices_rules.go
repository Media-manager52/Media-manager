package stremio

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"time"
)

// rememberChoice registers a release a list may show. A background search
// (pre-measuring) marks its new choices, so they are forgotten before any a
// viewer was shown. Return the lookup result so ranking does not walk
// the same season directory a second time for each indexer.
func (u *usenetService) rememberChoice(release usenetRelease, t target, displayTitle string, year int, background bool) streamEntry {
	return u.rememberChoiceWithHealth(context.Background(), release, t, displayTitle, year, background, nil)
}

// noteLastResort corrects a remembered choice once its languages are settled.
func (u *usenetService) noteLastResort(release usenetRelease) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if info, ok := u.choices[release.ID]; ok && info.lastResort != release.lastResort {
		info.lastResort = release.lastResort
		u.choices[release.ID] = info
	}
}

func (u *usenetService) rememberChoiceWithHealth(ctx context.Context, release usenetRelease, t target, displayTitle string, year int, background bool, healthChecked map[string]bool) streamEntry {
	size, _ := strconv.ParseInt(release.value("size"), 10, 64)
	forecast := u.forecast(t, release, year, false)
	u.mu.Lock()
	previous, known := u.choices[release.ID]
	if !known {
		u.capChoicesLocked(background)
	}
	background = background && (!known || previous.background)
	info := choiceInfo{uploadKey: release.UploadKey, cached: release.Cached, unreadable: release.Unreadable, forecast: forecast,
		resolution: qualityFromFacts(release), background: background, seenAt: time.Now(),
		media: t.Kind + ":" + t.IMDb, indexer: release.Indexer, title: release.Title, displayTitle: displayTitle,
		evidence: release.subtitleLabel(), size: size, healthKey: releaseHealthKey(release), year: year, target: t,
		seasonPack:  release.value("release_scope") == "season_pack" || isSeasonPack(release.Title),
		danishAudio: measuredDanishAudio(release) || !isMeasured(release) && hasDanishAudio(release), measured: isMeasured(release), measuredPath: measuredPath(release),
		needsDolbyVision: needsDolbyVision(release),
		lastResort:       release.lastResort,
	}
	if info.measured {
		info.audio, info.subtitles = release.values("audio_languages"), release.values("subtitle_languages")
		if release.value("program_audio") == "unknown" {
			info.audio = nil
		}
	}
	info.preferredPack = info.seasonPack && preferredPack(streamEntry{release: release, completeSeries: coversSeveralSeasons(release.Title)})
	u.choices[release.ID] = info
	u.mu.Unlock()
	var raw string
	var ready bool
	if info.seasonPack {
		raw, ready = u.packedEpisode(info)
	} else {
		raw, ready = u.preparedFor(info.title)
	}
	if ready && !u.checkPreparedHealthy(ctx, raw, info, healthChecked) {
		raw, ready = "", false
	}
	// A measured copy is only bound to the prepared file it was measured
	// from: its card states that file's languages.
	if ready && releaseIDPattern.MatchString(release.ID) && u.validPrepared(raw) && (!info.measured || measuredUpload(info.measuredPath, raw, info.seasonPack)) {
		if err := u.persistReadyChoice(release.ID, raw, t, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
	return streamEntry{release: release, ready: ready, size: size, completeSeries: coversSeveralSeasons(release.Title)}
}
func (u *usenetService) rememberPrepared(raw, title string) {
	urlTitle := releaseTitleFromURL(raw)
	if title == "" {
		title = urlTitle
	}
	if title == "" || isSeasonPack(title) || (urlTitle != "" && isSeasonPack(urlTitle)) {
		return
	}
	u.mu.Lock()
	u.rememberPreparedLocked(title, raw)
	u.mu.Unlock()
}

func (u *usenetService) rememberPreparedLocked(title, raw string) {
	key := normalizeReleaseTitle(title)
	if old, ok := u.preparedTitles[key]; ok && old != raw {
		u.forgetPreparedSizeLocked(old)
	}
	u.preparedTitles[key] = raw
}

func (u *usenetService) forgetPreparedSizeLocked(raw string) {
	if raw == "" {
		return
	}
	delete(u.preparedSizes, raw)
	if prepared, ok := preparedPath(raw); ok {
		delete(u.preparedSizes, prepared)
		delete(u.sizing, prepared)
	}
}

func (u *usenetService) evictPreparedLocked(title string) {
	key := normalizeReleaseTitle(title)
	if raw, ok := u.preparedTitles[key]; ok {
		u.forgetPreparedSizeLocked(raw)
	}
	delete(u.preparedTitles, key)
}

func (u *usenetService) evictPrepared(title string) {
	if title == "" {
		return
	}
	u.mu.Lock()
	u.evictPreparedLocked(title)
	u.mu.Unlock()
	u.forgetPremeasured(title, "")
}
func (u *usenetService) listedChoice(id string) choiceInfo {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.choices[id]
}

func (u *usenetService) choice(id string) choiceInfo {
	info := u.listedChoice(id)
	if info.target.Kind == "" && releaseIDPattern.MatchString(id) {
		var saved preparedStream
		if raw, err := os.ReadFile(u.recordPath(id)); err == nil && json.Unmarshal(raw, &saved) == nil && saved.Target != nil {
			if saved.Choice != nil {
				info = saved.Choice.choice(*saved.Target)
			}
			info.target = *saved.Target
			info.media = info.target.Kind + ":" + info.target.IMDb
		}
	}
	return info
}
func (u *usenetService) preparedFor(title string) (string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	raw, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	return raw, ok
}

// fallback returns an already prepared release for the same media when the
// selected NZB cannot be retrieved. It never substitutes a release without
// explicit Danish subtitle evidence.
func (u *usenetService) fallback(id string) (string, choiceInfo, bool) {
	u.mu.Lock()
	failed, ok := u.choices[id]
	if !ok || !danishSubtitleEvidence(failed.evidence) {
		u.mu.Unlock()
		return "", choiceInfo{}, false
	}
	type candidateEntry struct {
		raw  string
		info choiceInfo
	}
	var candidates []candidateEntry
	for otherID, candidate := range u.choices {
		if otherID == id || !samePlaybackTarget(failed, candidate) || !danishSubtitleEvidence(candidate.evidence) || u.blockedLocked(candidate.healthKey) ||
			releaseBannedFor(failed.target, candidate.title) || releaseFailedFor(failed.target, candidate.title) {
			continue
		}
		if candidate.seasonPack {
			candidates = append(candidates, candidateEntry{info: candidate})
			continue
		}
		if raw, ok := u.preparedTitles[normalizeReleaseTitle(candidate.title)]; ok {
			candidates = append(candidates, candidateEntry{raw: raw, info: candidate})
		}
	}
	u.mu.Unlock()
	best := ""
	bestSize := int64(0)
	var bestInfo choiceInfo
	for _, entry := range candidates {
		raw := entry.raw
		if entry.info.seasonPack {
			var ok bool
			raw, ok = u.packedEpisode(entry.info)
			if !ok {
				continue
			}
		}
		if entry.info.measured && !measuredUpload(entry.info.measuredPath, raw, entry.info.seasonPack) {
			continue
		}
		if best == "" || entry.info.size > 0 && (bestSize == 0 || entry.info.size < bestSize) {
			best, bestSize = raw, entry.info.size
			bestInfo = entry.info
		}
	}
	return best, bestInfo, best != ""
}
