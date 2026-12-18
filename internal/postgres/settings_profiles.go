package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
)

func (store *Store) CreateQualityProfile(ctx context.Context, profile QualityProfile) (QualityProfile, error) {
	if profile.ID == (uuid.UUID{}) {
		profile.ID = uuid.NewV7()
	}
	profile, err := canonicalQualityProfile(profile)
	if err != nil {
		return QualityProfile{}, err
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return QualityProfile{}, err
	}
	defer transaction.Rollback(ctx)
	if profile.Default {
		if _, err := transaction.Exec(ctx, `UPDATE quality_profiles SET is_default=false WHERE media_kind=$1`, profile.MediaKind); err != nil {
			return QualityProfile{}, err
		}
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO quality_profiles(id,media_kind,name,policy_version,policy,upgrades_enabled,is_default,enabled) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, profile.ID.String(), profile.MediaKind, profile.Name, int64(profile.PolicyVersion), string(profile.Policy), profile.UpgradesEnabled, profile.Default, profile.Enabled); err != nil {
		return QualityProfile{}, err
	}
	return profile, transaction.Commit(ctx)
}

func canonicalQualityProfile(profile QualityProfile) (QualityProfile, error) {
	if profile.MediaKind != catalog.KindMovie && profile.MediaKind != catalog.KindSeries || strings.TrimSpace(profile.Name) == "" || !json.Valid(profile.Policy) {
		return QualityProfile{}, errors.New("invalid quality profile")
	}
	canonical, _, err := subtitles.CanonicalizePolicy(profile.Policy)
	if err != nil {
		return QualityProfile{}, err
	}
	profile.Policy, err = canonicalizeOriginalLanguageRouting(canonical)
	if err != nil {
		return QualityProfile{}, err
	}
	var routing struct {
		Languages []string `json:"original_language_routing"`
	}
	if err := json.Unmarshal(profile.Policy, &routing); err != nil {
		return QualityProfile{}, errors.New("quality profile policy is invalid")
	}
	if profile.Default && len(routing.Languages) > 0 {
		return QualityProfile{}, errors.New("an original-language routing profile cannot be the default fallback")
	}
	var wrapped struct {
		Rules []releases.Rule `json:"rules"`
	}
	var rules []releases.Rule
	if err := json.Unmarshal(profile.Policy, &wrapped); err == nil && wrapped.Rules != nil {
		rules = wrapped.Rules
	} else if err := json.Unmarshal(profile.Policy, &rules); err != nil {
		return QualityProfile{}, errors.New("quality profile policy must contain release rules")
	}
	if err := releases.ValidateRules(rules); err != nil {
		return QualityProfile{}, errors.New("quality profile contains invalid release rules")
	}
	if profile.PolicyVersion == 0 {
		profile.PolicyVersion = 1
	}
	profile.Name = strings.TrimSpace(profile.Name)
	return profile, nil
}

func canonicalizeOriginalLanguageRouting(policy json.RawMessage) (json.RawMessage, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(policy, &document); err != nil {
		return nil, errors.New("quality profile policy is invalid")
	}
	raw, exists := document["original_language_routing"]
	if !exists {
		return policy, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil || len(values) > 32 {
		return nil, errors.New("quality profile has invalid original-language routing")
	}
	seen := make(map[string]bool, len(values))
	canonical := make([]string, 0, len(values))
	for _, value := range values {
		language, reliable := languages.Canonical(value)
		if !reliable {
			return nil, errors.New("quality profile has an unreliable original-language routing tag")
		}
		if !seen[language] {
			seen[language] = true
			canonical = append(canonical, language)
		}
	}
	sort.Strings(canonical)
	document["original_language_routing"], _ = json.Marshal(canonical)
	return json.Marshal(document)
}
