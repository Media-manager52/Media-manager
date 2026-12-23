package main

// Settings: environment variables, secret files and the keys Media Manager
// creates on first start.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/postgres"
)

// connectionSecretResolver resolves a connection's secret reference: a key
// saved on the website, or an environment variable. A connection's secret is
// sent to the connection's own address, so the server's own credentials are
// never resolved for one.
func connectionSecretResolver(integrationSecrets *integrationsecrets.Service) func(string) (string, error) {
	return func(reference string) (string, error) {
		if integrationsecrets.IsReference(reference) {
			resolveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return integrationSecrets.Resolve(resolveCtx, reference)
		}
		if postgres.ServerOnlySecretReference(reference) {
			return "", fmt.Errorf("%s is a server credential and cannot be a connection secret", reference)
		}
		return requiredSecret(reference)
	}
}

func requiredSecret(name string) (string, error) {
	value := optionalSecret(name)
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return strings.TrimSpace(value), nil
}

func optionalSecret(name string) string {
	if value, ok := secretFromFile(name); ok {
		return value
	}
	return strings.TrimSpace(os.Getenv(name))
}

// secretFromFile returns the secret in the file NAME_FILE points at, which
// wins over NAME itself; ok is false when there is no such file.
func secretFromFile(name string) (value string, ok bool) {
	file := strings.TrimSpace(os.Getenv(name + "_FILE"))
	if file == "" {
		return "", false
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(body)), true
}

// ensureGeneratedBackupKey creates the backup key at BACKUP_ENCRYPTION_KEY_FILE
// on first start. A problem is logged and leaves backups off (the Backup page
// says so); a lost key is never silently replaced.
func ensureGeneratedBackupKey(store *postgres.Store) {
	path := strings.TrimSpace(os.Getenv(backups.KeyFileReference))
	if path == "" {
		return
	}
	_, created, err := backups.EnsureKeyFile(path, func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return store.BackupsExist(ctx)
	})
	switch {
	case err != nil:
		slog.Error("backups are off: the backup key file could not be used", "file", path, "error", err)
	case created:
		slog.Warn("created a new backup key; copy it somewhere safe, backups cannot be restored without it", "file", path)
	}
}

// secretKeyFileInUse is the file the key for saved logins and personal
// addresses is read from, or "" when that key is set as a variable. The Backup
// page names it: a restored database cannot open them without this key.
func secretKeyFileInUse() string {
	if key, ok := secretFromFile(integrationsecrets.KeyReference); ok && key != "" {
		return strings.TrimSpace(os.Getenv(integrationsecrets.KeyFileReference))
	}
	return ""
}

// ensureGeneratedSecretKey returns the key from SECRET_ENCRYPTION_KEY_FILE,
// creating it on first start. A problem with the file is logged and leaves
// website secret storage off (the Connections page says so) rather than
// stopping the server, and a lost key is never silently replaced.
func ensureGeneratedSecretKey(store *postgres.Store) string {
	path := strings.TrimSpace(os.Getenv(integrationsecrets.KeyFileReference))
	if path == "" {
		return ""
	}
	key, created, err := integrationsecrets.EnsureKeyFile(path, func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return store.SealedSecretsExist(ctx)
	})
	if err != nil {
		slog.Error("website secret storage is off", "reason", err.Error(), "key_file", path)
		return ""
	}
	if created {
		slog.Info("created the secret encryption key", "key_file", path)
	}
	return key
}

// websiteSecret returns the secret of the enabled connection of kind ("tmdb",
// "plex") saved on the website: the default one, else the first, or "" when
// there is none.
func websiteSecret(ctx context.Context, store *postgres.Store, resolveSecret func(string) (string, error), kind string) (string, error) {
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return "", err
	}
	var chosen *postgres.Integration
	for index := range integrations {
		integration := &integrations[index]
		if integration.Kind != kind || !integration.Enabled || strings.TrimSpace(integration.SecretRef) == "" {
			continue
		}
		if chosen == nil || integration.Default && !chosen.Default {
			chosen = integration
		}
	}
	if chosen == nil {
		return "", nil
	}
	return resolveSecret(chosen.SecretRef)
}

// playerTokenFrom validates the optional PLAYER_TOKEN: the narrow credential a
// playback client uses instead of the owner token.
func playerTokenFrom(value, ownerToken string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len(value) < 32 {
		return "", errors.New("PLAYER_TOKEN must contain at least 32 characters")
	}
	if value == strings.TrimSpace(ownerToken) {
		return "", errors.New("PLAYER_TOKEN must differ from OWNER_TOKEN")
	}
	return value, nil
}

// backgroundTasksEnabled permits playback-only operation without starting
// acquisition, Plex, Seerr, import-list, feed-watcher or repair workers.
func backgroundTasksEnabled(value string) bool {
	return !strings.EqualFold(strings.TrimSpace(value), "off")
}

// coreBackgroundTasksEnabled controls the core backup, notification and
// expired-state cleanup lanes. These stay on by default even when
// BACKGROUND_TASKS=off so automatic verified backups continue during
// streaming-only operation; CORE_BACKGROUND_TASKS=off turns them off too.
func coreBackgroundTasksEnabled(value string) bool {
	return !strings.EqualFold(strings.TrimSpace(value), "off")
}

func workerOwner() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "media-manager"
	}
	return fmt.Sprintf("%s-%d", hostname, os.Getpid())
}
