package settings

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type memoryRuntimeSettings struct {
	values map[string][]byte
}

func newMemoryRuntimeSettings() *memoryRuntimeSettings {
	return &memoryRuntimeSettings{values: map[string][]byte{}}
}

func (m *memoryRuntimeSettings) RuntimeSetting(_ context.Context, key string, target any) (bool, error) {
	raw, ok := m.values[key]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return false, err
	}
	return true, nil
}

func (m *memoryRuntimeSettings) SetRuntimeSetting(_ context.Context, key string, value any, _ time.Time) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	m.values[key] = raw
	return nil
}

func TestLanePauseFlagsRoundTripAndProtectedLanesIgnoreThem(t *testing.T) {
	ctx := context.Background()
	store := newMemoryRuntimeSettings()
	now := time.Now()

	lanes, err := Lanes(ctx, store)
	if err != nil || len(lanes) != len(laneCatalog) {
		t.Fatalf("initial lanes = %+v err=%v", lanes, err)
	}
	for _, lane := range lanes {
		if lane.Paused {
			t.Fatalf("new lane %s is paused", lane.ID)
		}
		if lane.ID != LanePremeasure && lane.ID != LaneExplore && lane.ID != LaneCatalogRefresh && lane.Pausable {
			t.Fatalf("protected lane %s is pausable", lane.ID)
		}
	}

	for _, id := range []string{LanePremeasure, LaneExplore, LaneCatalogRefresh} {
		if err := SetLanePaused(ctx, store, id, true, now); err != nil {
			t.Fatalf("pause %s: %v", id, err)
		}
		paused, err := LanePaused(ctx, store, id)
		if err != nil || !paused {
			t.Fatalf("paused %s = %v, %v; want true", id, paused, err)
		}
	}

	// The raw runtime_settings value holds the per-lane flags.
	var raw map[string]map[string]bool
	if err := json.Unmarshal(store.values[BackgroundLanesKey], &raw); err != nil || !raw["paused"][LanePremeasure] || !raw["paused"][LaneExplore] || !raw["paused"][LaneCatalogRefresh] {
		t.Fatalf("stored lane flags = %s err=%v", store.values[BackgroundLanesKey], err)
	}

	// Even if a protected lane flag is seeded directly in the store, the
	// protected lanes ignore it and always report not paused.
	seeded := newMemoryRuntimeSettings()
	if err := seeded.SetRuntimeSetting(ctx, BackgroundLanesKey, laneState{Paused: map[string]bool{
		LaneBackup: true, LaneNotification: true, LaneCleanup: true,
	}}, now); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{LaneBackup, LaneNotification, LaneCleanup} {
		if paused, err := LanePaused(ctx, seeded, id); err != nil || paused {
			t.Fatalf("protected lane %s paused = %v, %v; want false", id, paused, err)
		}
		if err := SetLanePaused(ctx, seeded, id, true, now); !errors.Is(err, ErrLaneProtected) {
			t.Fatalf("pausing %s err = %v, want ErrLaneProtected", id, err)
		}
	}
	if lanes, err := Lanes(ctx, seeded); err != nil {
		t.Fatal(err)
	} else {
		for _, lane := range lanes {
			if lane.Paused {
				t.Fatalf("protected lane %s reported paused from stored flag", lane.ID)
			}
		}
	}
	if paused, err := LanePaused(ctx, store, LanePremeasure); err != nil || !paused {
		t.Fatalf("saved premeasure flag lost on fresh read: paused=%v err=%v", paused, err)
	}
	if err := SetLanePaused(ctx, store, LanePremeasure, false, now); err != nil {
		t.Fatal(err)
	}
	if paused, err := LanePaused(ctx, store, LanePremeasure); err != nil || paused {
		t.Fatalf("resumed premeasure paused=%v err=%v", paused, err)
	}
	if err := SetLanePaused(ctx, store, "nope", true, now); !errors.Is(err, ErrLaneUnknown) {
		t.Fatalf("unknown lane err = %v, want ErrLaneUnknown", err)
	}
}
