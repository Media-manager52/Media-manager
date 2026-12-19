package stremio

import (
	"time"
)

// Catalogue coverage outlives the 50 recently played packs. Keep only the
// measured upload for this title. Callers still resolve the requested episode
// through episodeFromPack, including its containment and existence checks.
func (u *usenetService) coveredPack(t target) (savedPack, bool) {
	if !u.a.cfg.KidsMode || t.Kind != "series" || t.IMDb == "" {
		return savedPack{}, false
	}
	u.premeasured.mu.Lock()
	film := u.premeasured.films[t.IMDb]
	u.premeasured.mu.Unlock()
	p := film.Pack
	if p == nil || p.Kind != t.Kind || p.IMDb != t.IMDb || (!p.CompleteSeries && p.Season != t.Season) || p.Release != film.Release ||
		p.URL != p.Path || p.Path != film.Path || !film.matchesTarget(t) || !p.Measured || !measuredUpload(p.MeasuredPath, p.Path, true) ||
		time.Since(p.PreparedAt) > 30*24*time.Hour {
		return savedPack{}, false
	}
	return *p, true
}

func (u *usenetService) rememberCoveredPackMeasurement(info choiceInfo) {
	if !u.a.cfg.KidsMode || info.target.IMDb == "" {
		return
	}
	u.premeasured.mu.Lock()
	film, ok := u.premeasured.films[info.target.IMDb]
	if !ok || film.Pack == nil {
		u.premeasured.mu.Unlock()
		return
	}
	prev := *film.Pack
	if prev.Kind != info.target.Kind || prev.IMDb != info.target.IMDb || (!prev.CompleteSeries && prev.Season != info.target.Season) ||
		normalizeReleaseTitle(prev.Release) != normalizeReleaseTitle(info.title) || !measuredUpload(info.measuredPath, prev.Path, true) {
		u.premeasured.mu.Unlock()
		return
	}
	updated := prev
	updated.Measured, updated.MeasuredPath, updated.MeasuredSeason = true, info.measuredPath, info.target.Season
	updated.AudioLanguages, updated.SubtitleLanguages = info.audio, info.subtitles
	updated.MeasuredResolution = info.resolution
	updated.keepTracks(prev)
	film.Pack = &updated
	u.premeasured.films[info.target.IMDb] = film
	u.premeasured.version++
	u.premeasured.mu.Unlock()
	u.saveCovered()
}

func (u *usenetService) rememberPremeasured(t target, release string) {
	imdb := t.IMDb
	raw := u.readyPathFor(t, usenetRelease{Title: release})
	if raw == "" {
		return
	}
	film := premeasuredFilm{VerifiedSpeech: u.a.cfg.KidsMode, Release: release, Path: raw, CoveredAt: time.Now().UTC()}
	if t.Kind == "series" {
		film.Season, film.Episode = effectiveEpisode(t.Season, t.Episode)
	}
	if t.Kind == "series" {
		if p, ok := u.packFor(t, release); ok && p.Measured && measuredUpload(p.Path, raw, true) && normalizeReleaseTitle(p.Release) == normalizeReleaseTitle(release) {
			p.URL, p.Path, p.Episode, p.Release = raw, raw, t.Episode, release
			film.Pack = &p
		}
	}
	u.premeasured.mu.Lock()
	if u.premeasured.films == nil {
		u.premeasured.films = map[string]premeasuredFilm{}
	}
	u.premeasured.films[imdb] = film
	u.premeasured.version++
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
	if changed {
		u.premeasured.version++
	}
	u.premeasured.mu.Unlock()
	if changed {
		u.saveCovered()
	}
}
