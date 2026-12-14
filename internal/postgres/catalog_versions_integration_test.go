package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

func TestCatalogVersionsKeepNewestFifty(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC()
	var first uuid.UUID
	for i := 0; i < 52; i++ {
		version, err := store.SaveCatalogVersion(ctx, "kids", []byte(`{"libraries":[{"id":"v`+strings.Repeat("x", i)+`"}]}`), "note", now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if i == 51 {
			first = version.ID
		}
	}
	versions, err := store.ListCatalogVersions(ctx, "kids")
	if err != nil || len(versions) != 50 || versions[0].ID != first {
		t.Fatalf("versions = %d, %v", len(versions), err)
	}
	if main, _ := store.ListCatalogVersions(ctx, "main"); len(main) != 0 {
		t.Fatalf("main sees %d", len(main))
	}
	definition, err := store.CatalogVersionDefinition(ctx, "kids", first)
	if err != nil || !strings.Contains(string(definition), "libraries") {
		t.Fatalf("definition = %s, %v", definition, err)
	}
	if _, err := store.CatalogVersionDefinition(ctx, "main", first); !errors.Is(err, streamingstore.ErrCatalogVersionNotFound) {
		t.Fatalf("other profile err = %v", err)
	}
}
