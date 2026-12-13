package stremio

import "path"

// Keep the current measurement in the legacy fields. Older measurements
// belong to individual files in the same upload. Never mutate the shared
// backing array: readers take a shallow copy of a saved pack.
type packTracks struct {
	Resolution string   `json:"resolution,omitempty"`
	Path       string   `json:"path"`
	Season     int      `json:"season"`
	Audio      []string `json:"audio,omitempty"`
	Subtitles  []string `json:"subtitles,omitempty"`
}

const maxOtherTracks = 63

func (p savedPack) tracks() packTracks {
	return packTracks{Path: p.MeasuredPath, Season: p.MeasuredSeason, Audio: p.AudioLanguages, Subtitles: p.SubtitleLanguages, Resolution: p.MeasuredResolution}
}

func (p *savedPack) keepTracks(old savedPack) {
	if !old.Measured || !measuredUpload(old.Path, p.Path, true) {
		return
	}
	if !p.Measured {
		p.Measured, p.MeasuredPath, p.MeasuredSeason = true, old.MeasuredPath, old.MeasuredSeason
		p.AudioLanguages, p.SubtitleLanguages = old.AudioLanguages, old.SubtitleLanguages
		p.MeasuredResolution = old.MeasuredResolution
		p.OtherTracks = old.OtherTracks
		return
	}
	previous := make([]packTracks, 0, min(len(old.OtherTracks)+1, maxOtherTracks))
	add := func(sample packTracks) {
		path, ok := preparedPath(sample.Path)
		if !ok || !measuredUpload(path, p.Path, true) || measuredUpload(path, p.MeasuredPath, false) {
			return
		}
		sample.Path = path
		previous = append(previous, sample)
	}
	add(old.tracks())
	for _, sample := range old.OtherTracks {
		if len(previous) >= maxOtherTracks {
			break
		}
		add(sample)
	}
	p.OtherTracks = previous
}

// A measured file speaks for its own season within one prepared upload.
// Prefer the exact file, then episode one, then the latest usable sample.
// Retain the source path so inferred languages never become a new probe.
func (p savedPack) episodeRelease(season int, raw string) (usenetRelease, bool) {
	if !p.Measured {
		return savedPackRelease(p, season), false
	}
	best := 0
	var chosen packTracks
	consider := func(sample packTracks) {
		if best == 3 || sample.Season != season && !(sample.Season == 0 && !p.CompleteSeries && p.Season == season) {
			return
		}
		file, ok := preparedPath(sample.Path)
		if !ok || !measuredUpload(file, p.Path, true) {
			return
		}
		rank := 1
		if measuredUpload(file, raw, false) {
			rank = 3
		} else if first, _ := matchPackEpisode(path.Base(file), season, 1); first || p.Episode == 1 && p.Season == season && measuredUpload(file, p.Path, false) {
			rank = 2
		}
		if rank > best {
			best, chosen = rank, sample
		}
	}
	if season > 0 && (p.CompleteSeries || p.Season == season) && measuredUpload(raw, p.Path, true) {
		consider(p.tracks())
		for _, sample := range p.OtherTracks {
			consider(sample)
		}
	}
	if best == 0 {
		p.Measured, p.DanishAudio, p.Evidence = false, false, ""
		return savedPackRelease(p, season), false
	}
	p.MeasuredPath, p.MeasuredSeason = chosen.Path, season
	p.AudioLanguages, p.SubtitleLanguages = chosen.Audio, chosen.Subtitles
	r := savedPackRelease(p, season)
	// Only languages can be inherited. A different episode may have
	// different dimensions, even inside the same upload.
	if best == 3 && resolutionRank(chosen.Resolution) > 0 {
		r.Facts = append(r.Facts, releaseFact{Name: "resolution", Values: []string{chosen.Resolution}, State: "observed"})
	}
	return r, best != 3
}
