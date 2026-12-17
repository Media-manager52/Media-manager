package releases

import (
	"errors"
	"sort"
	"strings"
	"time"
	"uuid"
)

// RawField is intentionally a list element rather than a map entry. Newznab
// providers repeat attributes and Media Manager must retain their original
// order instead of silently discarding evidence.
type RawField struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Value     string `json:"value"`
	Ordinal   int    `json:"ordinal"`
}

type FactState string

const (
	FactObserved    FactState = "observed"
	FactInferred    FactState = "inferred"
	FactUnknown     FactState = "unknown"
	FactConflicting FactState = "conflicting"
)

// NoSubtitleLanguageObserved is the single value of an observed
// subtitle_languages fact when bounded output inspection verified the
// release and found no subtitle language at all. Evaluate treats an empty
// value list as unknown, so the verified empty set needs an explicit value
// that can never satisfy a language rule.
const NoSubtitleLanguageObserved = "none"

type Fact struct {
	Name       string    `json:"name"`
	Values     []string  `json:"values"`
	State      FactState `json:"state"`
	EvidenceAt []int     `json:"evidence_at"`
	ObservedAt time.Time `json:"observed_at"`
}

type Observation struct {
	ID           uuid.UUID  `json:"id"`
	IndexerID    uuid.UUID  `json:"indexer_id"`
	Operation    string     `json:"operation"`
	NativeGUID   string     `json:"native_guid"`
	Title        string     `json:"title"`
	DownloadURL  string     `json:"-"`
	Fields       []RawField `json:"fields"`
	Facts        []Fact     `json:"facts"`
	BodyHash     string     `json:"body_hash"`
	ObservedAt   time.Time  `json:"observed_at"`
	ParseVersion string     `json:"parse_version"`
	Problems     []string   `json:"problems,omitempty"`
}

type RuleKind string

const (
	RuleRequired  RuleKind = "required"
	RulePreferred RuleKind = "preferred"
)

type UnknownPolicy string

const (
	UnknownReject UnknownPolicy = "reject"
	UnknownHold   UnknownPolicy = "hold"
	UnknownAllow  UnknownPolicy = "allow"
)

type Rule struct {
	Name          string        `json:"name"`
	Fact          string        `json:"fact"`
	AllowedValues []string      `json:"allowed_values"`
	Kind          RuleKind      `json:"kind"`
	Weight        int           `json:"weight"`
	Unknown       UnknownPolicy `json:"unknown"`
}

type RuleDecision string

const (
	DecisionPass    RuleDecision = "pass"
	DecisionFail    RuleDecision = "fail"
	DecisionUnknown RuleDecision = "unknown"
)

type Explanation struct {
	Rule     string       `json:"rule"`
	Fact     string       `json:"fact"`
	Decision RuleDecision `json:"decision"`
	Values   []string     `json:"values,omitempty"`
	Score    int          `json:"score"`
	Reason   string       `json:"reason"`
	// RuleKind, Category and EvidenceState are additive explanation metadata.
	// Older persisted decisions omit them; an omitted rule_kind means the
	// historical rule kind was not recorded and must not be guessed.
	RuleKind      RuleKind            `json:"rule_kind,omitempty"`
	Category      ExplanationCategory `json:"category,omitempty"`
	EvidenceState FactState           `json:"evidence_state,omitempty"`
}

type Verdict string

const (
	VerdictEligible Verdict = "eligible"
	VerdictHeld     Verdict = "held"
	VerdictRejected Verdict = "rejected"
)

type Evaluation struct {
	ObservationID uuid.UUID     `json:"observation_id"`
	Verdict       Verdict       `json:"verdict"`
	Score         int           `json:"score"`
	Explanations  []Explanation `json:"explanations"`
}

var ErrInvalidRule = errors.New("invalid release rule")

func ValidateRules(rules []Rule) error {
	if len(rules) == 0 {
		return ErrInvalidRule
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.Name) == "" || strings.TrimSpace(rule.Fact) == "" || len(rule.AllowedValues) == 0 || (rule.Kind != RuleRequired && rule.Kind != RulePreferred) {
			return ErrInvalidRule
		}
		for _, value := range rule.AllowedValues {
			if strings.TrimSpace(value) == "" {
				return ErrInvalidRule
			}
		}
		if rule.Unknown != "" && rule.Unknown != UnknownReject && rule.Unknown != UnknownHold && rule.Unknown != UnknownAllow {
			return ErrInvalidRule
		}
	}
	return nil
}

func Evaluate(observation Observation, rules []Rule) (Evaluation, error) {
	if err := ValidateRules(rules); err != nil {
		return Evaluation{}, err
	}
	facts := make(map[string]Fact, len(observation.Facts)+1)
	for _, fact := range observation.Facts {
		facts[normalize(fact.Name)] = fact
	}
	if combined, ok := subtitleOrAudioLanguages(facts); ok {
		facts[SubtitleOrAudioLanguagesFact] = combined
	}
	if evidence, ok := audioLanguageEvidence(facts); ok {
		facts[AudioLanguageEvidenceFact] = evidence
	}
	result := Evaluation{ObservationID: observation.ID, Verdict: VerdictEligible}
	for _, rule := range rules {
		unknown := rule.Unknown
		if unknown == "" {
			if rule.Kind == RuleRequired {
				unknown = UnknownHold
			} else {
				unknown = UnknownAllow
			}
		}
		if unknown != UnknownReject && unknown != UnknownHold && unknown != UnknownAllow {
			return Evaluation{}, ErrInvalidRule
		}
		fact, exists := facts[normalize(rule.Fact)]
		if !exists || fact.State == FactUnknown || len(fact.Values) == 0 {
			explanation := Explanation{Rule: rule.Name, Fact: rule.Fact, Decision: DecisionUnknown, Reason: "the provider supplied no conclusive evidence", RuleKind: rule.Kind, Category: CategoryForRule(rule), EvidenceState: FactUnknown}
			result.Explanations = append(result.Explanations, explanation)
			if rule.Kind == RuleRequired {
				switch unknown {
				case UnknownReject:
					result.Verdict = VerdictRejected
				case UnknownHold:
					if result.Verdict != VerdictRejected {
						result.Verdict = VerdictHeld
					}
				}
			}
			continue
		}
		if fact.State == FactConflicting {
			result.Explanations = append(result.Explanations, Explanation{Rule: rule.Name, Fact: rule.Fact, Decision: DecisionUnknown, Values: append([]string(nil), fact.Values...), Reason: "the evidence conflicts", RuleKind: rule.Kind, Category: CategoryForRule(rule), EvidenceState: FactConflicting})
			if rule.Kind == RuleRequired && result.Verdict != VerdictRejected {
				result.Verdict = VerdictHeld
			}
			continue
		}
		matched := intersectsFold(fact.Values, rule.AllowedValues)
		if matched {
			score := 0
			if rule.Kind == RulePreferred {
				score = rule.Weight
				result.Score += score
			}
			result.Explanations = append(result.Explanations, Explanation{Rule: rule.Name, Fact: rule.Fact, Decision: DecisionPass, Values: append([]string(nil), fact.Values...), Score: score, Reason: "observed evidence satisfies the rule", RuleKind: rule.Kind, Category: CategoryForRule(rule), EvidenceState: fact.State})
			continue
		}
		result.Explanations = append(result.Explanations, Explanation{Rule: rule.Name, Fact: rule.Fact, Decision: DecisionFail, Values: append([]string(nil), fact.Values...), Reason: "observed evidence does not satisfy the rule", RuleKind: rule.Kind, Category: CategoryForRule(rule), EvidenceState: fact.State})
		if rule.Kind == RuleRequired {
			result.Verdict = VerdictRejected
		}
	}
	return result, nil
}

// DefaultIndexerReliability is the share assumed for an indexer with no
// finished downloads yet. It equals the smoothed share of zero observations.
const DefaultIndexerReliability = 0.25

// RankOptions carries ordering knowledge that is not release evidence. It can
// only reorder candidates of the same verdict; it never changes a verdict or a
// policy score.
type RankOptions struct {
	// IndexerReliability is each indexer's recent share of downloads that
	// ended in verified output. It breaks ties between equally scored
	// releases, which are usually the same release on several indexers.
	IndexerReliability map[uuid.UUID]float64
	// DanishGroupShare is each release group's smoothed share of downloads
	// that had the required Danish, learned from this installation's own
	// verified outputs. Among releases that say nothing about Danish, groups
	// that usually have it are tried first.
	DanishGroupShare map[string]float64
}

// danishGroupTier sorts release groups into likely (2), unknown or mixed
// (1) and unlikely (0) to carry Danish. Coarse tiers keep the policy score
// deciding between groups of similar record.
func (options RankOptions) danishGroupTier(group string) int {
	share, ok := options.DanishGroupShare[group]
	switch {
	case !ok || group == "":
		return 1
	case share >= 0.5:
		return 2
	case share < 0.15:
		return 0
	default:
		return 1
	}
}

func (options RankOptions) reliability(indexer uuid.UUID) float64 {
	if share, ok := options.IndexerReliability[indexer]; ok {
		return share
	}
	return DefaultIndexerReliability
}

// ProviderMarksUnusable reports the Newznab "password" attribute values that
// mark a release as holding a bad or password-protected archive (2 and 10).
// Unknown (-1), none (0) and "potential" (1) are not marks.
func ProviderMarksUnusable(fields []RawField) bool {
	for _, field := range fields {
		if strings.EqualFold(strings.TrimSpace(field.Name), "password") {
			if value := strings.TrimSpace(field.Value); value == "2" || value == "10" {
				return true
			}
		}
	}
	return false
}

func Rank(observations []Observation, evaluations []Evaluation) []Evaluation {
	return RankWith(observations, evaluations, RankOptions{})
}

// RankWith orders by verdict, then releases the provider did not mark
// unusable, then policy score, then indexer reliability, then a stable key.
func RankWith(observations []Observation, evaluations []Evaluation, options RankOptions) []Evaluation {
	byID := make(map[uuid.UUID]Observation, len(observations))
	unusable := make(map[uuid.UUID]bool, len(observations))
	for _, observation := range observations {
		byID[observation.ID] = observation
		unusable[observation.ID] = ProviderMarksUnusable(observation.Fields)
	}
	result := append([]Evaluation(nil), evaluations...)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Verdict != result[j].Verdict {
			return verdictOrder(result[i].Verdict) < verdictOrder(result[j].Verdict)
		}
		if unusable[result[i].ObservationID] != unusable[result[j].ObservationID] {
			return !unusable[result[i].ObservationID]
		}
		if result[i].Score != result[j].Score {
			return result[i].Score > result[j].Score
		}
		left, right := byID[result[i].ObservationID], byID[result[j].ObservationID]
		if leftShare, rightShare := options.reliability(left.IndexerID), options.reliability(right.IndexerID); leftShare != rightShare {
			return leftShare > rightShare
		}
		if leftTime, ok := observationUploadTime(left); ok {
			if rightTime, rightOK := observationUploadTime(right); rightOK && !leftTime.Equal(rightTime) {
				return leftTime.After(rightTime)
			}
		}
		if left.IndexerID != right.IndexerID {
			return left.IndexerID.String() < right.IndexerID.String()
		}
		return left.NativeGUID < right.NativeGUID
	})
	return result
}

// observationUploadTime reads the normalized provider usenetdate fact. A
// missing or malformed value contributes no tie-break.
func observationUploadTime(observation Observation) (time.Time, bool) {
	for _, fact := range observation.Facts {
		if strings.ToLower(strings.TrimSpace(fact.Name)) != "usenet_date" || fact.State != FactObserved || len(fact.Values) != 1 {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(fact.Values[0]))
		if err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func intersectsFold(values, allowed []string) bool {
	if len(allowed) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(allowed))
	for _, value := range allowed {
		set[normalize(value)] = struct{}{}
	}
	for _, value := range values {
		if _, ok := set[normalize(value)]; ok {
			return true
		}
	}
	return false
}

func verdictOrder(verdict Verdict) int {
	switch verdict {
	case VerdictEligible:
		return 0
	case VerdictHeld:
		return 1
	default:
		return 2
	}
}

// SubtitleOrAudioLanguagesFact is derived during evaluation from the
// subtitle_languages and audio_languages facts. A required language is
// satisfied by either a subtitle or an audio track in that language: a Danish
// dub needs no Danish subtitles. The fact exists only when at least one of the
// two is observed or inferred, so unknown evidence stays unknown.
const SubtitleOrAudioLanguagesFact = "subtitle_or_audio_languages"

func subtitleOrAudioLanguages(facts map[string]Fact) (Fact, bool) {
	return unionFacts(SubtitleOrAudioLanguagesFact, facts, "subtitle_languages", "audio_languages")
}

// AudioLanguageEvidenceFact is derived from explicit audio_languages and the
// weaker audio_language_hints (a bare DANISH tag). Profiles that require an
// audio language evaluate it.
const AudioLanguageEvidenceFact = "audio_language_evidence"

// audioLanguageEvidence prefers audio languages a provider observed; only
// without them do title-inferred languages and hints count.
func audioLanguageEvidence(facts map[string]Fact) (Fact, bool) {
	if observed, exists := facts["audio_languages"]; exists && observed.State == FactObserved && len(observed.Values) > 0 {
		observed.Name = AudioLanguageEvidenceFact
		return observed, true
	}
	return unionFacts(AudioLanguageEvidenceFact, facts, "audio_languages", "audio_language_hints")
}

func unionFacts(name string, facts map[string]Fact, sources ...string) (Fact, bool) {
	combined := Fact{Name: name, State: FactInferred}
	known := false
	seen := map[string]bool{}
	for _, source := range sources {
		fact, exists := facts[source]
		if !exists || (fact.State != FactObserved && fact.State != FactInferred) || len(fact.Values) == 0 {
			continue
		}
		known = true
		if fact.State == FactObserved {
			combined.State = FactObserved
		}
		if fact.ObservedAt.After(combined.ObservedAt) {
			combined.ObservedAt = fact.ObservedAt
		}
		for _, value := range fact.Values {
			if !seen[normalize(value)] {
				seen[normalize(value)] = true
				combined.Values = append(combined.Values, value)
			}
		}
	}
	return combined, known
}
