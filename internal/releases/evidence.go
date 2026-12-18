package releases

import (
	"errors"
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
