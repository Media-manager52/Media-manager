package stremio

// pickGroupCopy chooses which copy of one release name a card shows and
// plays. A card plays the prepared file when the name is ready, whichever
// indexer's copy it came from, so a copy's measured facts only count when
// they were read from that very file. Otherwise a measured copy leads: the
// card then plays and describes the same upload.
func (u *usenetService) pickGroupCopy(t target, group []streamEntry, groupReady, groupVerified bool) streamEntry {
	readyPath := ""
	for _, entry := range group {
		if entry.ready {
			readyPath = u.readyPathFor(t, entry.release)
			break
		}
	}
	candidates := make([]streamEntry, 0, len(group))
	for _, entry := range group {
		if isMeasured(entry.release) && groupReady && (readyPath == "" || !measuredUpload(measuredPath(entry.release), readyPath, isSeasonPackEntry(entry))) {
			entry.release = withoutMeasurement(entry.release)
			u.forgetMeasurement(t, entry.release, readyPath)
		}
		if groupReady || !groupVerified || entry.verified || isMeasured(entry.release) {
			candidates = append(candidates, entry)
		}
	}
	best := candidates[0]
	bestRank := subtitleEvidenceRank(best.release.subtitleLabel())
	bestMeta := metadataScore(best.release)
	for _, entry := range candidates[1:] {
		rank := subtitleEvidenceRank(entry.release.subtitleLabel())
		meta := metadataScore(entry.release)
		measured, bestMeasured := isMeasured(entry.release), isMeasured(best.release)
		better := measured && !bestMeasured || measured == bestMeasured && (rank > bestRank ||
			rank == bestRank && meta > bestMeta ||
			rank == bestRank && meta == bestMeta && entry.size > 0 && (best.size == 0 || entry.size < best.size))
		if better {
			best, bestRank, bestMeta = entry, rank, meta
		}
	}
	if !isMeasured(best.release) {
		// Gaps are filled from the other copies of the name, never from a
		// measured copy (its facts describe another upload's file).
		others := make([]streamEntry, 0, len(group))
		for _, entry := range group {
			if !isMeasured(entry.release) {
				others = append(others, entry)
			}
		}
		best.release = mergeQualityFacts(best.release, others)
	}
	return best
}

// forgetMeasurement makes a choice whose measurement was dropped behave like
// any other copy of a ready name: it plays the ready file.
func (u *usenetService) forgetMeasurement(t target, release usenetRelease, readyPath string) {
	u.mu.Lock()
	info, ok := u.choices[release.ID]
	if ok {
		info.measured, info.measuredPath = false, ""
		info.resolution = qualityFromFacts(release)
		info.needsDolbyVision, info.audio, info.subtitles = false, nil, nil
		info.evidence, info.danishAudio = release.subtitleLabel(), hasDanishAudio(release)
		u.choices[release.ID] = info
	}
	u.mu.Unlock()
	if ok && readyPath != "" && !info.seasonPack && releaseIDPattern.MatchString(release.ID) && u.validPrepared(readyPath) {
		if err := u.persistReadyChoice(release.ID, readyPath, t, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
}

// readyPathFor is the file a ready card of this release name plays.
func (u *usenetService) readyPathFor(t target, release usenetRelease) string {
	if release.value("release_scope") == "season_pack" || isSeasonPack(release.Title) {
		raw, _ := u.packedEpisode(choiceInfo{title: release.Title, target: t, seasonPack: true})
		return raw
	}
	raw, _ := u.preparedFor(release.Title)
	return raw
}
