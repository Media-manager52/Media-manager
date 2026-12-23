package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/postgres"
)

// backupSettings is where encrypted backups go and whether they can be made.
type backupSettings struct {
	Directory     string
	Configured    bool   // a backup key is available
	KeyFile       string // the file the key is read from, when it is one
	SecretKeyFile string // the file the key for saved logins is read from, when it is one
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
	if key, ok := secretFromFile(backups.KeyReference); ok && key != "" {
		// The Backup page must name the key that opens the backups. The file
		// keeps winning over a key set later: earlier backups need it.
		settings.KeyFile = strings.TrimSpace(os.Getenv(backups.KeyFileReference))
		if own := strings.TrimSpace(os.Getenv(backups.KeyReference)); own != "" && own != key {
			slog.Warn("backups are encrypted with the key in the key file, not with "+backups.KeyReference+"; remove one of them", "key_file", settings.KeyFile)
		}
	}
	settings.SecretKeyFile = secretKeyFileInUse()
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

// backupBeforeUpgrade takes a restore-verified copy of the database before
// AUTO_MIGRATE moves it to a newer schema, when BACKUP_BEFORE_MIGRATE=true
// (set by the Cosmos app and by compose.yaml). Migrations only go forward,
// so without this copy a bad update could not be undone. A new database (no
// schema yet) or one that is already current needs no copy. When the copy
// fails, the server stops before touching the database: an update must never
// change the data without a way back.
func backupBeforeUpgrade(store *postgres.Store) error {
	if !strings.EqualFold(os.Getenv("BACKUP_BEFORE_MIGRATE"), "true") {
		return nil
	}
	ctx := context.Background()
	var migrated bool
	if err := store.Pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&migrated); err != nil {
		return fmt.Errorf("read the database schema before upgrading: %w", err)
	}
	if !migrated {
		return nil
	}
	from, err := postgres.SchemaVersion(ctx, store.Pool)
	if err != nil {
		return fmt.Errorf("read the database schema before upgrading: %w", err)
	}
	if from == 0 || from >= postgres.CurrentSchemaVersion {
		return nil
	}
	settings, err := loadBackupSettings(store)
	if err != nil {
		return err
	}
	if !settings.Configured {
		slog.Warn("no backup key is set, so the database is upgraded without a copy first", "from_schema", from, "to_schema", postgres.CurrentSchemaVersion)
		return nil
	}
	slog.Info("backing up the database before upgrading it", "from_schema", from, "to_schema", postgres.CurrentSchemaVersion)
	service := &backups.Service{Store: store, Directory: settings.Directory, ResolveSecret: requiredSecret}
	name, err := service.BeforeUpgrade(ctx, from, time.Now())
	if err != nil {
		return fmt.Errorf("the backup before upgrading the database from schema %d to %d failed, so the database was not changed (free disk space, or set BACKUP_BEFORE_MIGRATE=false to upgrade without a copy): %w", from, postgres.CurrentSchemaVersion, err)
	}
	slog.Info("backed up the database before upgrading it", "file", name, "directory", settings.Directory)
	return nil
}
