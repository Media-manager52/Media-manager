package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

var version = "development"
var commit = "unknown"

func main() {
	if err := run(); err != nil {
		slog.Error("media manager stopped", "error", err)
		os.Exit(1)
	}
}

// run runs one command: serve (the default), version, healthcheck,
// backup-decrypt, backup-worker, mcp, migrate, prune-observations or
// stream-relay.
func run() error {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "version":
		fmt.Printf("Media Manager %s (%s)\n", version, commit)
		return nil
	case "healthcheck":
		return healthcheck()
	case "backup-decrypt":
		return decryptBackup(os.Args[2:])
	case "mcp":
		return runMCP()
	case "backup-worker":
		return runBackupWorker()
	case "stream-relay":
		return runStreamRelay()
	case "serve", "migrate", "prune-observations":
	default:
		return fmt.Errorf("unknown command %q", command)
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	switch command {
	case "migrate":
		return postgres.Migrate(context.Background(), store.Pool)
	case "prune-observations":
		return pruneObservations(context.Background(), store, os.Args[2:], os.Stdout, os.Stderr)
	}
	return serve(store)
}

// openStore connects to PostgreSQL (DATABASE_URL or the libpq PG* variables)
// and applies the acquisition limits from the environment.
func openStore() (*postgres.Store, error) {
	databaseURL := optionalSecret("DATABASE_URL")
	if databaseURL == "" && optionalSecret("PGHOST") == "" {
		return nil, errors.New("DATABASE_URL or libpq PG* connection variables are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	store, err := postgres.Open(ctx, databaseURL)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	limits, err := postgres.ParseAcquisitionLimits(os.Getenv("ACQUISITION_ATTEMPTS_PER_ROUND"), os.Getenv("ACQUISITION_RETAINED_OUTPUT_LIMIT"))
	if err == nil {
		err = store.ConfigureAcquisitionLimits(limits)
	}
	if err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}
