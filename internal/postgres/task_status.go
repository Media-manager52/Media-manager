package postgres

import (
	"context"
	"time"
)

type TaskStatus struct {
	EventType       string     `json:"event_type"`
	Pending         int64      `json:"pending"`
	Due             int64      `json:"due"`
	Retrying        int64      `json:"retrying"`
	Completed       int64      `json:"completed"`
	HighestAttempts int        `json:"highest_attempts"`
	OldestDueAt     *time.Time `json:"oldest_due_at,omitempty"`
	LatestAt        time.Time  `json:"latest_at"`
}

func (store *Store) ListTaskStatuses(ctx context.Context) ([]TaskStatus, error) {
	rows, err := store.Pool.Query(ctx, `SELECT event_type,
		count(*) FILTER (WHERE completed_at IS NULL),
		count(*) FILTER (WHERE completed_at IS NULL AND available_at<=now()),
		count(*) FILTER (WHERE completed_at IS NULL AND attempts>0 AND (lease_until IS NULL OR lease_until<now())),
		count(*) FILTER (WHERE completed_at IS NOT NULL),
		COALESCE(max(attempts),0),
		min(available_at) FILTER (WHERE completed_at IS NULL AND available_at<=now()),
		max(occurred_at)
		FROM outbox_events GROUP BY event_type ORDER BY event_type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []TaskStatus{}
	for rows.Next() {
		var item TaskStatus
		if err := rows.Scan(&item.EventType, &item.Pending, &item.Due, &item.Retrying, &item.Completed, &item.HighestAttempts, &item.OldestDueAt, &item.LatestAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
