package postgres

import (
	"context"
	"time"
)

type DashboardCounts struct {
	Movies          int64 `json:"movies"`
	Series          int64 `json:"series"`
	ActiveWorkflows int64 `json:"active_workflows"`
	NeedsAttention  int64 `json:"needs_attention"`
	CurrentFiles    int64 `json:"current_files"`
	RecycleEntries  int64 `json:"recycle_entries"`
	PendingEvents   int64 `json:"pending_events"`
}

type DashboardSnapshot struct {
	Counts         DashboardCounts   `json:"counts"`
	RecentWorkflow []WorkflowSummary `json:"recent_workflows"`
	RecentActivity []ActivityEvent   `json:"recent_activity"`
	GeneratedAt    time.Time         `json:"generated_at"`
}

func (store *Store) Dashboard(ctx context.Context, now time.Time) (DashboardSnapshot, error) {
	result := DashboardSnapshot{GeneratedAt: now.UTC()}
	// Count covered seasons in one pass. Checking every expected episode
	// with a correlated subquery for every waiting workflow scales poorly.
	// Match seasonCoveredByEpisodesSQL: only the latest non-empty frozen
	// set counts, and each child must match the series and edition.
	err := store.Pool.QueryRow(ctx, `WITH latest AS (
		SELECT DISTINCT ON (workflow_id) workflow_id, id
		FROM pack_expectation_sets ORDER BY workflow_id, frozen_at DESC, id DESC
	), covered AS (
		SELECT parent.id
		FROM workflows parent
		JOIN latest ON latest.workflow_id=parent.id
		JOIN pack_expected_episodes expected ON expected.expectation_id=latest.id
		LEFT JOIN workflows child ON child.media_id=parent.media_id AND child.edition=parent.edition
			AND child.state='plex_confirmed'
			AND child.variant=('season:' || lpad(expected.season::text,GREATEST(2,length(expected.season::text)),'0') || ':episode:' || lpad(expected.episode::text,GREATEST(2,length(expected.episode::text)),'0'))
		WHERE parent.terminal_at IS NULL AND parent.state='waiting' AND parent.variant ~ '^season:[0-9]+$'
		GROUP BY parent.id HAVING bool_and(child.id IS NOT NULL)
	)
	SELECT
		count(*) FILTER (WHERE kind='movie' AND deleted_at IS NULL),
		count(*) FILTER (WHERE kind='series' AND deleted_at IS NULL),
		(SELECT count(*) FROM workflows WHERE terminal_at IS NULL) - (SELECT count(*) FROM covered),
		(SELECT count(*) FROM workflows WHERE terminal_at IS NULL AND (
			state IN ('needs_attention','blocked','quarantined','transport_unknown')
			OR (state='waiting' AND EXISTS(SELECT 1 FROM workflow_retry_discovery discovery WHERE discovery.workflow_id=workflows.id AND discovery.state='ready'))
		)),
		(SELECT count(*) FROM library_link_versions WHERE state='current') +
			(SELECT count(*) FROM adopted_files WHERE state='current'),
		(SELECT count(*) FROM recycle_entries WHERE state NOT IN ('restored','purged')),
		(SELECT count(*) FROM outbox_events WHERE completed_at IS NULL)
		FROM media_items`).Scan(
		&result.Counts.Movies,
		&result.Counts.Series,
		&result.Counts.ActiveWorkflows,
		&result.Counts.NeedsAttention,
		&result.Counts.CurrentFiles,
		&result.Counts.RecycleEntries,
		&result.Counts.PendingEvents,
	)
	if err != nil {
		return DashboardSnapshot{}, err
	}
	result.RecentWorkflow, err = store.ListWorkflowSummaries(ctx, 8, false)
	if err != nil {
		return DashboardSnapshot{}, err
	}
	result.RecentActivity, err = store.ListActivity(ctx, 8)
	if err != nil {
		return DashboardSnapshot{}, err
	}
	return result, nil
}
