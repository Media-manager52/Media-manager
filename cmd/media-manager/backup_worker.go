package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/platform"
	"github.com/media-manager/media-manager/internal/postgres"
)

// errBackupWorkerSchema stops the backup worker when the database schema is
// not the one this build knows. Its service manager then starts it again from
// the API image that is running now, which matches the database.
var errBackupWorkerSchema = errors.New("backup worker and database schema versions differ; restart it from the current Media Manager image")

// backupWorkerSchemaCheck is how often an idle backup worker checks that the
// database was not moved to a newer schema by an update.
const backupWorkerSchemaCheck = 5 * time.Minute

// runBackupWorker handles queued backups ("backup.create_requested") and
// nothing else. It is for an API started with BACKGROUND_TASKS=off, which
// still queues and lists backups but runs no queue itself. Running it from the
// same image as the API keeps it at the API's schema; after an update it exits
// (errBackupWorkerSchema) so it can be started again from the new image.
func runBackupWorker() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if _, err := backups.ParseKey(optionalSecret(backups.KeyReference)); err != nil {
		return errors.New("backup encryption key is missing or invalid")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	if err := backupWorkerSchemaMatches(ctx, store); err != nil {
		return err
	}
	directory := strings.TrimSpace(os.Getenv("BACKUP_DIRECTORY"))
	if directory == "" {
		directory = "/var/lib/media-manager/backups"
	}
	service := &backups.Service{Store: store, Directory: directory, ResolveSecret: requiredSecret}

	runCtx, stopRun := context.WithCancelCause(ctx)
	defer stopRun(nil)
	const eventType = "backup.create_requested"
	handle := func(ctx context.Context, event postgres.OutboxEvent) error {
		if err := backupWorkerSchemaMatches(ctx, store); err != nil {
			if errors.Is(err, errBackupWorkerSchema) {
				stopRun(err)
			}
			return err
		}
		return service.Handle(ctx, event)
	}
	go func() {
		ticker := time.NewTicker(backupWorkerSchemaCheck)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				if err := backupWorkerSchemaMatches(runCtx, store); errors.Is(err, errBackupWorkerSchema) {
					stopRun(err)
					return
				}
			}
		}
	}()
	worker := platform.Worker{
		Store:        store,
		Owner:        "playback-only-backup",
		Handlers:     map[string]platform.Handler{eventType: handle},
		Limits:       map[string]time.Duration{eventType: 3 * time.Hour},
		Lane:         postgres.OutboxLane{Only: []string{eventType}},
		PollInterval: 10 * time.Second,
	}
	slog.Info("Media Manager backup worker started", "version", version, "schema", postgres.CurrentSchemaVersion)
	err = worker.Run(runCtx)
	if cause := context.Cause(runCtx); errors.Is(cause, errBackupWorkerSchema) {
		return cause
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// backupWorkerSchemaMatches reports errBackupWorkerSchema when the database
// schema is not this build's; a failed read is returned as it is.
func backupWorkerSchemaMatches(ctx context.Context, store *postgres.Store) error {
	current, err := postgres.SchemaVersion(ctx, store.Pool)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current != postgres.CurrentSchemaVersion {
		return fmt.Errorf("%w (database %d, this build %d)", errBackupWorkerSchema, current, postgres.CurrentSchemaVersion)
	}
	return nil
}
