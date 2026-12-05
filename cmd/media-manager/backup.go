package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/postgres"
)

// backupSettings is where encrypted backups go and whether they can be made.
type backupSettings struct {
	Directory     string
	Configured    bool   // a backup key is available
	KeyFile       string // the generated key's file, when the key came from one
	Offsite       backups.OffsiteStore
	OffsiteKind   string
	OffsitePrefix string
}

// loadBackupSettings reads BACKUP_* settings and creates the backup key file
// on first start when no key is set (BACKUP_ENCRYPTION_KEY_FILE).
func loadBackupSettings(store *postgres.Store) (backupSettings, error) {
	settings := backupSettings{Directory: strings.TrimSpace(os.Getenv("BACKUP_DIRECTORY"))}
	if settings.Directory == "" {
		settings.Directory = "/var/lib/media-manager/backups"
	}
	if strings.TrimSpace(os.Getenv(backups.KeyReference)) == "" {
		ensureGeneratedBackupKey(store)
	}
	settings.Configured = optionalSecret(backups.KeyReference) != ""
	if settings.Configured && strings.TrimSpace(os.Getenv(backups.KeyReference)) == "" {
		settings.KeyFile = strings.TrimSpace(os.Getenv(backups.KeyFileReference))
	}
	prefix, err := backups.NormalizeOffsitePrefix(os.Getenv("BACKUP_OFFSITE_PREFIX"))
	if err != nil {
		return backupSettings{}, fmt.Errorf("off-site backup prefix: %w", err)
	}
	settings.OffsitePrefix = prefix
	allowHTTP := strings.EqualFold(os.Getenv("BACKUP_OFFSITE_ALLOW_HTTP"), "true")
	settings.Offsite, settings.OffsiteKind, err = backups.NewOffsite(backups.OffsiteConfig{
		Kind:   os.Getenv("BACKUP_OFFSITE_KIND"),
		Prefix: prefix,
		S3: backups.S3Config{
			Endpoint:  strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_ENDPOINT")),
			Region:    strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_REGION")),
			Bucket:    strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_BUCKET")),
			AccessKey: optionalSecret("BACKUP_OFFSITE_S3_ACCESS_KEY"),
			SecretKey: optionalSecret("BACKUP_OFFSITE_S3_SECRET_KEY"),
			AllowHTTP: allowHTTP,
		},
		WebDAV: backups.WebDAVConfig{
			URL:       strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_WEBDAV_URL")),
			Username:  optionalSecret("BACKUP_OFFSITE_WEBDAV_USERNAME"),
			Password:  optionalSecret("BACKUP_OFFSITE_WEBDAV_PASSWORD"),
			AllowHTTP: allowHTTP,
		},
	})
	if err != nil {
		return backupSettings{}, fmt.Errorf("off-site backup: %w", err)
	}
	return settings, nil
}
