package postgres

import (
	"context"
	"os"
	"testing"
	"time"
	"uuid"
)

func TestViewerSharingAlertsPersistAndClear(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	viewerID := uuid.NewV7().String()
	first := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	last := first.Add(15 * time.Minute)
	alert := ViewerSharingAlert{
		ViewerID: viewerID, Viewer: "Thor", Profile: "main",
		Addresses: []string{"198.51.100.7", "203.0.113.5"}, Titles: []string{"Frost"},
		FirstSeen: first, LastSeen: last,
	}
	if err := store.SaveViewerSharingAlert(ctx, alert); err != nil {
		t.Fatal(err)
	}
	// A refresh keeps the first sighting, moves the last sighting forward and
	// keeps the merged addresses and titles from the tracker.
	updated := alert
	updated.Addresses = []string{"198.51.100.7", "203.0.113.5", "203.0.113.99"}
	updated.Titles = []string{"Frost", "Druk"}
	updated.FirstSeen = first.Add(5 * time.Minute)
	updated.LastSeen = last.Add(30 * time.Minute)
	if err := store.SaveViewerSharingAlert(ctx, updated); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadViewerSharingAlerts(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("load alerts = %+v, %v", got, err)
	}
	if got[0].ViewerID != viewerID || !got[0].FirstSeen.Equal(first) || !got[0].LastSeen.Equal(updated.LastSeen) || len(got[0].Addresses) != 3 || len(got[0].Titles) != 2 {
		t.Fatalf("merged alert = %+v", got[0])
	}
	if err := store.ClearViewerSharingAlerts(ctx, viewerID); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LoadViewerSharingAlerts(ctx); err != nil || len(got) != 0 {
		t.Fatalf("after clear = %+v, %v", got, err)
	}
}
