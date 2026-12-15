package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

func TestReleaseBansAddListRemove(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	now := time.Now().UTC()
	if err := store.AddReleaseBan(ctx, streamingstore.ReleaseBan{TitleKey: "wrongaudio2020", ReleaseTitle: "Wrong.Audio.2020", Reason: "Mangler dansk tale"}, now); err != nil {
		t.Fatal(err)
	}
	if err := store.AddReleaseBan(ctx, streamingstore.ReleaseBan{TitleKey: "wrongaudio2020", ReleaseTitle: "Wrong.Audio.2020", Reason: "Forkert film"}, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	bans, err := store.ReleaseBans(ctx)
	if err != nil || len(bans) != 1 || bans[0].Reason != "Forkert film" || !bans[0].CreatedAt.Equal(now.Truncate(time.Microsecond)) {
		t.Fatalf("bans = %+v, %v", bans, err)
	}
	if err := store.AddReleaseBan(ctx, streamingstore.ReleaseBan{}, now); !errors.Is(err, streamingstore.ErrReleaseBanInvalid) {
		t.Fatalf("empty err = %v", err)
	}
	if err := store.RemoveReleaseBan(ctx, "wrongaudio2020"); err != nil {
		t.Fatal(err)
	}
	if bans, _ := store.ReleaseBans(ctx); len(bans) != 0 {
		t.Fatalf("after remove = %+v", bans)
	}
}

func TestReleaseBanStorageRoundTripIsIdempotent(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	now := time.Now().UTC().Truncate(time.Microsecond)
	ban := streamingstore.ReleaseBan{
		TitleKey: "klaus20191080pwebdl|movie:tt1234567", ReleaseKey: "klaus20191080pwebdl",
		ReleaseTitle: "Klaus.2019.NORDiC.1080p.WEB-DL-GRP", Reason: "Fejlrapport: Mangler dansk tale",
		ScopeKind: "movie", ScopeIMDb: "tt1234567", ScopeTitle: "Klaus",
	}
	for range 2 {
		if err := store.AddReleaseBan(ctx, ban, now); err != nil {
			t.Fatalf("add ban: %v", err)
		}
	}
	bans, err := store.ReleaseBans(ctx)
	if err != nil || len(bans) != 1 {
		t.Fatalf("after repeat add = %+v, %v", bans, err)
	}
	got := bans[0]
	if got.TitleKey != ban.TitleKey || got.ReleaseKey != ban.ReleaseKey || got.ReleaseTitle != ban.ReleaseTitle || got.Reason != ban.Reason ||
		got.ScopeKind != ban.ScopeKind || got.ScopeIMDb != ban.ScopeIMDb || got.ScopeTitle != ban.ScopeTitle || !got.CreatedAt.Equal(now) {
		t.Fatalf("round trip = %+v, want %+v", got, ban)
	}
	for range 2 {
		if err := store.RemoveReleaseBan(ctx, ban.TitleKey); err != nil {
			t.Fatalf("remove ban: %v", err)
		}
	}
	if bans, err := store.ReleaseBans(ctx); err != nil || len(bans) != 0 {
		t.Fatalf("after repeat remove = %+v, %v", bans, err)
	}
}
