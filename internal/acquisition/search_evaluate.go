package acquisition

import (
	"errors"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
)

func evaluateCandidateObservation(observation releases.Observation, search postgres.SearchContext, rules, scopeRules, qualityRules []releases.Rule, currentEvaluation *releases.Evaluation, oldboys bool, now time.Time) (releases.Observation, releases.Evaluation, error) {
	observation = releases.InferTitleFacts(observation, now)
	if oldboys {
		observation = bindOldBoysCatalogue(observation, search, now)
	}
	observation = applyEpisodeNumbering(observation, search, now)
	observation = releases.NarrowPartialSeasonRange(observation, search.SeasonLastEpisode)
	observationRules := rules
	if oldboys {
		observation, observationRules = oldBoysRangeScope(observation, search, scopeRules, qualityRules)
	}
	evaluation, err := releases.Evaluate(observation, observationRules)
	if err != nil {
		return observation, releases.Evaluation{}, err
	}
	if len(rules) == 0 {
		evaluation.Verdict = releases.VerdictHeld
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "quality profile", Decision: releases.DecisionUnknown, Category: releases.CategoryQuality, Reason: "no release rules are configured"})
	}
	if strings.HasPrefix(observation.NativeGUID, "weak:") {
		evaluation.Verdict = releases.VerdictHeld
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "native release identity", Decision: releases.DecisionUnknown, Category: releases.CategoryIdentity, Reason: "provider supplied no retrievable native GUID"})
	}
	evaluation = constrainMediaMatch(observation, evaluation, search.Media)
	evaluation = rejectFullDiscRelease(observation, evaluation)
	evaluation = applyReleaseBlocks(observation, evaluation, search)
	evaluation = applyWorkflowExclusions(observation, evaluation, search)
	evaluation = applyRepairExclusions(observation, evaluation, search.RepairBrokenTitles)
	evaluation = applyEditionRules(observation, evaluation, search)
	if len(search.RepairBrokenTitles) == 0 {
		// A repair replaces a broken publication: any eligible release is an
		// improvement, so the upgrade baseline does not apply.
		evaluation = applyUpgradeBaseline(observation, evaluation, search.CurrentRelease, currentEvaluation)
	}
	return observation, evaluation, nil
}

func safeIndexerOutcomeCode(err error) string {
	var coded interface{ SafeCode() string }
	if errors.As(err, &coded) {
		code := strings.TrimSpace(coded.SafeCode())
		if code != "" && len(code) <= 100 {
			return code
		}
	}
	return "indexer_request_failed"
}

func applyUpgradeBaseline(observation releases.Observation, evaluation releases.Evaluation, current *releases.Observation, baseline *releases.Evaluation) releases.Evaluation {
	if current == nil || baseline == nil {
		return evaluation
	}
	if observation.IndexerID == current.IndexerID && observation.NativeGUID == current.NativeGUID {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "upgrade improvement", Fact: "current_release", Decision: releases.DecisionFail, Category: releases.CategoryUpgrade, Reason: "candidate is the exact release currently published"})
		return evaluation
	}
	// The same release title cross-posted under another indexer or GUID is the
	// same release. Once the current release fails a newly required property,
	// only this check keeps such a copy from being re-downloaded as a
	// "replacement".
	if title := strings.TrimSpace(current.Title); title != "" && strings.EqualFold(strings.TrimSpace(observation.Title), title) {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "upgrade improvement", Fact: "current_release", Decision: releases.DecisionFail, Values: []string{observation.Title}, Category: releases.CategoryUpgrade, Reason: "candidate has the exact release title currently published"})
		return evaluation
	}
	if evaluation.Verdict == releases.VerdictEligible && baseline.Verdict == releases.VerdictEligible && evaluation.Score <= baseline.Score {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "upgrade improvement", Fact: "quality_score", Decision: releases.DecisionFail, Category: releases.CategoryUpgrade, Reason: "candidate does not improve the current publication under this quality profile"})
	}
	return evaluation
}

// fullDiscReason is the explanation for a rejected Blu-ray or DVD disc release.
const fullDiscReason = "release is an untouched Blu-ray or DVD disc, which never holds one playable media file"

// rejectFullDiscRelease rejects untouched Blu-ray and DVD discs before they are
// downloaded: their output is .m2ts/.vob streams or an ISO, which can never be
// published, so every such download used to fail after the fact.
func rejectFullDiscRelease(observation releases.Observation, evaluation releases.Evaluation) releases.Evaluation {
	if !releases.FullDiscRelease(observation.Title) {
		return evaluation
	}
	evaluation.Verdict = releases.VerdictRejected
	evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "full disc release", Fact: "source", Decision: releases.DecisionFail, Values: []string{observation.Title}, Category: releases.CategoryEligibility, Reason: fullDiscReason})
	return evaluation
}

func appendSubtitleRules(rules []releases.Rule, policy subtitles.Policy) []releases.Rule {
	for _, language := range policy.Required {
		rules = append(rules,
			// A required language is satisfied by a subtitle or an audio track in
			// that language (a Danish dub needs no Danish subtitles).
			releases.Rule{Name: "Required subtitle or audio " + language, Fact: releases.SubtitleOrAudioLanguagesFact, AllowedValues: []string{language}, Kind: releases.RuleRequired, Unknown: releases.UnknownAllow},
			releases.Rule{Name: "Prefer verified required subtitle or audio " + language, Fact: releases.SubtitleOrAudioLanguagesFact, AllowedValues: []string{language}, Kind: releases.RulePreferred, Weight: requiredSubtitleEvidenceWeight, Unknown: releases.UnknownAllow},
		)
	}
	for _, language := range policy.RequiredAudio {
		// A required audio language needs a dub: subtitles do not count. Only
		// releases with Danish-audio evidence in their name are acquired;
		// releases without any evidence are held instead of downloaded and
		// rejected after inspection. A title originally in that language
		// carries it as its own audio, so its releases need no evidence.
		unknown := releases.UnknownHold
		if language == policy.OriginalLanguage {
			unknown = releases.UnknownAllow
		}
		rules = append(rules,
			releases.Rule{Name: "Required audio " + language, Fact: releases.AudioLanguageEvidenceFact, AllowedValues: []string{language}, Kind: releases.RuleRequired, Unknown: unknown},
			releases.Rule{Name: "Prefer explicit audio " + language, Fact: "audio_languages", AllowedValues: []string{language}, Kind: releases.RulePreferred, Weight: requiredSubtitleEvidenceWeight, Unknown: releases.UnknownAllow},
		)
	}
	for _, language := range policy.Preferred {
		rules = append(rules, releases.Rule{Name: "Preferred subtitle " + language, Fact: "subtitle_languages", AllowedValues: []string{language}, Kind: releases.RulePreferred, Weight: 250, Unknown: releases.UnknownAllow})
	}
	return rules
}

// applyEditionRules keeps each edition in its own resolution: a 4K edition
// only acquires releases that show 2160p, and once a title has a 4K edition the
// standard edition acquires at most 1080p (its existing publication is kept).
// Conflicting evidence that includes 2160p is never trusted either way.
func applyEditionRules(observation releases.Observation, evaluation releases.Evaluation, search postgres.SearchContext) releases.Evaluation {
	fourK := search.Edition == postgres.Edition4K
	if !fourK && !search.FourKEditionExists {
		return evaluation
	}
	values, state := releaseResolution(observation)
	has2160 := containsFold(values, "2160p")
	only2160 := has2160 && len(values) == 1 && state != releases.FactConflicting && state != releases.FactUnknown
	if fourK && !only2160 {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "4K edition", Fact: "resolution", Decision: releases.DecisionFail, Values: values, Category: releases.CategoryResolutionCodec, Reason: "the 4K edition only acquires releases that are clearly 2160p"})
		return evaluation
	}
	if !fourK && has2160 {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "standard edition", Fact: "resolution", Decision: releases.DecisionFail, Values: values, Category: releases.CategoryResolutionCodec, Reason: "this title has a 4K edition, so the standard edition stays at 1080p or lower"})
	}
	return evaluation
}

// releaseResolution returns the resolution fact the release rules use: the
// last fact with that name, exactly as Evaluate resolves it.
func releaseResolution(observation releases.Observation) ([]string, releases.FactState) {
	var values []string
	state := releases.FactUnknown
	for _, fact := range observation.Facts {
		if strings.EqualFold(strings.TrimSpace(fact.Name), "resolution") {
			values, state = nil, fact.State
			for _, value := range fact.Values {
				if canonical, ok := releases.CanonicalResolution(value); ok {
					value = canonical
				}
				values = append(values, strings.ToLower(strings.TrimSpace(value)))
			}
		}
	}
	return values, state
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

// applyRepairExclusions rejects the exact releases whose published files lost
// their Usenet articles, so a repair never acquires the same broken release.
func applyRepairExclusions(observation releases.Observation, evaluation releases.Evaluation, brokenTitles []string) releases.Evaluation {
	title := strings.TrimSpace(observation.Title)
	for _, broken := range brokenTitles {
		if title != "" && strings.EqualFold(title, strings.TrimSpace(broken)) {
			evaluation.Verdict = releases.VerdictRejected
			evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "AltMount repair", Fact: "release_title", Decision: releases.DecisionFail, Values: []string{observation.Title}, Category: releases.CategoryExclusion, Reason: "this release's published file is being replaced (broken, or missing a required audio language)"})
			return evaluation
		}
	}
	return evaluation
}

func applyWorkflowExclusions(observation releases.Observation, evaluation releases.Evaluation, search postgres.SearchContext) releases.Evaluation {
	for _, exclusion := range search.Exclusions {
		if !exclusion.Matches(observation.IndexerID, observation.NativeGUID) && !exclusion.MatchesTitle(observation.Title) {
			continue
		}
		evaluation.Verdict = releases.VerdictRejected
		rule := "workflow release verification"
		if exclusion.FailureKind == "subtitle_verification" {
			rule = "workflow subtitle verification"
		}
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: rule, Fact: "native_release", Decision: releases.DecisionFail, Values: []string{observation.NativeGUID}, Category: releases.CategoryExclusion, Reason: exclusion.Reason})
		return evaluation
	}
	return evaluation
}

func applyReleaseBlocks(observation releases.Observation, evaluation releases.Evaluation, search postgres.SearchContext) releases.Evaluation {
	for _, block := range search.Blocks {
		if !block.Matches(observation.IndexerID, observation.NativeGUID, search.Media.ID, search.Variant, observation.Title) {
			continue
		}
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "release blocklist", Fact: "native_release", Decision: releases.DecisionFail, Values: []string{observation.Title}, Category: releases.CategoryExclusion, Reason: block.Reason})
		return evaluation
	}
	return evaluation
}

func constrainMediaMatch(observation releases.Observation, evaluation releases.Evaluation, media catalog.MediaItem) releases.Evaluation {
	if !mediaTitleMatches(observation.Title, media) {
		evaluation.Verdict = releases.VerdictRejected
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "requested title", Fact: "release_title", Decision: releases.DecisionFail, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "release title does not begin with a saved canonical, original or alias title"})
		return evaluation
	}
	verified := make(map[string]string)
	for _, identity := range media.Identities {
		if identity.State == catalog.IdentityVerified {
			verified[identity.Namespace+"_id"] = identity.Value
		}
	}
	positiveIdentity := hasOldBoysCatalogueBinding(observation, media)
	if positiveIdentity {
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "native Danish series catalogue binding", Fact: "oldboys_catalogue_binding", Decision: releases.DecisionPass, Values: []string{media.ID.String()}, Category: releases.CategoryIdentity, Reason: "inferred from exact original/canonical title and explicit scene scope; provider IDs remain unknown"})
	}
	for _, fact := range observation.Facts {
		expected, comparable := verified[strings.ToLower(strings.TrimSpace(fact.Name))]
		if !comparable || len(fact.Values) == 0 {
			continue
		}
		if fact.State == releases.FactConflicting {
			if evaluation.Verdict != releases.VerdictRejected {
				evaluation.Verdict = releases.VerdictHeld
			}
			evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "verified media identity", Fact: fact.Name, Decision: releases.DecisionUnknown, Values: append([]string(nil), fact.Values...), Category: releases.CategoryIdentity, Reason: "provider identity evidence conflicts"})
			continue
		}
		matched := false
		for _, value := range fact.Values {
			if providerIdentityEqual(fact.Name, value, expected) {
				matched = true
				break
			}
		}
		if !matched {
			evaluation.Verdict = releases.VerdictRejected
			evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "verified media identity", Fact: fact.Name, Decision: releases.DecisionFail, Values: append([]string(nil), fact.Values...), Category: releases.CategoryIdentity, Reason: "provider identity belongs to different media"})
		} else {
			positiveIdentity = true
		}
	}
	// Provider IDs can be mislabelled. Explicit remake years remain conflicting
	// even with a matching ID; festival/theatrical differences of one year pass.
	if media.Kind == catalog.KindMovie && media.Year != nil && releases.ConflictingMovieYear(observation.Title, *media.Year, media.SavedTitles()) {
		if evaluation.Verdict != releases.VerdictRejected {
			evaluation.Verdict = releases.VerdictHeld
		}
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "requested movie year", Fact: "release_title", Decision: releases.DecisionUnknown, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "explicit release year conflicts with the requested movie; matching provider IDs do not resolve the contradiction"})
	}
	if media.Kind == catalog.KindMovie && releases.MovieBoxSet(observation.Title, media.SavedTitles()) {
		if evaluation.Verdict != releases.VerdictRejected {
			evaluation.Verdict = releases.VerdictHeld
		}
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "one film", Fact: "release_title", Decision: releases.DecisionUnknown, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "the release holds several films, and nothing says which file is the requested one"})
	}
	if media.Kind == catalog.KindMovie && !positiveIdentity && media.Year != nil && !releases.MovieNameCarriesYear(observation.Title, *media.Year, media.SavedTitles()) {
		if evaluation.Verdict != releases.VerdictRejected {
			evaluation.Verdict = releases.VerdictHeld
		}
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "requested movie year", Fact: "release_title", Decision: releases.DecisionUnknown, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "the release title is not the requested title followed by its year, and no provider identity matched"})
	}
	if media.Kind == catalog.KindSeries && !positiveIdentity && (media.Year == nil || !releases.TitleContainsYear(observation.Title, *media.Year)) {
		if danishTaggedSeriesRelease(observation.Title, media) {
			evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "series identity evidence", Fact: "release_title", Decision: releases.DecisionPass, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "the release name is the exact series name with a season token and a Danish language tag"})
			return evaluation
		}
		if evaluation.Verdict != releases.VerdictRejected {
			evaluation.Verdict = releases.VerdictHeld
		}
		evaluation.Explanations = append(evaluation.Explanations, releases.Explanation{Rule: "series identity evidence", Fact: "release_title", Decision: releases.DecisionUnknown, Values: []string{observation.Title}, Category: releases.CategoryIdentity, Reason: "provider supplied no matching series ID and the canonical first-air year is not explicit"})
	}
	return evaluation
}

func providerIdentityEqual(factName, observed, expected string) bool {
	if strings.EqualFold(strings.TrimSpace(observed), strings.TrimSpace(expected)) {
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(factName), "imdb_id") {
		return false
	}
	observedID, observedOK := normalizeIMDbID(observed)
	expectedID, expectedOK := normalizeIMDbID(expected)
	return observedOK && expectedOK && observedID == expectedID
}

func normalizeIMDbID(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "tt")
	if len(value) == 0 || len(value) > 9 {
		return "", false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return "", false
		}
	}
	// Indexers pad the number to different widths: 0362165 and 00362165 are
	// the same title.
	return strings.TrimLeft(value, "0"), true
}
