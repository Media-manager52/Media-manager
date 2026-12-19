package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

// MeasuredFact names the fact a stream list release carries when its exact
// upload was measured. Its value lists what was read ("ffprobe", "nfo").
const MeasuredFact = "media_measured"

// MeasuredPathFact holds the measured file's path on the AltMount mount, so
// a stream list can tell whether a card plays that very file.
const MeasuredPathFact = "measured_path"

// DVProfileFact and DVCompatibilityFact are a measured Dolby Vision track's
// profile and base-layer compatibility id (0: no HDR10 fallback).
const (
	DVProfileFact       = "dv_profile"
	DVCompatibilityFact = "dv_compatibility"
)

// MeasuredFieldsFact lists the facts a measurement put on a release.
const MeasuredFieldsFact = "media_measured_fields"

// choiceIdentity names the exact indexer upload behind a stream choice, and
// for a series the episode that was prepared from it.
func (s *BrowseService) choiceIdentity(ctx context.Context, token string) (postgres.StreamMeasurementKey, browseChoice, bool) {
	s.mu.Lock()
	choice, ok := s.choices[token]
	s.mu.Unlock()
	if !ok {
		var err error
		if choice, ok, err = s.storedChoice(ctx, token); err != nil {
			ok = false
		}
	}
	if !ok || choice.observation.NativeGUID == "" {
		return postgres.StreamMeasurementKey{}, browseChoice{}, false
	}
	// Merge only pre-probe facts for this exact choice, as in the list.
	s.mu.Lock()
	detail := s.detailCache[detailProvider(choice.integration)+"|"+choice.observation.NativeGUID]
	s.mu.Unlock()
	choice.observation.Facts = withDetailLanguages(choice.observation.Facts, detail, time.Now())
	return measurementKey(choice), choice, true
}

func measurementKey(choice browseChoice) postgres.StreamMeasurementKey {
	return postgres.StreamMeasurementKey{IntegrationID: choice.integration.ID, NativeGUID: choice.observation.NativeGUID, Part: measurementPart(choice.input)}
}

// measurementPart is the episode a series measurement describes: a season
// pack is one upload holding many files, and each episode file is read on
// its own. Films have no part.
func measurementPart(in BrowseInput) string {
	if in.Kind != catalog.KindSeries || in.Season <= 0 || in.Episode <= 0 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", in.Season, in.Episode)
}

// withMeasurements returns the list with each measured upload's facts
// replaced by what was read from the file. Only the exact upload a
// measurement belongs to gets it; a copy of the same release on another
// indexer keeps its own facts. The cached list itself is never changed.
func (s *BrowseService) withMeasurements(ctx context.Context, result BrowseResult) BrowseResult {
	if s.Search == nil || s.Search.Store == nil || len(result.Releases) == 0 {
		return result
	}
	keys := make([]postgres.StreamMeasurementKey, 0, len(result.Releases))
	byRelease := make([]postgres.StreamMeasurementKey, len(result.Releases))
	known := make([]bool, len(result.Releases))
	s.mu.Lock()
	for index, release := range result.Releases {
		choice, ok := s.choices[release.ID]
		if !ok || choice.observation.NativeGUID == "" {
			continue
		}
		key := measurementKey(choice)
		byRelease[index], known[index] = key, true
		keys = append(keys, key)
	}
	s.mu.Unlock()
	if len(keys) == 0 {
		return result
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	measurements, err := s.Search.Store.StreamMeasurements(work, keys)
	if err != nil {
		return result
	}
	// An episode of a season pack whose own file was not read takes the
	// languages of the pack's measured episode: one upload has the same
	// spoken and subtitle languages in every episode.
	var episodes []postgres.StreamMeasurementKey
	for index, key := range byRelease {
		if found, ok := measurements[key]; known[index] && key.Part != "" && (!ok || found.Outcome != "measured") {
			episodes = append(episodes, key)
		}
	}
	uploads := map[postgres.StreamMeasurementKey]postgres.StreamMeasurement{}
	if len(episodes) > 0 {
		if uploads, err = s.Search.Store.StreamUploadMeasurements(work, episodes); err != nil {
			uploads = nil
		}
	}
	if len(measurements) == 0 && len(uploads) == 0 {
		return result
	}
	out := result
	out.Releases = make([]BrowseRelease, len(result.Releases))
	copy(out.Releases, result.Releases)
	for index := range out.Releases {
		if !known[index] {
			continue
		}
		measurement, found := measurements[byRelease[index]]
		hash := out.Releases[index].cachedHash
		if found && hash != ([32]byte{}) && measurement.NZBSHA256 != hash {
			continue
		}
		inherited := false
		if found && measurement.Outcome == "unreadable" && time.Since(measurement.MeasuredAt) < unreadableRetryAfter {
			out.Releases[index].Unreadable = true
		}
		if !found || measurement.Outcome != "measured" {
			// An episode this NZB could not be read from takes its
			// season's languages only from the same NZB.
			own := measurement
			measurement, found = uploads[byRelease[index]]
			if (own.Outcome != "" && own.NZBSHA256 != measurement.NZBSHA256) || (hash != ([32]byte{}) && hash != measurement.NZBSHA256) {
				found = false
			}
			inherited = true
		}
		if !found || measurement.Outcome != "measured" {
			continue
		}
		var media MeasuredMedia
		if json.Unmarshal(measurement.Media, &media) != nil || media.Version != MeasuredMediaVersion {
			continue
		}
		if inherited {
			out.Releases[index].Unreadable = false
			out.Releases[index].Facts = applyPackLanguages(out.Releases[index].Facts, packLanguages(media), measurement.MeasuredAt)
			continue
		}
		out.Releases[index].Facts = applyMeasuredFacts(out.Releases[index].Facts, media, measurement.MeasuredAt)
	}
	return out
}
