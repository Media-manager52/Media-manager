package stremio

import "context"

// Background lane identifiers the owner can pause from System → Opgaver.
const (
	LanePremeasure     = "premeasure"
	LaneExplore        = "explore"
	LaneCatalogRefresh = "catalog_refresh"
)

// LanePauseBackend reports whether the owner paused a background lane. The
// running server reads Media Manager's runtime_settings through it.
type LanePauseBackend interface {
	LanePaused(ctx context.Context, lane string) (bool, error)
}

// lanePaused reports whether the lane is paused. A failed read is logged and
// treated as not paused so background work is never stopped by a read error.
func (a *addon) lanePaused(ctx context.Context, lane string) bool {
	if a == nil || a.lanes == nil {
		return false
	}
	paused, err := a.lanes.LanePaused(ctx, lane)
	if err != nil {
		logf("baggrundsbåne %s: kunne ikke læse pausestatus: %v", lane, err)
		return false
	}
	return paused
}
