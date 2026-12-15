// Package settings holds owner-changeable runtime settings kept in the
// runtime_settings key/value store.
package settings

import (
	"context"
	"errors"
	"time"
)

// BackgroundLanesKey is the runtime_settings key for paused background lanes.
const BackgroundLanesKey = "background_lanes"

// Background lane identifiers. The night premeasure, explore measuring and
// catalog refresh lanes can be paused by the owner; backup, notification and
// DB cleanup can never be paused.
const (
	LanePremeasure     = "premeasure"
	LaneExplore        = "explore"
	LaneCatalogRefresh = "catalog_refresh"
	LaneBackup         = "backup"
	LaneNotification   = "notification"
	LaneCleanup        = "cleanup"
)

var (
	// ErrLaneUnknown is returned for a lane id that does not exist.
	ErrLaneUnknown = errors.New("unknown background lane")
	// ErrLaneProtected is returned when trying to pause a lane that can never pause.
	ErrLaneProtected = errors.New("that background lane can never be paused")
)

// Lane is one background lane and its paused state.
type Lane struct {
	ID       string `json:"id"`
	Pausable bool   `json:"pausable"`
	Paused   bool   `json:"paused"`
}

type laneEntry struct {
	id       string
	pausable bool
}

var laneCatalog = []laneEntry{
	{id: LanePremeasure, pausable: true},
	{id: LaneExplore, pausable: true},
	{id: LaneCatalogRefresh, pausable: true},
	{id: LaneBackup},
	{id: LaneNotification},
	{id: LaneCleanup},
}

type laneState struct {
	Paused map[string]bool `json:"paused"`
}

// runtimeSettings is the subset of postgres.Store used here so the lane rules
// can be unit-tested without a database.
type runtimeSettings interface {
	RuntimeSetting(ctx context.Context, key string, target any) (bool, error)
	SetRuntimeSetting(ctx context.Context, key string, value any, now time.Time) error
}

func laneEntryFor(id string) (laneEntry, bool) {
	for _, entry := range laneCatalog {
		if entry.id == id {
			return entry, true
		}
	}
	return laneEntry{}, false
}

func loadLaneState(ctx context.Context, store runtimeSettings) (laneState, error) {
	var state laneState
	if _, err := store.RuntimeSetting(ctx, BackgroundLanesKey, &state); err != nil {
		return laneState{}, err
	}
	return state, nil
}

// Lanes returns every background lane with its pausable flag and paused state.
// Protected lanes always report paused=false, even if an old value was saved.
func Lanes(ctx context.Context, store runtimeSettings) ([]Lane, error) {
	state, err := loadLaneState(ctx, store)
	if err != nil {
		return nil, err
	}
	lanes := make([]Lane, 0, len(laneCatalog))
	for _, entry := range laneCatalog {
		lanes = append(lanes, Lane{
			ID:       entry.id,
			Pausable: entry.pausable,
			Paused:   entry.pausable && state.Paused[entry.id],
		})
	}
	return lanes, nil
}

// LanePaused reports whether the owner paused the named lane. Protected lanes
// always return false because they ignore any stored pause flag.
func LanePaused(ctx context.Context, store runtimeSettings, id string) (bool, error) {
	entry, ok := laneEntryFor(id)
	if !ok {
		return false, ErrLaneUnknown
	}
	if !entry.pausable {
		return false, nil
	}
	state, err := loadLaneState(ctx, store)
	if err != nil {
		return false, err
	}
	return state.Paused[id], nil
}

// SetLanePaused saves one pausable lane's paused state in runtime_settings.
// Unknown and protected lanes are refused.
func SetLanePaused(ctx context.Context, store runtimeSettings, id string, paused bool, now time.Time) error {
	entry, ok := laneEntryFor(id)
	if !ok {
		return ErrLaneUnknown
	}
	if !entry.pausable {
		return ErrLaneProtected
	}
	state, err := loadLaneState(ctx, store)
	if err != nil {
		return err
	}
	if state.Paused == nil {
		state.Paused = map[string]bool{}
	}
	state.Paused[id] = paused
	return store.SetRuntimeSetting(ctx, BackgroundLanesKey, state, now)
}
