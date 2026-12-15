package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/backups"
)

func TestDownloadBackupRefusesPathsOutsideBackupDirectory(t *testing.T) {
	store := openHTTPTestStore(t)
	parent := t.TempDir()
	directory := filepath.Join(parent, "backups")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.mmbackup")
	secret := []byte("outside backup folder secret")
	if err := os.WriteFile(outside, secret, 0o600); err != nil {
		t.Fatal(err)
	}
	checksum, size, err := backups.FileDigest(outside)
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(directory, outside)
	if err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test", BackupDirectory: directory, BackupConfigured: true}, store)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	symlinkID := uuid.NewV7()
	if err := os.Symlink(outside, filepath.Join(directory, symlinkID.String()+".mmbackup")); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{outside, relative, symlinkID.String() + ".mmbackup"} {
		record, err := store.CreateBackup(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.StartBackup(ctx, record.ID, now); err != nil {
			t.Fatal(err)
		}
		if err := store.CompleteBackup(ctx, record.ID, filename, size, checksum, 1, now); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/backups/"+record.ID.String()+"/download", nil)
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		if response.Code == http.StatusOK || strings.Contains(response.Body.String(), string(secret)) {
			t.Fatalf("filename %q status=%d body=%q", filename, response.Code, response.Body.String())
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file must stay: %v", err)
	}
}
