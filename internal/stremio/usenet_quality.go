package stremio

import (
	"os"
	"regexp"
	"strings"
)

// Release quality: how a release is ranked, described and labelled on a
// stream card, from Media Manager's facts and the release name.

func (r usenetRelease) values(name string) []string {
	for _, f := range r.Facts {
		if f.Name == name && (f.State == "observed" || f.State == "inferred") {
			return f.Values
		}
	}
	return nil
}
func (r usenetRelease) value(name string) string { return strings.Join(r.values(name), " / ") }
func (r usenetRelease) subtitleLabel() string {
	if isMeasured(r) {
		// The file's embedded subtitles were read: a name tag such as
		// NORDiC no longer counts, and none means none.
		if hasDanish(r.values("subtitle_languages")) {
			return "🇩🇰 Danish subtitles · Verified"
		}
		return "Danish subtitles · Not listed by indexer"
	}
	observedWithoutDanish := false
	for _, f := range r.Facts {
		if f.Name != "subtitle_languages" {
			continue
		}
		if f.State == "conflicting" {
			return "Danish subtitles · Conflicting information"
		}
		for _, v := range f.Values {
			if v == "da" {
				if f.State == "observed" {
					return "🇩🇰 Danish subtitles · Indexer reported"
				}
				if f.State == "inferred" {
					return "🇩🇰 Danish subtitles · Release tag"
				}
			}
		}
		if f.State == "observed" && len(f.Values) > 0 {
			observedWithoutDanish = true
		}
	}
	// NORDiC/NorTekst/DANSUB are scene release tags, not inspected tracks.
	// They are useful evidence, but are deliberately labelled as a release tag.
	if hasDanishSubtitleTag(r.Title) {
		return "🇩🇰 Danish subtitles · Release tag"
	}
	if observedWithoutDanish {
		return "Danish subtitles · Not listed by indexer"
	}
	return "Danish subtitles · Unknown"
}

var danishSubtitleTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(nortekst|norvid|dansub|dksubs|dan-sub)(?:[.\s_-]|$)`)
var danishExactTag = regexp.MustCompile(`(?:^|[.\s_-])(?:DANiSH|DANISH|NORDiC|NORDIC|DANSK)(?:[.\s_-]|$)`)

// danishWordTag is also a word in titles ("Nordic Noir", "Dansk Melodi Grand
// Prix"), so in any spelling it only counts next to or after the year, season
// or resolution tag.
var danishWordTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:nordic|dansk)(?:[.\s_-]|$)`)

func hasDanishSubtitleTag(title string) bool {
	// Match scene-style tokens such as .NORDiC. or .DANSUB., not an ordinary
	// word in a title like "The Danish Girl". OldBoys labels its uploads with
	// the deliberately mixed-case DANiSH token.
	if danishSubtitleTag.MatchString(title) || danishExactTag.MatchString(title) {
		return true
	}
	if loc := releaseTagStart.FindStringIndex(title); loc != nil {
		// "Film Nordic (2021)", "Film.Nordic.Retail.2021": only tags between.
		before := releaseTokenSep.Split(strings.ToLower(strings.TrimRight(title[:loc[0]], ".-_ ([")), -1)
		for i := len(before) - 1; i > 0 && isTagToken(before[i]); i-- {
			if before[i] == "nordic" || before[i] == "dansk" {
				return true
			}
		}
		title = title[loc[0]:]
	}
	return danishWordTag.MatchString(title)
}

// notePreparedSize remembers the size of a prepared file seen on the mount.
func (u *usenetService) notePreparedSize(prepared string, size int64) {
	if size <= 0 {
		return
	}
	u.mu.Lock()
	u.preparedSizes[prepared] = size
	u.mu.Unlock()
}

// preparedSize is the real file size of a prepared release, or 0 while it is
// unknown. An unknown size is measured in the background, so a stream list
// never waits on the AltMount mount.
func (u *usenetService) preparedSize(title string) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	raw, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	if !ok {
		return 0
	}
	prepared, ok := preparedPath(raw)
	if !ok {
		return 0
	}
	if size, ok := u.preparedSizes[prepared]; ok {
		return size
	}
	if _, busy := u.sizing[prepared]; !busy {
		u.sizeToken++
		token := u.sizeToken
		u.sizing[prepared] = token
		go u.measurePrepared(prepared, token)
	}
	return 0
}

func (u *usenetService) measurePrepared(prepared string, token uint64) {
	defer u.finishPreparedMeasurement(prepared, token)
	full, err := containedPath(u.a.cfg.AltMountRoot, strings.TrimPrefix(prepared, "/"))
	if err != nil {
		return
	}
	if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
		u.storePreparedMeasurement(prepared, token, info.Size())
	}
}

func (u *usenetService) finishPreparedMeasurement(prepared string, token uint64) {
	u.mu.Lock()
	if u.sizing[prepared] == token {
		delete(u.sizing, prepared)
	}
	u.mu.Unlock()
}

func (u *usenetService) storePreparedMeasurement(prepared string, token uint64, size int64) bool {
	if size <= 0 {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sizing[prepared] != token {
		return false
	}
	u.preparedSizes[prepared] = size
	return true
}

func (u *usenetService) isPrepared(title string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	return ok
}
