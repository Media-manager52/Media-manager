package postgres

import (
	"context"
	"errors"
	"time"

	"uuid"

	"github.com/jackc/pgx/v5"
)

type OutboxHealth struct {
	Pending     int64      `json:"pending"`
	Due         int64      `json:"due"`
	Retrying    int64      `json:"retrying"`
	OldestDueAt *time.Time `json:"oldest_due_at,omitempty"`
}

type SystemHealthSnapshot struct {
	DatabaseState     string         `json:"database_state"`
	DatabaseLatencyMS int64          `json:"database_latency_ms"`
	SchemaVersion     int64          `json:"schema_version"`
	ExpectedSchema    int64          `json:"expected_schema"`
	Outbox            OutboxHealth   `json:"outbox"`
	Components        []SourceStatus `json:"components"`
	// Mounts is filled by the HTTP layer, which probes each enabled AltMount
	// read-only root; the store itself never touches the filesystem.
	Mounts    []MountHealth `json:"mounts"`
	CheckedAt time.Time     `json:"checked_at"`
}

// MountHealth is the live state of one AltMount read-only output mount.
type MountHealth struct {
	IntegrationID uuid.UUID `json:"integration_id"`
	Name          string    `json:"name"`
	Path          string    `json:"path"`
	State         string    `json:"state"` // available or unavailable
	Detail        string    `json:"detail,omitempty"`
}

func (store *Store) SystemHealth(ctx context.Context, now time.Time) (SystemHealthSnapshot, error) {
	started := time.Now()
	if err := store.Ready(ctx); err != nil {
		return SystemHealthSnapshot{}, err
	}
	version, err := SchemaVersion(ctx, store.Pool)
	if err != nil {
		return SystemHealthSnapshot{}, err
	}
	result := SystemHealthSnapshot{
		DatabaseState:     "ready",
		DatabaseLatencyMS: time.Since(started).Milliseconds(),
		SchemaVersion:     version,
		ExpectedSchema:    CurrentSchemaVersion,
		CheckedAt:         now.UTC(),
	}
	err = store.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE available_at<=now()),count(*) FILTER (WHERE attempts>0 AND (lease_until IS NULL OR lease_until<now())),min(available_at) FILTER (WHERE available_at<=now())
		FROM outbox_events WHERE completed_at IS NULL`).Scan(&result.Outbox.Pending, &result.Outbox.Due, &result.Outbox.Retrying, &result.Outbox.OldestDueAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SystemHealthSnapshot{}, err
	}
	result.Components, err = store.ListSourceStatuses(ctx)
	if err != nil {
		return SystemHealthSnapshot{}, err
	}
	return result, nil
}

func (store *Store) RecordCatalogBuildRequest(ctx context.Context, profile string) error {
	_, err := store.Pool.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,detail,occurred_at) VALUES($1,'owner','catalog.build_requested','catalog',jsonb_build_object('profile',$2::text),now())`, uuid.NewV7().String(), profile)
	return err
}
