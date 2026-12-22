package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"testing"
	"time"
	"uuid"
)

// TestStreamingViewersStoreCRUDAndIdempotentLegacyImport proves streaming
// viewers persist in PostgreSQL with case-insensitive name uniqueness, O(1)
// token-hash lookup, SealedSecretsExist protection and idempotent one-time
// legacy JSON import.
func TestStreamingViewersStoreCRUDAndIdempotentLegacyImport(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	sealedExists, err := store.SealedSecretsExist(ctx)
	if err != nil || sealedExists {
		t.Fatalf("empty store SealedSecretsExist = %v, %v", sealedExists, err)
	}

	makeHash := func(token string) []byte {
		sum := sha256.Sum256([]byte(token))
		return sum[:]
	}
	makeCipher := func(seed byte) []byte {
		buf := make([]byte, 64)
		for i := range buf {
			buf[i] = seed + byte(i)
		}
		return buf
	}

	guestUntil := now.Add(-time.Hour)
	legacy := []StreamingViewerRecord{
		{
			ID:              uuid.NewV7(),
			Name:            "Mor",
			Profile:         "main",
			TokenHash:       makeHash("token-mor-00000000000000000000000000000000000000"),
			TokenCiphertext: makeCipher(1),
			DolbyVision:     "yes",
			Device:          "4k",
			Language:        "danish_audio",
			CreatedAt:       now.Add(-48 * time.Hour),
		},
		{
			ID:              uuid.NewV7(),
			Name:            "Liv",
			Profile:         "kids",
			TokenHash:       makeHash("token-liv-00000000000000000000000000000000000000"),
			TokenCiphertext: makeCipher(2),
			DolbyVision:     "no",
			Device:          "hd",
			ExpiresAt:       &guestUntil,
			CreatedAt:       now.Add(-24 * time.Hour),
		},
	}
	imported, ran, err := store.ImportLegacyStreamingViewers(ctx, legacy, true, now)
	if err != nil || !ran || imported != 2 {
		t.Fatalf("first import = (%d, %v, %v), want (2, true, nil)", imported, ran, err)
	}
	settings, err := store.GetStreamingAddonSettings(ctx)
	if err != nil || !settings.SharedLinksDisabled || settings.ImportedLegacyViewersAt == nil {
		t.Fatalf("settings after import = %+v, %v", settings, err)
	}

	// Viewer tokens are sealed with the server key, so SealedSecretsExist must
	// protect the key file from ever being silently replaced.
	sealedExists, err = store.SealedSecretsExist(ctx)
	if err != nil || !sealedExists {
		t.Fatalf("SealedSecretsExist after viewer import = %v, %v", sealedExists, err)
	}

	// Second import must be a strict no-op.
	imported2, ran2, err := store.ImportLegacyStreamingViewers(ctx, legacy, false, now.Add(time.Minute))
	if err != nil || ran2 || imported2 != 0 {
		t.Fatalf("second import = (%d, %v, %v), want (0, false, nil)", imported2, ran2, err)
	}

	// O(1) hash lookup returns the exact viewer.
	byHash, err := store.StreamingViewerByTokenHash(ctx, legacy[0].TokenHash)
	if err != nil || byHash.Name != "Mor" || byHash.DolbyVision != "yes" || byHash.Device != "4k" || byHash.Language != "danish_audio" || !bytes.Equal(byHash.TokenCiphertext, legacy[0].TokenCiphertext) {
		t.Fatalf("StreamingViewerByTokenHash = %+v, %v", byHash, err)
	}

	// A guest pass keeps its end, and the profile is taken as given.
	if guest, err := store.StreamingViewerByTokenHash(ctx, legacy[1].TokenHash); err != nil || guest.Profile != "kids" || guest.ExpiresAt == nil || !guest.ExpiresAt.Equal(guestUntil) {
		t.Fatalf("imported guest = %+v, %v", guest, err)
	}

	// Case-insensitive duplicate name is rejected.
	_, err = store.CreateStreamingViewer(ctx, StreamingViewerRecord{
		Name:            "mor",
		Profile:         "main",
		TokenHash:       makeHash("token-dup-00000000000000000000000000000000000000"),
		TokenCiphertext: makeCipher(3),
	})
	if !errors.Is(err, ErrStreamingViewerExists) {
		t.Fatalf("duplicate name err = %v, want ErrStreamingViewerExists", err)
	}

	// Update preserves token hash and ciphertext while changing name/prefs/limits.
	newName := "Mamma"
	newDV := "no"
	newDevice := "mobile"
	maxStreams := 2
	updated, err := store.UpdateStreamingViewer(ctx, "MOR", &newName, &newDV, &newDevice, &maxStreams, nil, nil, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Mamma" || updated.DolbyVision != "no" || updated.Device != "mobile" || updated.MaxConcurrentStreams != 2 || !bytes.Equal(updated.TokenHash, legacy[0].TokenHash) {
		t.Fatalf("updated = %+v", updated)
	}

	if updated, err := store.SetStreamingViewerLanguage(ctx, "Mamma", "danish_subtitles", now.Add(150*time.Second)); err != nil || updated.Language != "danish_subtitles" || updated.Name != "Mamma" {
		t.Fatalf("set language = %+v, %v", updated, err)
	}
	if _, err := store.SetStreamingViewerLanguage(ctx, "Mamma", "klingon", now.Add(160*time.Second)); !errors.Is(err, ErrStreamingViewerInvalid) {
		t.Fatalf("invalid language err = %v", err)
	}

	// Rename collision is rejected.
	collide := "liv"
	if _, err := store.UpdateStreamingViewer(ctx, "Mamma", &collide, nil, nil, nil, nil, nil, now.Add(3*time.Minute)); !errors.Is(err, ErrStreamingViewerExists) {
		t.Fatalf("rename collision err = %v, want ErrStreamingViewerExists", err)
	}

	// Shared links toggle persists independently.
	if err := store.SetStreamingSharedLinksDisabled(ctx, false, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	settings, err = store.GetStreamingAddonSettings(ctx)
	if err != nil || settings.SharedLinksDisabled {
		t.Fatalf("settings after re-enable = %+v, %v", settings, err)
	}

	// Deleting every viewer still keeps imported_legacy_viewers_at set so a
	// stale file can never be imported a second time.
	if err := store.DeleteStreamingViewer(ctx, "Mamma", now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteStreamingViewer(ctx, "Liv", now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteStreamingViewer(ctx, "Liv", now.Add(5*time.Minute)); !errors.Is(err, ErrStreamingViewerNotFound) {
		t.Fatalf("delete missing err = %v, want ErrStreamingViewerNotFound", err)
	}
	imported3, ran3, err := store.ImportLegacyStreamingViewers(ctx, legacy, true, now.Add(6*time.Minute))
	if err != nil || ran3 || imported3 != 0 {
		t.Fatalf("import after deleting all viewers = (%d, %v, %v), want (0, false, nil)", imported3, ran3, err)
	}
}

func TestStreamingViewerTokenRotation(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	now := time.Now().UTC()
	oldHash, newHash := sha256.Sum256([]byte("old")), sha256.Sum256([]byte("new"))
	rec, err := store.CreateStreamingViewer(ctx, StreamingViewerRecord{ID: uuid.NewV7(), Name: "Liv", Profile: "kids", TokenHash: oldHash[:], TokenCiphertext: make([]byte, 64), CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := store.RotateStreamingViewerToken(ctx, rec.ID, newHash[:], bytes.Repeat([]byte{7}, 64), now.Add(time.Minute))
	if err != nil || rotated.ID != rec.ID || !bytes.Equal(rotated.TokenHash, newHash[:]) {
		t.Fatalf("rotated = %+v, %v", rotated, err)
	}
	if _, err := store.StreamingViewerByTokenHash(ctx, oldHash[:]); !errors.Is(err, ErrStreamingViewerNotFound) {
		t.Fatalf("old hash err = %v", err)
	}
	if _, err := store.RotateStreamingViewerToken(ctx, uuid.NewV7(), newHash[:], make([]byte, 64), now); !errors.Is(err, ErrStreamingViewerNotFound) {
		t.Fatalf("unknown err = %v", err)
	}
}
