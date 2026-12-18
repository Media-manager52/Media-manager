package outboxstore

import (
	"context"
	"encoding/json"
	"time"
	"uuid"
)

type OutboxEvent struct {
	ID                uuid.UUID
	AggregateType     string
	AggregateID       uuid.UUID
	AggregateRevision uint64
	Type              string
	Payload           json.RawMessage
	Attempts          int
	OccurredAt        time.Time
	LastError         string
}

// FailingAttempts is the attempt count from which a lifecycle event
// counts as repeatedly failing for claim order.
const FailingAttempts = 5

// Queue timing. Every claim adds the time the event was due but unclaimed to
// ready_wait_ms: since it became due, or since the previous worker's lease ran
// out when that worker never reported back. Every release (done, failed or
// deferred) adds the time the worker held the event to active_ms. An attempt
// whose worker vanished adds nothing to active_ms, so that time shows up as
// the unexplained remainder rather than as work. See OutboxTimings.
const (
	outboxReadyWaitSQL = `GREATEST(0,(extract(epoch FROM now()-GREATEST(event.available_at,COALESCE(event.lease_until,event.available_at)))*1000)::bigint)`
	outboxActiveSQL    = `GREATEST(0,(extract(epoch FROM now()-COALESCE(last_claimed_at,now()))*1000)::bigint)`
)

// OutboxLane limits which event types a worker may claim. Long, self-contained
// jobs get their own lane so they cannot hold up everything else.
type OutboxLane struct {
	Only   []string
	Except []string
}

func (store *Outbox) ClaimOutbox(ctx context.Context, owner string, limit int, lease time.Duration, preferDiscovery bool) ([]OutboxEvent, error) {
	return store.ClaimOutboxLane(ctx, owner, limit, lease, preferDiscovery, OutboxLane{})
}

// ClaimOutboxLane claims due events within a lane.
func (store *Outbox) ClaimOutboxLane(ctx context.Context, owner string, limit int, lease time.Duration, preferDiscovery bool, lane OutboxLane) ([]OutboxEvent, error) {
	if limit < 1 || limit > 100 {
		limit = 10
	}
	if lease <= 0 {
		lease = time.Minute
	}
	// Lifecycle work always precedes indexer work. Lifecycle work that has
	// already failed FailingAttempts times goes after healthy lifecycle
	// work (still before indexer work), so events that keep failing because
	// a service hangs can never hold up everything else. The worker alternates the
	// preferred indexer class after each claim, including deferred attempts,
	// so a steady search backlog cannot starve evidence-only discovery (or
	// vice versa). Selection still respects due times, leases and row locks.
	rows, err := store.Pool.Query(ctx, `WITH picked AS (
  SELECT id FROM outbox_events
  WHERE completed_at IS NULL AND available_at <= now() AND (lease_until IS NULL OR lease_until < now())
    AND ($5::text[] IS NULL OR event_type = ANY($5)) AND ($6::text[] IS NULL OR NOT event_type = ANY($6))
  ORDER BY CASE event_type
    WHEN 'workflow.discovery_rescan_requested' THEN CASE WHEN $4 THEN 2 ELSE 3 END
    WHEN 'workflow.search_requested' THEN CASE WHEN $4 THEN 3 ELSE 2 END
    ELSE CASE WHEN attempts >= $7 THEN 1 ELSE 0 END END,occurred_at,id FOR UPDATE SKIP LOCKED LIMIT $1
)
UPDATE outbox_events AS event
SET lease_owner=$2,lease_until=now()+($3 * interval '1 second'),attempts=attempts+1,
  first_ready_at=COALESCE(event.first_ready_at,event.available_at),first_claimed_at=COALESCE(event.first_claimed_at,now()),last_claimed_at=now(),
  claim_count=event.claim_count+1,ready_wait_ms=event.ready_wait_ms+`+outboxReadyWaitSQL+`
FROM picked WHERE event.id=picked.id
RETURNING event.id::text,event.aggregate_type,event.aggregate_id::text,event.aggregate_revision,event.event_type,event.payload,event.attempts,event.occurred_at,COALESCE(event.last_error,'')`, limit, owner, lease.Seconds(), preferDiscovery, lane.Only, lane.Except, FailingAttempts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []OutboxEvent
	for rows.Next() {
		var event OutboxEvent
		var idText, aggregateText string
		var revision int64
		var payload []byte
		if err := rows.Scan(&idText, &event.AggregateType, &aggregateText, &revision, &event.Type, &payload, &event.Attempts, &event.OccurredAt, &event.LastError); err != nil {
			return nil, err
		}
		event.ID, err = uuid.Parse(idText)
		if err != nil {
			return nil, err
		}
		event.AggregateID, err = uuid.Parse(aggregateText)
		if err != nil {
			return nil, err
		}
		event.AggregateRevision = uint64(revision)
		event.Payload = append(json.RawMessage(nil), payload...)
		events = append(events, event)
	}
	return events, rows.Err()
}
