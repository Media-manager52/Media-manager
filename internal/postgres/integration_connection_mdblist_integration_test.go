package postgres

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestMDBListIsAWebsiteConnectionWithAFixedAddress(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	created, err := store.CreateIntegration(ctx, Integration{Kind: "mdblist", Name: "MDBList", Enabled: true, Default: true, Config: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatalf("an MDBList connection could not be created: %v", err)
	}
	name := "Mine lister"
	updated, err := store.UpdateIntegrationConnection(ctx, created.ID, IntegrationConnectionPatch{Name: &name}, time.Now())
	if err != nil || updated.Name != name {
		t.Fatalf("rename: %+v %v", updated, err)
	}
	base := "https://example.test"
	var refusal ActionRefusal
	if _, err := store.UpdateIntegrationConnection(ctx, created.ID, IntegrationConnectionPatch{BaseURL: &base}, time.Now()); !errors.As(err, &refusal) || refusal.Code != "invalid_field" {
		t.Fatalf("an MDBList address change was not refused: %v", err)
	}
}
