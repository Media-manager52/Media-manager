package quicksetup

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func (service *Service) profileStep(ctx context.Context, plan kindPlan, profiles []postgres.QualityProfile, apply bool) Step {
	step := Step{ID: plan.profileID, Name: ProfileName}
	for _, profile := range profiles {
		if profile.MediaKind == plan.kind && profile.Default && profile.Enabled {
			step.State, step.Name = StateExists, profile.Name
			return step
		}
	}
	for _, profile := range profiles {
		if profile.MediaKind == plan.kind && strings.EqualFold(strings.TrimSpace(profile.Name), ProfileName) {
			step.State, step.Reason = StateBlocked, ReasonProfileNameTaken
			return step
		}
	}
	if !apply {
		step.State = StateCreate
		return step
	}
	policy, err := danishProfilePolicy()
	if err != nil {
		step.State, step.Reason, step.Detail = StateBlocked, "create_failed", err.Error()
		return step
	}
	if _, err := service.Store.CreateQualityProfile(ctx, postgres.QualityProfile{MediaKind: plan.kind, Name: ProfileName, PolicyVersion: 1, Policy: policy, UpgradesEnabled: true, Default: true, Enabled: true}); err != nil {
		step.State, step.Reason, step.Detail = StateBlocked, "create_failed", err.Error()
		return step
	}
	step.State = StateCreated
	return step
}

// danishProfilePolicy is the "Balanced" preset with Danish subtitles
// required; a Danish audio track satisfies the requirement as well.
func danishProfilePolicy() (json.RawMessage, error) {
	var rules []releases.Rule
	for _, preset := range releases.Presets() {
		if preset.Preset == releases.PresetBalanced {
			rules = preset.Rules
		}
	}
	if len(rules) == 0 {
		return nil, errors.New("the Balanced preset is missing")
	}
	return json.Marshal(map[string]any{
		"rules":                        rules,
		"required_subtitle_languages":  []string{"da"},
		"preferred_subtitle_languages": []string{},
		"required_audio_languages":     []string{},
	})
}
