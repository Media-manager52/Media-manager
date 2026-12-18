package postgres

import (
	"context"
	"time"
	"uuid"
)

type SearchRunIndexerOutcome struct {
	IndexerID   uuid.UUID  `json:"indexer_id"`
	IndexerName string     `json:"indexer_name"`
	IndexerKind string     `json:"indexer_kind"`
	State       string     `json:"state"`
	Detail      string     `json:"detail,omitempty"`
	RetryAt     *time.Time `json:"retry_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

type SearchRunView struct {
	ID            uuid.UUID                 `json:"id"`
	Mode          string                    `json:"mode"`
	State         string                    `json:"state"`
	StartedAt     time.Time                 `json:"started_at"`
	CompletedAt   *time.Time                `json:"completed_at,omitempty"`
	NewCandidates int                       `json:"new_candidates"`
	Indexers      []SearchRunIndexerOutcome `json:"indexers"`
}

func (store *Store) requireWorkflow(ctx context.Context, workflowID uuid.UUID) error {
	var exists bool
	if err := store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflows WHERE id=$1)`, workflowID.String()).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

// WorkflowSearchRuns returns the newest search runs of one workflow with each
// indexer's outcome. "partial" runs had at least one deferred or failed
// indexer and are retried; only "complete" runs advance search phases.
func (store *Store) WorkflowSearchRuns(ctx context.Context, workflowID uuid.UUID, limit int) ([]SearchRunView, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	if err := store.requireWorkflow(ctx, workflowID); err != nil {
		return nil, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT r.id::text,r.mode,r.state,r.started_at,r.completed_at,(SELECT count(*) FROM release_candidates c WHERE c.search_run_id=r.id)
		FROM search_runs r WHERE r.workflow_id=$1 ORDER BY r.started_at DESC,r.id DESC LIMIT $2`, workflowID.String(), limit)
	if err != nil {
		return nil, err
	}
	result := []SearchRunView{}
	index := map[string]int{}
	ids := []string{}
	for rows.Next() {
		var item SearchRunView
		var idText string
		if err := rows.Scan(&idText, &item.Mode, &item.State, &item.StartedAt, &item.CompletedAt, &item.NewCandidates); err != nil {
			rows.Close()
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.Indexers = []SearchRunIndexerOutcome{}
		index[idText] = len(result)
		ids = append(ids, idText)
		result = append(result, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return result, err
	}
	outcomes, err := store.Pool.Query(ctx, `SELECT o.search_run_id::text,o.indexer_instance_id::text,i.name,i.kind,o.state,COALESCE(o.detail,''),o.retry_at,o.completed_at
		FROM search_run_indexers o JOIN integration_instances i ON i.id=o.indexer_instance_id WHERE o.search_run_id=ANY($1::uuid[]) ORDER BY i.name`, ids)
	if err != nil {
		return nil, err
	}
	defer outcomes.Close()
	for outcomes.Next() {
		var runID, indexerID string
		var outcome SearchRunIndexerOutcome
		if err := outcomes.Scan(&runID, &indexerID, &outcome.IndexerName, &outcome.IndexerKind, &outcome.State, &outcome.Detail, &outcome.RetryAt, &outcome.CompletedAt); err != nil {
			return nil, err
		}
		outcome.IndexerID, _ = uuid.Parse(indexerID)
		run := &result[index[runID]]
		run.Indexers = append(run.Indexers, outcome)
	}
	return result, outcomes.Err()
}
