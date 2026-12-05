-- Targeted indexes for high-volume read models, outbox timing/retention,
-- indexer reliability queries, and error-log lookups.

CREATE INDEX IF NOT EXISTS altmount_jobs_outcome_submitted_idx
    ON altmount_jobs (submitted_at)
    WHERE acquisition_outcome IS NOT NULL;

CREATE INDEX IF NOT EXISTS outbox_events_completed_at_idx
    ON outbox_events (completed_at)
    WHERE completed_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS audit_events_occurred_at_idx
    ON audit_events (occurred_at DESC);

CREATE INDEX IF NOT EXISTS workflow_transitions_occurred_at_idx
    ON workflow_transitions (occurred_at DESC);

CREATE INDEX IF NOT EXISTS release_candidates_search_run_id_idx
    ON release_candidates (search_run_id);

CREATE INDEX IF NOT EXISTS search_runs_started_at_idx
    ON search_runs (started_at DESC);

CREATE INDEX IF NOT EXISTS search_run_indexers_state_completed_idx
    ON search_run_indexers (state, completed_at DESC);
