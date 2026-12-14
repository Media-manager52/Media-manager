package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

// TestSupportTicketsLifecycle proves reports are stored, listed per person
// and for the owner, resolved with a reply, and limited per day.
func TestSupportTicketsLifecycle(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	viewerID := uuid.NewV7().String()
	ticket, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		ViewerID: viewerID, Viewer: "Liv", Profile: "kids", SessionID: "rec-1", Title: "Frost", IMDb: "tt2294629", Kind: "movie",
		Category: "danish_audio", Message: "Kun engelsk", Telemetry: map[string]any{"release": "Frost.2013.1080p"},
	}, now)
	if err != nil || ticket.Status != "open" {
		t.Fatalf("create = %+v, %v", ticket, err)
	}
	if _, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{Viewer: "Liv", Profile: "kids", Title: "Frost", Category: "hack"}, now); !errors.Is(err, streamingstore.ErrSupportTicketInvalid) {
		t.Fatalf("bad category err = %v", err)
	}
	open, err := store.ListSupportTickets(ctx, "open", 0)
	if err != nil || len(open) != 1 || open[0].Telemetry["release"] != "Frost.2013.1080p" {
		t.Fatalf("open = %+v, %v", open, err)
	}
	mine, err := store.ListViewerSupportTickets(ctx, viewerID, "Liv", "kids", 0)
	if err != nil || len(mine) != 1 {
		t.Fatalf("mine = %+v, %v", mine, err)
	}
	if other, _ := store.ListViewerSupportTickets(ctx, uuid.NewV7().String(), "Liv", "kids", 0); len(other) != 0 {
		t.Fatalf("another person sees %d reports", len(other))
	}
	resolved, err := store.ResolveSupportTicket(ctx, ticket.ID, "Rettet – prøv igen", now.Add(time.Minute))
	if err != nil || resolved.Status != "resolved" || resolved.Reply != "Rettet – prøv igen" || resolved.ResolvedAt == nil {
		t.Fatalf("resolve = %+v, %v", resolved, err)
	}
	if _, err := store.ResolveSupportTicket(ctx, uuid.NewV7(), "", now); !errors.Is(err, streamingstore.ErrSupportTicketNotFound) {
		t.Fatalf("unknown id err = %v", err)
	}
	for i := 1; i < streamingstore.MaxSupportTicketsPerDay; i++ {
		if _, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{ViewerID: viewerID, Viewer: "Liv", Profile: "kids", Title: "Frost", Category: "other"}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{ViewerID: viewerID, Viewer: "Liv", Profile: "kids", Title: "Frost", Category: "other"}, now); !errors.Is(err, streamingstore.ErrSupportTicketLimit) {
		t.Fatalf("limit err = %v", err)
	}
}
