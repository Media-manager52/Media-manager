package main

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	metadataproviders "github.com/media-manager/media-manager/internal/adapters/metadataproviders"
	"github.com/media-manager/media-manager/internal/adapters/seerr"
	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/catalog"
)

func TestNewMetadataServiceLeavesUnconfiguredProvidersNil(t *testing.T) {
	service := newMetadataService(nil, nil, nil)
	if service.TMDB != nil || service.TVDB != nil || service.Simkl != nil {
		t.Fatalf("unconfigured providers must stay nil interfaces: %#v", service)
	}
	// Seerr intake enriches through this path; with no direct provider it must
	// fall back to Seerr's TMDB data instead of calling a nil client.
	result, err := service.Build(context.Background(), catalog.KindMovie, 603, seerr.Metadata{ID: 603, Title: "The Matrix", ReleaseDate: "1999-03-31"}, nil, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if result.EnrichmentState != "tmdb_via_seerr" || result.ProviderStates["tmdb"] != "seerr_fallback" {
		t.Fatalf("unexpected enrichment: state=%q providers=%v", result.EnrichmentState, result.ProviderStates)
	}
}

func TestBackgroundTasksCanBeDisabledWithoutChangingTheDefault(t *testing.T) {
	for _, value := range []string{"", "on", "ON"} {
		if !backgroundTasksEnabled(value) {
			t.Fatalf("background tasks unexpectedly disabled for %q", value)
		}
	}
	for _, value := range []string{"off", "OFF", " off \n"} {
		if backgroundTasksEnabled(value) {
			t.Fatalf("background tasks remain enabled for %q", value)
		}
	}
}

func TestCoreBackgroundTasksAndBackupScheduleAreIndependentOfAcquisition(t *testing.T) {
	for _, value := range []string{"", "on", "ON"} {
		if !coreBackgroundTasksEnabled(value) {
			t.Fatalf("core background tasks unexpectedly disabled for %q", value)
		}
	}
	for _, value := range []string{"off", "OFF", " off \n"} {
		if coreBackgroundTasksEnabled(value) {
			t.Fatalf("core background tasks remain enabled for %q", value)
		}
	}
	t.Setenv("BACKUP_SCHEDULE", "")
	cfg := backupSettings{Configured: true}
	if view := backupScheduleView(cfg, true); !view.Enabled {
		t.Fatalf("backupScheduleView(core=true)=%+v, want Enabled=true", view)
	}
	if view := backupScheduleView(cfg, false); view.Enabled {
		t.Fatalf("backupScheduleView(core=false)=%+v, want Enabled=false", view)
	}
}

func TestCoreOutboxHandlersStayStrictlyScopedToCoreLanes(t *testing.T) {
	handlers := coreOutboxHandlers(background{})
	want := map[string]bool{
		"backup.create_requested":        true,
		"backup.offsite_requested":       true,
		"notification.deliver_requested": true,
	}
	if len(handlers) != len(want) {
		t.Fatalf("coreOutboxHandlers keys=%d, want %d", len(handlers), len(want))
	}
	except := map[string]bool{}
	for _, event := range acquisitionLaneExceptEvents() {
		except[event] = true
	}
	for event := range want {
		if _, ok := handlers[event]; !ok {
			t.Fatalf("coreOutboxHandlers missing %q", event)
		}
		if !except[event] {
			t.Fatalf("acquisitionLaneExceptEvents missing core event %q", event)
		}
	}
}

func TestNewMetadataServiceKeepsConfiguredProviders(t *testing.T) {
	tmdb := &metadataproviders.TMDBSource{EnvironmentToken: "token"}
	service := newMetadataService(tmdb, nil, nil)
	if service.TMDB == nil || service.TVDB != nil || service.Simkl != nil {
		t.Fatalf("only the configured provider should be wired: %#v", service)
	}
}

func TestDecryptBackupWritesAuthenticatedDump(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	t.Setenv("BACKUP_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	encryptedPath := filepath.Join(t.TempDir(), "input.mmbak")
	outputPath := filepath.Join(t.TempDir(), "output.dump")
	encrypted, err := os.Create(encryptedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := backups.Encrypt(encrypted, strings.NewReader("postgres custom dump"), key); err != nil {
		t.Fatal(err)
	}
	if err := encrypted.Close(); err != nil {
		t.Fatal(err)
	}
	if err := decryptBackup([]string{encryptedPath, outputPath}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "postgres custom dump" {
		t.Fatalf("decrypted content=%q", content)
	}
}

func writeEncryptedBackupFixture(t *testing.T, path string, plaintext string) []byte {
	t.Helper()
	key := []byte("0123456789abcdef0123456789abcdef")
	t.Setenv("BACKUP_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := backups.Encrypt(file, strings.NewReader(plaintext), key); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestDecryptBackupRejectsSameInputAndOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "same.mmbak")
	before := writeEncryptedBackupFixture(t, path, "postgres custom dump")
	if err := decryptBackup([]string{path, path}); err == nil {
		t.Fatal("same input/output path was accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("input backup changed after same-path rejection")
	}
}

func TestDecryptBackupLeavesNoPartialOutputOnTamper(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "tampered.mmbak")
	output := filepath.Join(dir, "should-not-exist.dump")
	body := writeEncryptedBackupFixture(t, input, "postgres custom dump")
	body[len(body)-1] ^= 0xff
	if err := os.WriteFile(input, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := decryptBackup([]string{input, output}); err == nil {
		t.Fatal("tampered backup was accepted")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("partial plaintext output remains: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".media-manager-backup-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary plaintext files remain: %v", matches)
	}
}

func TestPlayerTokenIsOptionalLongAndDistinctFromOwner(t *testing.T) {
	owner := strings.Repeat("o", 32)
	if value, err := playerTokenFrom("  ", owner); err != nil || value != "" {
		t.Fatalf("empty player token: %q %v", value, err)
	}
	if _, err := playerTokenFrom(strings.Repeat("p", 31), owner); err == nil {
		t.Fatal("a short player token must be refused")
	}
	if _, err := playerTokenFrom(owner, owner); err == nil {
		t.Fatal("the owner token must not be reused as the player token")
	}
	if value, err := playerTokenFrom(" "+strings.Repeat("p", 40)+"\n", owner); err != nil || value != strings.Repeat("p", 40) {
		t.Fatalf("valid player token: %q %v", value, err)
	}
}

// TestConnectionSecretsNeverResolveServerCredentials proves a connection
// cannot name the owner token, a backup or encryption key or the database URL
// as its secret: a connection check would send it to the connection's own
// address. Ordinary connection references still resolve.
func TestConnectionSecretsNeverResolveServerCredentials(t *testing.T) {
	t.Setenv("OWNER_TOKEN", "owner-token-value")
	t.Setenv("BACKUP_ENCRYPTION_KEY", "backup-key-value")
	t.Setenv("SECRET_ENCRYPTION_KEY", "secret-key-value")
	t.Setenv("DATABASE_URL", "postgres://user:password@db/media")
	t.Setenv("PLEX_TOKEN", "plex-token-value")
	resolve := connectionSecretResolver(nil)
	for _, reference := range []string{"OWNER_TOKEN", "owner_token", "BACKUP_ENCRYPTION_KEY", "BACKUP_ENCRYPTION_KEY_FILE", "SECRET_ENCRYPTION_KEY", "DATABASE_URL", "PLAYER_TOKEN", "OLDBOYS_CREDENTIAL_ENCRYPTION_KEY"} {
		if value, err := resolve(reference); err == nil || value != "" {
			t.Fatalf("%s resolved to %q, want a refusal", reference, value)
		}
	}
	if value, err := resolve("PLEX_TOKEN"); err != nil || value != "plex-token-value" {
		t.Fatalf("PLEX_TOKEN=%q err=%v, want the connection secret", value, err)
	}
}

func TestBackupWorkerRefusesToStartWithoutABackupKey(t *testing.T) {
	t.Setenv("BACKUP_ENCRYPTION_KEY", "")
	t.Setenv("BACKUP_ENCRYPTION_KEY_FILE", "")
	err := runBackupWorker()
	if err == nil || !strings.Contains(err.Error(), "backup encryption key") {
		t.Fatalf("err = %v", err)
	}
}

func TestTheBackupPageNamesTheKeyFileWheneverItsKeyIsUsed(t *testing.T) {
	for _, name := range []string{"BACKUP_DIRECTORY", "BACKUP_OFFSITE_KIND", "BACKUP_OFFSITE_PREFIX"} {
		t.Setenv(name, "")
	}
	file := filepath.Join(t.TempDir(), "backup-encryption.key")
	inFile := base64.StdEncoding.EncodeToString(make([]byte, 32))
	set := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	t.Setenv(backups.KeyFileReference, file)
	t.Setenv(backups.KeyReference, set)
	// Only the key that was set: it is used, and there is no file to name.
	settings, err := loadBackupSettings(nil)
	if err != nil || !settings.Configured || settings.KeyFile != "" {
		t.Fatalf("without a file: %+v %v", settings, err)
	}
	// A key file from the first start keeps winning, so the page must name it:
	// the key that was set later opens none of the backups.
	if err := os.WriteFile(file, []byte(inFile+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err = loadBackupSettings(nil)
	if used, _ := requiredSecret(backups.KeyReference); err != nil || used != inFile || settings.KeyFile != file {
		t.Fatalf("with both: used=%q %+v %v", used, settings, err)
	}
}
