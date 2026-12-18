package stremio

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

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
