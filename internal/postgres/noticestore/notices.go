package noticestore

import (
	"context"
	"time"
)

// IndexerFailure is an enabled indexer whose recent outcomes have all failed,
// with the time the current failure streak began.
type IndexerFailure struct {
	ID           string
	Name         string
	FailingSince time.Time
}

// IndexerFailures lists enabled indexers with a running failure streak.
func (store *Notices) IndexerFailures(ctx context.Context) ([]IndexerFailure, error) {
	rows, err := store.Pool.Query(ctx, `SELECT integration.id::text,integration.name,
		COALESCE(budget.failing_since,budget.last_outcome_at,budget.updated_at)
		FROM integration_instances integration
		JOIN indexer_budget_state budget ON budget.indexer_instance_id=integration.id
		WHERE integration.kind IN ('newznab','oldboys') AND integration.enabled AND budget.consecutive_failure>0
		ORDER BY integration.name,integration.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []IndexerFailure{}
	for rows.Next() {
		var item IndexerFailure
		if err := rows.Scan(&item.ID, &item.Name, &item.FailingSince); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// ClaimOwnerNoticeSend records that noticeKey is sent on the given day (the
// date is passed as a string in the owner's local day) and inserts the audit
// event that fans out to notification destinations. It returns false when
// the same notice was already sent that day.
func (store *Notices) ClaimOwnerNoticeSend(ctx context.Context, noticeKey, day string, at time.Time, action string, detail []byte, aggregateType, aggregateID string) (bool, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	command, err := transaction.Exec(ctx, `INSERT INTO owner_notice_sends(notice_key,sent_on,sent_at) VALUES($1,$2::date,$3)
		ON CONFLICT(notice_key,sent_on) DO NOTHING`, noticeKey, day, at.UTC())
	if err != nil {
		return false, err
	}
	if command.RowsAffected() == 0 {
		return false, transaction.Commit(ctx)
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES(gen_random_uuid(),'system',$1,$2,NULLIF($3,'')::uuid,$4,$5)`, action, aggregateType, aggregateID, string(detail), at.UTC()); err != nil {
		return false, err
	}
	// Keep the dedup history bounded; a notice older than 30 days is no
	// longer needed to suppress today's delivery.
	if _, err := transaction.Exec(ctx, `DELETE FROM owner_notice_sends WHERE sent_on < $1::date - 30`, day); err != nil {
		return false, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
