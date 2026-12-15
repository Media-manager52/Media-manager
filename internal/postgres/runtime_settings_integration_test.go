package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRuntimeSettingsRoundTrip(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	type modules struct {
		PlexLibrary bool `json:"plex_library"`
	}
	got := modules{PlexLibrary: true}
	if found, err := store.RuntimeSetting(ctx, "modules", &got); err != nil || found || !got.PlexLibrary {
		t.Fatalf("unset = %v, %v, %+v", found, err, got)
	}
	for _, want := range []bool{false, true} {
		if err := store.SetRuntimeSetting(ctx, "modules", modules{PlexLibrary: want}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if found, err := store.RuntimeSetting(ctx, "modules", &got); err != nil || !found || got.PlexLibrary != want {
			t.Fatalf("after save %v = %v, %v, %+v", want, found, err, got)
		}
	}
	if err := store.SetRuntimeSetting(ctx, "Bad Key", true, time.Now()); err == nil {
		t.Fatal("invalid key accepted")
	}
}

// TestBackgroundLanePauseFlagRoundTripsThroughRuntimeSettings proves the
// per-lane pause flag survives a write and read through runtime_settings.
func TestBackgroundLanePauseFlagRoundTripsThroughRuntimeSettings(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	type lanes struct {
		Paused map[string]bool `json:"paused"`
	}
	want := lanes{Paused: map[string]bool{"premeasure": true, "explore": false, "catalog_refresh": true}}
	if err := store.SetRuntimeSetting(ctx, "background_lanes", want, time.Now()); err != nil {
		t.Fatal(err)
	}
	var got lanes
	if found, err := store.RuntimeSetting(ctx, "background_lanes", &got); err != nil || !found ||
		!got.Paused["premeasure"] || got.Paused["explore"] || !got.Paused["catalog_refresh"] {
		t.Fatalf("lane flag round-trip found=%v err=%v got=%+v", found, err, got)
	}
	want.Paused["premeasure"] = false
	if err := store.SetRuntimeSetting(ctx, "background_lanes", want, time.Now()); err != nil {
		t.Fatal(err)
	}
	got = lanes{}
	if found, err := store.RuntimeSetting(ctx, "background_lanes", &got); err != nil || !found ||
		got.Paused["premeasure"] || !got.Paused["catalog_refresh"] {
		t.Fatalf("lane flag update found=%v err=%v got=%+v", found, err, got)
	}
}
