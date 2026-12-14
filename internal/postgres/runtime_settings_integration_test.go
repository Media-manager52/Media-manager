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
