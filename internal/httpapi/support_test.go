package httpapi

import (
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

func TestSupportViewCarriesAutomaticActions(t *testing.T) {
	now := time.Now().UTC()
	ticket := streamingstore.SupportTicket{
		ID: uuid.NewV7(), Viewer: "Liv", Profile: "kids", Title: "Frost", Category: "danish_audio", Status: "open", CreatedAt: now,
		Actions: []streamingstore.SupportAction{{
			ID: "a1", Kind: "ban_release", Status: "applied", Release: "Frost.2013.ENGLISH.1080p",
			Detail:  "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.",
			UndoKey: "frost2013english1080p|movie:tt2294629", CreatedAt: now,
		}},
	}
	view := supportView(ticket)
	if len(view.Actions) != 1 || view.Actions[0].Kind != "ban_release" || view.Actions[0].UndoKey == "" {
		t.Fatalf("actions = %+v", view.Actions)
	}
	empty := supportView(streamingstore.SupportTicket{ID: uuid.NewV7(), CreatedAt: now})
	if empty.Actions == nil || len(empty.Actions) != 0 {
		t.Fatalf("empty actions = %#v", empty.Actions)
	}
}
