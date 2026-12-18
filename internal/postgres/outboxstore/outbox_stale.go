package outboxstore

import (
	"context"
	"encoding/json"
	"time"

	"uuid"
)

// StaleOutboxType is the number of old, uncompleted events of one event type.
type StaleOutboxType struct {
	EventType string     `json:"event_type"`
	Count     int64      `json:"count"`
	OldestAt  *time.Time `json:"oldest_at,omitempty"`
	NewestAt  *time.Time `json:"newest_at,omitempty"`
}

// StaleOutboxSummary is a read-only report of queued events older than a
// cutoff. It lets the owner review the old Plex-era backlog before retiring
// anything; no state is changed by reading it.
type StaleOutboxSummary struct {
	OlderThanDays int               `json:"older_than_days"`
	Cutoff        time.Time         `json:"cutoff"`
	Total         int64             `json:"total"`
	OldestAt      *time.Time        `json:"oldest_at,omitempty"`
	NewestAt      *time.Time        `json:"newest_at,omitempty"`
	ByType        []StaleOutboxType `json:"by_type"`
}

// staleOutboxTypes are the acquisition/workflow queue events from the old
// Plex-era backlog that the owner may retire. Core events (backup,
// notification, cleanup) and other lifecycle events are deliberately excluded:
// retiring a backup request would leave its record queued and block the next
// backup, and other event types may be needed for deduplication.
const staleOutboxTypeFilter = `event_type IN ('workflow.search_requested','workflow.discovery_rescan_requested','release.retrieve_requested','altmount.reconcile_requested')`

func staleOutboxRows(ctx context.Context, store *Outbox, cutoff, now time.Time) ([]StaleOutboxType, error) {
	rows, err := store.Pool.Query(ctx, `
		SELECT event_type, count(*), min(occurred_at), max(occurred_at)
		FROM outbox_events
		WHERE completed_at IS NULL
		  AND `+staleOutboxTypeFilter+`
		  AND occurred_at < $1
		  AND (lease_until IS NULL OR lease_until < $2)
		GROUP BY event_type
		ORDER BY count(*) DESC, event_type`, cutoff.UTC(), now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []StaleOutboxType{}
	for rows.Next() {
		var item StaleOutboxType
		if err := rows.Scan(&item.EventType, &item.Count, &item.OldestAt, &item.NewestAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// StaleOutboxSummary reports queued events older than cutoff without changing
// anything. Active leases are left out so a running worker is never counted as
// stale; old events scheduled for later are still old legacy work.
func (store *Outbox) StaleOutboxSummary(ctx context.Context, cutoff, now time.Time) (StaleOutboxSummary, error) {
	rows, err := staleOutboxRows(ctx, store, cutoff, now)
	if err != nil {
		return StaleOutboxSummary{}, err
	}
	summary := StaleOutboxSummary{Cutoff: cutoff.UTC(), ByType: rows}
	for _, row := range rows {
		summary.Total += row.Count
		if row.OldestAt != nil && (summary.OldestAt == nil || row.OldestAt.Before(*summary.OldestAt)) {
			oldest := *row.OldestAt
			summary.OldestAt = &oldest
		}
		if row.NewestAt != nil && (summary.NewestAt == nil || row.NewestAt.After(*summary.NewestAt)) {
			newest := *row.NewestAt
			summary.NewestAt = &newest
		}
	}
	return summary, nil
}

// RetireStaleOutboxEvents marks old uncompleted events as completed with a
// clear reason so they leave the queue without deleting their audit rows. The
// rows stay in outbox_events (and are cleaned later by normal retention), and
// the action is recorded in audit_events.
func (store *Outbox) RetireStaleOutboxEvents(ctx context.Context, cutoff, now time.Time) (int64, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer transaction.Rollback(ctx)

	command, err := transaction.Exec(ctx, `
		UPDATE outbox_events
		SET completed_at = $2,
		    lease_owner = NULL,
		    lease_until = NULL,
		    last_error = 'retired_legacy_cleanup'
		WHERE completed_at IS NULL
		  AND `+staleOutboxTypeFilter+`
		  AND occurred_at < $1
		  AND (lease_until IS NULL OR lease_until < $2)`, cutoff.UTC(), now.UTC())
	if err != nil {
		return 0, err
	}
	retired := command.RowsAffected()
	if retired > 0 {
		detail, _ := json.Marshal(map[string]any{
			"retired": retired,
			"cutoff":  cutoff.UTC().Format(time.RFC3339Nano),
			"reason":  "stale queued events retired by owner maintenance",
		})
		if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,detail,occurred_at) VALUES($1,'owner','system.stale_outbox_retired','system',$2,$3)`,
			uuid.NewV7().String(), string(detail), now.UTC()); err != nil {
			return 0, err
		}
	}
	if err := transaction.Commit(ctx); err != nil {
		return 0, err
	}
	return retired, nil
}
