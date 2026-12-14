package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

type stubSecretStore struct{}

func (stubSecretStore) SaveIntegrationSecret(context.Context, uuid.UUID, []byte, string, time.Time) error {
	return nil
}

func (stubSecretStore) LoadIntegrationSecret(context.Context, uuid.UUID) ([]byte, error) {
	return nil, integrationsecrets.ErrNotStored
}

func TestPGViewerBackendSealsAndOpensTokenWithHashVerification(t *testing.T) {
	secrets, err := integrationsecrets.New(stubSecretStore{}, strings.Repeat("01", 32))
	if err != nil {
		t.Fatal(err)
	}
	backend := &pgViewerBackend{secrets: secrets}
	rawToken := strings.Repeat("9a", 24)
	viewer := stremio.Viewer{
		Name:        "Mor",
		Profile:     "main",
		Token:       rawToken,
		CreatedAt:   time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		DolbyVision: "yes",
		Device:      "4k",
	}

	rec, err := backend.sealViewer(viewer, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rec.TokenCiphertext, []byte(rawToken)) {
		t.Fatal("sealed viewer record contains plaintext token")
	}
	wantHash := sha256.Sum256([]byte(rawToken))
	if !bytes.Equal(rec.TokenHash, wantHash[:]) {
		t.Fatal("token hash does not match SHA-256 of raw token")
	}

	opened, err := backend.openViewer(rec)
	if err != nil {
		t.Fatal(err)
	}
	if opened.ID != rec.ID.String() || opened.Token != rawToken || opened.Name != "Mor" || opened.Profile != "main" || opened.DolbyVision != "yes" || opened.Device != "4k" {
		t.Fatalf("opened = %+v", opened)
	}

	// Tampered hash fails integrity verification.
	badHash := rec
	badHash.TokenHash = make([]byte, 32)
	if _, err := backend.openViewer(badHash); err == nil {
		t.Fatal("openViewer accepted mismatched token hash")
	}

	// Moved ciphertext bound to another viewer ID fails AAD check.
	moved := rec
	moved.ID = uuid.NewV7()
	if _, err := backend.openViewer(moved); err == nil {
		t.Fatal("openViewer decrypted ciphertext bound to a different viewer ID")
	}

	// Helper returns nil when either store or secrets is absent.
	if newPGViewerBackend(nil, secrets) != nil || newPGViewerBackend(&postgres.Store{}, nil) != nil {
		t.Fatal("newPGViewerBackend should be nil when store or secrets is absent")
	}
}
