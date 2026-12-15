package stremio

import (
	"context"
	"errors"
	"testing"
)

type fakeInsightsBackend struct {
	insights MeasurementInsights
	err      error
	calls    int
}

func (f *fakeInsightsBackend) MeasurementInsights(context.Context) (MeasurementInsights, error) {
	f.calls++
	return f.insights, f.err
}

func TestLoadExploreGroupsNeedsTwoMeasurementsAndHalfDanishAudio(t *testing.T) {
	a := newAddon(config{UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	if groups := a.loadExploreGroups(context.Background()); groups != nil {
		t.Fatalf("nil backend returned %v", groups)
	}
	backend := &fakeInsightsBackend{insights: MeasurementInsights{Groups: []ReleaseGroupInsight{
		{Name: "Good", Measured: 2, DanishAudio: 1},
		{Name: "low", Measured: 3, DanishAudio: 1},
		{Name: "solo", Measured: 1, DanishAudio: 1},
		{Name: "zero", Measured: 2, DanishAudio: 0},
	}}}
	a.insights = backend
	groups := a.loadExploreGroups(context.Background())
	if backend.calls != 1 || len(groups) != 1 || !groups["good"] {
		t.Fatalf("calls=%d groups=%v, want only the good group", backend.calls, groups)
	}
	failing := &fakeInsightsBackend{err: errors.New("database down")}
	a.insights = failing
	if groups := a.loadExploreGroups(context.Background()); groups != nil {
		t.Fatalf("failed backend returned %v", groups)
	}
}
