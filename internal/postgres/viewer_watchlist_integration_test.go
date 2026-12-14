package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

func TestViewerWatchlistAddMoveRemoveAndLimit(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	viewer, other := uuid.NewV7().String(), uuid.NewV7().String()
	now := time.Now().UTC()
	add := func(id, imdb string, at time.Time) error {
		return store.AddWatchlistItem(ctx, id, streamingstore.WatchlistItem{IMDb: imdb, Kind: "movie", Title: "Film " + imdb, Year: 2020}, at)
	}
	if err := add(viewer, "tt1", now); err != nil {
		t.Fatal(err)
	}
	if err := add(viewer, "tt2", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := add(viewer, "tt1", now.Add(2*time.Minute)); err != nil { // saved again: moves first
		t.Fatal(err)
	}
	items, err := store.Watchlist(ctx, viewer)
	if err != nil || len(items) != 2 || items[0].IMDb != "tt1" {
		t.Fatalf("items = %+v, %v", items, err)
	}
	if others, _ := store.Watchlist(ctx, other); len(others) != 0 {
		t.Fatalf("other person sees %d", len(others))
	}
	if err := store.AddWatchlistItem(ctx, viewer, streamingstore.WatchlistItem{IMDb: "nm1", Kind: "movie", Title: "X"}, now); !errors.Is(err, streamingstore.ErrWatchlistInvalid) {
		t.Fatalf("bad id err = %v", err)
	}
	if err := store.RemoveWatchlistItem(ctx, viewer, "tt1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < streamingstore.MaxWatchlistItems; i++ {
		if err := add(other, fmt.Sprintf("tt%d", 100+i), now); err != nil {
			t.Fatal(err)
		}
	}
	if err := add(other, "tt999", now); !errors.Is(err, streamingstore.ErrWatchlistFull) {
		t.Fatalf("limit err = %v", err)
	}
}
