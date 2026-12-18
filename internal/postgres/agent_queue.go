package postgres

import (
	"context"
	"time"
)

type QueueEventCounts struct {
	LegacyPending   int64      `json:"legacy_pending"`
	EventType       string     `json:"event_type"`
	Due             int64      `json:"due"`
	Scheduled       int64      `json:"scheduled"`
	Leased          int64      `json:"leased"`
	Retrying        int64      `json:"retrying"`
	OldestDueAt     *time.Time `json:"oldest_due_at,omitempty"`
	NextScheduledAt *time.Time `json:"next_scheduled_at,omitempty"`
}

type QueueSnapshot struct {
	TimingStartedAt   time.Time          `json:"timing_started_at"`
	LegacyPending     int64              `json:"legacy_pending"`
	Due               int64              `json:"due"`
	Scheduled         int64              `json:"scheduled"`
	Leased            int64              `json:"leased"`
	Retrying          int64              `json:"retrying"`
	CompletedLast10m  int64              `json:"completed_last_10m"`
	CompletedLastHour int64              `json:"completed_last_hour"`
	ByType            []QueueEventCounts `json:"by_type"`
	// TimingsLast24h says how the events finished in the last 24 hours spent
	// their time: scheduled wait, waiting in the queue, work and retries.
	TimingsLast24h []OutboxTiming `json:"timings_last_24h"`
	CheckedAt      time.Time      `json:"checked_at"`
}

// QueueSnapshot describes the durable background queue. The worker handles
// one event at a time: other types before searches, searches before
// discovery rescans, then oldest first.
func (store *Store) QueueSnapshot(ctx context.Context, now time.Time) (QueueSnapshot, error) {
	snapshot := QueueSnapshot{ByType: []QueueEventCounts{}, CheckedAt: now.UTC()}
	if err := store.Pool.QueryRow(ctx, `SELECT applied_at FROM schema_migrations WHERE version=71`).Scan(&snapshot.TimingStartedAt); err != nil {
		return QueueSnapshot{}, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT event_type,
		count(*) FILTER (WHERE available_at<=$1 AND (lease_until IS NULL OR lease_until<$1)),
		count(*) FILTER (WHERE available_at>$1),
		count(*) FILTER (WHERE lease_until>=$1),
		count(*) FILTER (WHERE attempts>0 AND (lease_until IS NULL OR lease_until<$1)),
		min(available_at) FILTER (WHERE available_at<=$1 AND (lease_until IS NULL OR lease_until<$1)),
		min(available_at) FILTER (WHERE available_at>$1),
 count(*) FILTER (WHERE occurred_at<$2)
		FROM outbox_events WHERE completed_at IS NULL GROUP BY 1 ORDER BY 2 DESC,1`, now.UTC(), snapshot.TimingStartedAt)
	if err != nil {
		return QueueSnapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item QueueEventCounts
		if err := rows.Scan(&item.EventType, &item.Due, &item.Scheduled, &item.Leased, &item.Retrying, &item.OldestDueAt, &item.NextScheduledAt, &item.LegacyPending); err != nil {
			return QueueSnapshot{}, err
		}
		snapshot.Due += item.Due
		snapshot.Scheduled += item.Scheduled
		snapshot.Leased += item.Leased
		snapshot.Retrying += item.Retrying
		snapshot.LegacyPending += item.LegacyPending
		snapshot.ByType = append(snapshot.ByType, item)
	}
	if err := rows.Err(); err != nil {
		return QueueSnapshot{}, err
	}
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE completed_at>$1),count(*) FROM outbox_events WHERE completed_at>$2`, now.Add(-10*time.Minute), now.Add(-time.Hour)).Scan(&snapshot.CompletedLast10m, &snapshot.CompletedLastHour); err != nil {
		return QueueSnapshot{}, err
	}
	snapshot.TimingsLast24h, err = store.OutboxTimings(ctx, now.Add(-24*time.Hour))
	return snapshot, err
}
