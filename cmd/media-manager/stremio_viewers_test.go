package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/backups"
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

// A database restored without its key still opens: the people are kept, only
// their addresses are missing until the owner makes new ones.
func TestViewerSealedWithAnotherKeyIsKeptWithoutAnAddress(t *testing.T) {
	old, err := integrationsecrets.New(stubSecretStore{}, strings.Repeat("01", 32))
	if err != nil {
		t.Fatal(err)
	}
	current, err := integrationsecrets.New(stubSecretStore{}, strings.Repeat("02", 32))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := (&pgViewerBackend{secrets: old}).sealViewer(stremio.Viewer{Name: "Mor", Profile: "teen", Token: strings.Repeat("9a", 24), Device: "4k"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	got := (&pgViewerBackend{secrets: current}).viewerOrLocked(rec)
	if got.Token != "" || got.Name != "Mor" || got.Profile != "teen" || got.Device != "4k" || got.ID != rec.ID.String() {
		t.Fatalf("viewer = %+v", got)
	}
	if again := (&pgViewerBackend{secrets: old}).viewerOrLocked(rec); again.Token != strings.Repeat("9a", 24) {
		t.Fatal("the old key no longer opens the address")
	}
}

// On a new server the key file is the new server's own; the key saved from the
// old server is set as BACKUP_ENCRYPTION_KEY and must open the old backup.
func TestDecryptBackupTriesTheKeyFileAndTheSavedKey(t *testing.T) {
	directory := t.TempDir()
	key := func(fill byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32)) }
	plain := bytes.Repeat([]byte("database "), 40_000)
	encrypted := filepath.Join(directory, "old.mmbackup")
	file, err := os.Create(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if err := backups.Encrypt(file, bytes.NewReader(plain), bytes.Repeat([]byte{7}, 32)); err != nil {
		t.Fatal(err)
	}
	file.Close()
	keyFile := filepath.Join(directory, "backup-encryption.key")
	for _, test := range []struct {
		inFile, own string
		ok          bool
	}{{key(1), key(7), true}, {key(7), key(1), true}, {key(7), "", true}, {key(1), key(2), false}, {key(1), "", false}} {
		if err := os.WriteFile(keyFile, []byte(test.inFile+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(backups.KeyFileReference, keyFile)
		t.Setenv(backups.KeyReference, test.own)
		output := filepath.Join(directory, "out.dump")
		os.Remove(output)
		err := decryptBackup([]string{encrypted, output})
		if (err == nil) != test.ok {
			t.Fatalf("%+v: err=%v", test, err)
		}
		got, readErr := os.ReadFile(output)
		if test.ok && !bytes.Equal(got, plain) {
			t.Fatalf("%+v: wrong content (%d bytes)", test, len(got))
		}
		if !test.ok && !os.IsNotExist(readErr) {
			t.Fatal("a failed decrypt left a file behind")
		}
	}
}
