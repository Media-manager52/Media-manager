package postgres

import (
	"context"
	"crypto/sha256"
	"os"
	"testing"
	"time"
	"uuid"
)

// TestViewerGuestPassEndIsStoredAndCleared proves a guest pass end survives a
// reload, can be moved, and a zero time removes it again.
func TestViewerGuestPassEndIsStoredAndCleared(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Second)
	end := now.Add(48 * time.Hour)
	hash := sha256.Sum256([]byte("guest-token"))
	created, err := store.CreateStreamingViewer(ctx, StreamingViewerRecord{
		ID: uuid.NewV7(), Name: "Gæst", Profile: "kids", TokenHash: hash[:], TokenCiphertext: make([]byte, 64), ExpiresAt: &end, CreatedAt: now,
	})
	if err != nil || created.ExpiresAt == nil {
		t.Fatalf("create = %+v, %v", created, err)
	}
	loaded, err := store.ListStreamingViewers(ctx)
	if err != nil || len(loaded) != 1 || loaded[0].ExpiresAt == nil || !loaded[0].ExpiresAt.Equal(end) {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
	later := now.Add(7 * 24 * time.Hour)
	if updated, err := store.UpdateStreamingViewer(ctx, "gæst", nil, nil, nil, nil, nil, &later, now.Add(time.Minute)); err != nil || !updated.ExpiresAt.Equal(later) {
		t.Fatalf("move end = %+v, %v", updated, err)
	}
	if updated, err := store.UpdateStreamingViewer(ctx, "Gæst", nil, nil, nil, nil, nil, &time.Time{}, now.Add(2*time.Minute)); err != nil || updated.ExpiresAt != nil {
		t.Fatalf("clear end = %+v, %v", updated, err)
	}
	if loaded, err := store.ListStreamingViewers(ctx); err != nil || loaded[0].ExpiresAt != nil {
		t.Fatalf("reloaded = %+v, %v", loaded, err)
	}
}
