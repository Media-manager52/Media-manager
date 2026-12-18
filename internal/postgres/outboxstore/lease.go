package outboxstore

import (
	"context"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

func (store *Outbox) CompleteOutbox(ctx context.Context, id uuid.UUID, owner string) error {
	command, err := store.Pool.Exec(ctx, `UPDATE outbox_events SET completed_at=now(),lease_owner=NULL,lease_until=NULL,last_error=NULL,active_ms=active_ms+`+outboxActiveSQL+` WHERE id=$1 AND lease_owner=$2 AND completed_at IS NULL`, id.String(), owner)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return dbcore.ErrConcurrentModification
	}
	return nil
}

func (store *Outbox) FailOutbox(ctx context.Context, id uuid.UUID, owner, detail string, retryAt time.Time) error {
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	command, err := store.Pool.Exec(ctx, `UPDATE outbox_events SET available_at=$3,lease_owner=NULL,lease_until=NULL,last_error=$4,active_ms=active_ms+`+outboxActiveSQL+` WHERE id=$1 AND lease_owner=$2 AND completed_at IS NULL`, id.String(), owner, retryAt.UTC(), detail)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return dbcore.ErrConcurrentModification
	}
	return nil
}

func (store *Outbox) DeferOutbox(ctx context.Context, id uuid.UUID, owner, detail string, retryAt time.Time) error {
	return store.deferOutbox(ctx, id, owner, detail, retryAt, false)
}

// DeferOutboxPreservingAttempts is for deferrals that need a durable retry
// ceiling. Ordinary pacing defers reset the attempt counter; an unresponsive
// file must keep counting so the reconciler can raise attention after 24 hours
// instead of retrying forever invisibly.
func (store *Outbox) DeferOutboxPreservingAttempts(ctx context.Context, id uuid.UUID, owner, detail string, retryAt time.Time) error {
	return store.deferOutbox(ctx, id, owner, detail, retryAt, true)
}

func (store *Outbox) deferOutbox(ctx context.Context, id uuid.UUID, owner, detail string, retryAt time.Time, preserveAttempts bool) error {
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	command, err := store.Pool.Exec(ctx, `UPDATE outbox_events SET available_at=$3,attempts=CASE WHEN $5 THEN attempts ELSE GREATEST(attempts-1,0) END,lease_owner=NULL,lease_until=NULL,last_error=$4,active_ms=active_ms+`+outboxActiveSQL+` WHERE id=$1 AND lease_owner=$2 AND completed_at IS NULL`, id.String(), owner, retryAt.UTC(), detail, preserveAttempts)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return dbcore.ErrConcurrentModification
	}
	return nil
}

func (store *Outbox) RenewOutboxLease(ctx context.Context, id uuid.UUID, owner string, lease time.Duration) error {
	if lease <= 0 {
		lease = time.Minute
	}
	command, err := store.Pool.Exec(ctx, `UPDATE outbox_events SET lease_until=now()+($3 * interval '1 second') WHERE id=$1 AND lease_owner=$2 AND completed_at IS NULL`, id.String(), owner, lease.Seconds())
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return dbcore.ErrConcurrentModification
	}
	return nil
}
