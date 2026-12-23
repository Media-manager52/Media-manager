package stremio

import (
	"errors"
	"sort"
	"time"
)

// Only display metadata is stored here; no provider URL or credential leaves MM.
type storedChoiceInfo struct {
	Resolution       string `json:"resolution,omitempty"`
	NeedsDolbyVision bool   `json:"needs_dolby_vision,omitempty"`
	Indexer          string `json:"indexer"`
	Release          string `json:"release"`
	Title            string `json:"title"`
	Evidence         string `json:"evidence,omitempty"`
	Size             int64  `json:"size,omitempty"`
	HealthKey        string `json:"health_key,omitempty"`
	Year             int    `json:"year"`
	SeasonPack       bool   `json:"season_pack,omitempty"`
	DanishAudio      bool   `json:"danish_audio,omitempty"`
	LastResort       int    `json:"last_resort,omitempty"`
	// The measured upload a card described: after a restart the card still
	// plays that upload, not another copy with the same name.
	Measured     bool   `json:"measured,omitempty"`
	MeasuredPath string `json:"measured_path,omitempty"`
}

func storeChoice(info choiceInfo) *storedChoiceInfo {
	return &storedChoiceInfo{
		Resolution: info.resolution, NeedsDolbyVision: info.needsDolbyVision, LastResort: info.lastResort,
		Indexer: info.indexer, Release: info.title, Title: info.displayTitle,
		Evidence: info.evidence, Size: info.size, HealthKey: info.healthKey, Year: info.year,
		SeasonPack: info.seasonPack, DanishAudio: info.danishAudio,
		Measured: info.measured, MeasuredPath: info.measuredPath,
	}
}

func (saved storedChoiceInfo) choice(t target) choiceInfo {
	return choiceInfo{
		resolution: saved.Resolution, needsDolbyVision: saved.NeedsDolbyVision, lastResort: saved.LastResort,
		media: t.Kind + ":" + t.IMDb, target: t, indexer: saved.Indexer,
		title: saved.Release, displayTitle: saved.Title, evidence: saved.Evidence,
		size: saved.Size, healthKey: saved.HealthKey, year: saved.Year,
		seasonPack: saved.SeasonPack, danishAudio: saved.DanishAudio,
		measured: saved.Measured, measuredPath: saved.MeasuredPath,
	}
}

type prepareFailure struct {
	skipBlock bool
	countable bool
	message   string
	safe      bool
	// dead is errDeadRelease read back from a finished preparation's record.
	dead bool
	// deferred is errBackgroundDeferred: Media Manager declined to prepare it
	// in the background, which says nothing about the release and cost nothing.
	deferred bool
	// episodeMissing means the release works but lacks the asked episode.
	episodeMissing bool
}

func (e *prepareFailure) Error() string { return e.message }

// Is lets a dead release and a declined preparation still be recognised after
// they were read back from the preparation's record.
func (e *prepareFailure) Is(target error) bool {
	return e.dead && target == errDeadRelease || e.deferred && target == errBackgroundDeferred
}

// The kinds of failure a preparation record keeps (preparedStream.Failure).
const (
	failureDead    = "dead"
	failureFailed  = "failed"
	failureEpisode = "episode_missing"
)

func failureKind(err error) string {
	var failure *prepareFailure
	switch {
	case errors.Is(err, errDeadRelease):
		return failureDead
	case !errors.As(err, &failure):
		return ""
	case failure.episodeMissing:
		return failureEpisode
	case failure.countable:
		return failureFailed
	}
	return ""
}

func safePreparationFailure(err error) bool {
	var failure *prepareFailure
	return errors.Is(err, errDeadRelease) || errors.As(err, &failure) && failure.safe
}

// Older persisted choices have only a release name.
func (info choiceInfo) picture() string {
	if info.resolution != "" {
		return info.resolution
	}
	return qualityFromFacts(usenetRelease{Title: info.title})
}

// An explicit HD/SD choice is also a ceiling for automatic retries. An
// unknown replacement cannot demonstrate that it fits.
func fitsResolution(selected, candidate string) bool {
	limit := resolutionRank(selected)
	if limit == 0 || selected == "2160p" {
		return true
	}
	rank := resolutionRank(candidate)
	return rank > 0 && rank <= limit
}

// A replacement never brings Dolby Vision without an HDR10 fallback to a
// viewer who chose a file every TV shows right, nor a foreign dub or a 3D copy.
func samePlaybackTarget(selected, candidate choiceInfo) bool {
	return selected.target.Kind != "" && selected.target.IMDb != "" && selected.target == candidate.target &&
		selected.year > 0 && selected.year == candidate.year &&
		(!selected.danishAudio || candidate.danishAudio) &&
		(selected.needsDolbyVision || !candidate.needsDolbyVision) && candidate.lastResort <= selected.lastResort &&
		fitsResolution(selected.picture(), candidate.picture())
}

// One alternative only. First choice: the same release from another
// provider. When the failure was definitive (missing articles, or the indexer
// could not deliver) and no copy of the same release exists, the next release
// for the exact same movie/episode in the order the viewer saw, never with
// weaker Danish subtitle evidence or without Danish audio the viewer had. A
// user can still choose any other listed release manually.
func (u *usenetService) alternateChoice(id string, otherReleases bool) (string, choiceInfo, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	selected, ok := u.choices[id]
	if !ok {
		return "", choiceInfo{}, false
	}
	var ids []string
	for candidateID, candidate := range u.choices {
		if candidateID == id || candidate.indexer == selected.indexer || !samePlaybackTarget(selected, candidate) || normalizeReleaseTitle(candidate.title) != normalizeReleaseTitle(selected.title) || u.blockedLocked(candidate.healthKey) ||
			releaseBannedFor(selected.target, candidate.title) || releaseFailedFor(selected.target, candidate.title) {
			continue
		}
		if !candidate.seenAt.IsZero() && time.Since(candidate.seenAt) > choiceFreshFor {
			continue
		}
		if subtitleEvidenceRank(candidate.evidence) < subtitleEvidenceRank(selected.evidence) {
			continue
		}
		ids = append(ids, candidateID)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := u.choices[ids[i]], u.choices[ids[j]]
		if a, b := subtitleEvidenceRank(left.evidence), subtitleEvidenceRank(right.evidence); a != b {
			return a > b
		}
		if left.indexer != right.indexer {
			return left.indexer < right.indexer
		}
		return ids[i] < ids[j]
	})
	if len(ids) == 0 && otherReleases {
		ids = u.nextReleasesLocked(id, selected)
	}
	if len(ids) == 0 {
		return "", choiceInfo{}, false
	}
	return ids[0], u.choices[ids[0]], true
}

// nextReleasesLocked lists other releases of the same target that were shown
// in the same stream list, best first (the viewer's order).
func (u *usenetService) nextReleasesLocked(id string, selected choiceInfo) []string {
	wantSubtitles := subtitleEvidenceRank(selected.evidence)
	wantPart := fightPart(selected.title)
	var ids []string
	for candidateID, candidate := range u.choices {
		if candidateID == id || candidate.listID != selected.listID || candidate.rank == 0 || !samePlaybackTarget(selected, candidate) || u.blockedLocked(candidate.healthKey) ||
			releaseBannedFor(selected.target, candidate.title) || releaseFailedFor(selected.target, candidate.title) {
			continue
		}
		// Only cards of the list the viewer is looking at (Media Manager's
		// choices expire), never a card above the one they chose (they may have
		// skipped it on purpose), and never another part of a fight night.
		if time.Since(candidate.seenAt) > choiceFreshFor || selected.rank > 0 && candidate.rank <= selected.rank || fightPart(candidate.title) != wantPart {
			continue
		}
		if normalizeReleaseTitle(candidate.title) == normalizeReleaseTitle(selected.title) || coversSeveralSeasons(candidate.title) {
			continue
		}
		if subtitleEvidenceRank(candidate.evidence) < wantSubtitles {
			continue
		}
		ids = append(ids, candidateID)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := u.choices[ids[i]], u.choices[ids[j]]
		if left.rank != right.rank {
			return left.rank < right.rank
		}
		if !left.seenAt.Equal(right.seenAt) {
			return left.seenAt.After(right.seenAt)
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (u *usenetService) bindReadyChoice(id, raw string, info choiceInfo) error {
	err := u.persistReadyChoiceWithFallback(id, raw, info.target, true, info)
	return u.recordBoundChoice(id, info, err)
}

func (u *usenetService) recordBoundChoice(id string, info choiceInfo, err error) error {
	if err != nil && !replacementCommitted(err) {
		return err
	}
	u.mu.Lock()
	u.choices[id] = info
	u.mu.Unlock()
	return err
}
