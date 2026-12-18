package postgres

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/indexers"
)

// Read models an operator (or agent) previously had to reconstruct with SQL:
// indexer budgets and usage, the background queue, and per-workflow search
// history and candidate decisions. All are read-only.

type IndexerBudgetView struct {
	QueryLimit           int   `json:"query_limit"`
	GrabLimit            int   `json:"grab_limit"`
	BackgroundQueryLimit int   `json:"background_query_limit"`
	WindowSeconds        int64 `json:"window_seconds"`
	MinimumIntervalMS    int64 `json:"minimum_interval_ms"`
	// PageLimit is the number of results one search request asks for.
	PageLimit int    `json:"page_limit"`
	Source    string `json:"source,omitempty"`
}

type IndexerUsageWindow struct {
	QueriesUsed                int        `json:"queries_used"`
	GrabsUsed                  int        `json:"grabs_used"`
	QueriesRemaining           int        `json:"queries_remaining"`
	GrabsRemaining             int        `json:"grabs_remaining"`
	BackgroundQueriesRemaining int        `json:"background_queries_remaining"`
	OldestReservationAt        *time.Time `json:"oldest_reservation_at,omitempty"`
}

type IndexerPacingView struct {
	NextAllowedAt       *time.Time `json:"next_allowed_at,omitempty"`
	CooldownUntil       *time.Time `json:"cooldown_until,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastOutcome         string     `json:"last_outcome,omitempty"`
	LastOutcomeAt       *time.Time `json:"last_outcome_at,omitempty"`
}

type IndexerOutcomeCount struct {
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count"`
}

type IndexerUsage struct {
	ID                uuid.UUID             `json:"id"`
	Name              string                `json:"name"`
	Kind              string                `json:"kind"`
	Enabled           bool                  `json:"enabled"`
	Commissioned      bool                  `json:"commissioned"`
	Budget            IndexerBudgetView     `json:"budget"`
	Usage             IndexerUsageWindow    `json:"usage"`
	Pacing            IndexerPacingView     `json:"pacing"`
	SearchOutcomes24h []IndexerOutcomeCount `json:"search_outcomes_24h"`
	Downloads30d      IndexerDownloads      `json:"downloads_30d"`
	// NewUploads is the newest-uploads reader's state; absent until the
	// indexer's list has been read once.
	NewUploads       *IndexerFeedSummary      `json:"new_uploads,omitempty"`
	EffectiveBudget  *IndexerAllowances       `json:"effective_budget,omitempty"`
	ProviderCounters *IndexerProviderCounters `json:"provider_counters,omitempty"`
}

// IndexerDownloads counts the downloads of an indexer's releases that were
// sent to AltMount in the last 30 days and have a final outcome. Verified
// means the downloaded file passed every check; the rest were rejected or
// failed.
type IndexerDownloads struct {
	Finished int `json:"finished"`
	Verified int `json:"verified"`
}

// IndexerUsages reports every Newznab and native indexer with the effective
// budget the scheduler enforces, what the rolling window has used, pacing
// state and the last 24 hours of per-search outcomes.
func (store *Store) IndexerUsages(ctx context.Context, now time.Time) ([]IndexerUsage, error) {
	rows, err := store.Pool.Query(ctx, `SELECT i.id::text,i.name,i.kind,i.enabled,COALESCE(i.config->'mode_verified'='true'::jsonb,false),i.config,
		s.next_allowed_at,s.cooldown_until,COALESCE(s.consecutive_failure,0),COALESCE(s.last_outcome,''),s.last_outcome_at
		FROM integration_instances i LEFT JOIN indexer_budget_state s ON s.indexer_instance_id=i.id
		WHERE i.kind IN ('newznab','oldboys') ORDER BY i.enabled DESC,i.name,i.id`)
	if err != nil {
		return nil, err
	}
	result := []IndexerUsage{}
	for rows.Next() {
		var item IndexerUsage
		var idText string
		var config []byte
		if err := rows.Scan(&idText, &item.Name, &item.Kind, &item.Enabled, &item.Commissioned, &config, &item.Pacing.NextAllowedAt, &item.Pacing.CooldownUntil, &item.Pacing.ConsecutiveFailures, &item.Pacing.LastOutcome, &item.Pacing.LastOutcomeAt); err != nil {
			rows.Close()
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		var configured struct {
			MinimumIntervalMS int64  `json:"minimum_interval_ms"`
			QueryLimit        int    `json:"query_limit"`
			GrabLimit         int    `json:"grab_limit"`
			WindowSeconds     int64  `json:"budget_window_seconds"`
			Source            string `json:"budget_source"`
			PageLimit         int    `json:"page_limit"`
			MaximumLimit      int    `json:"maximum_limit"`
		}
		_ = json.Unmarshal(config, &configured)
		// The same constructor search and retrieval use, so defaults match.
		budget := indexers.IndexerBudget(item.Kind, configured.MinimumIntervalMS, configured.QueryLimit, configured.GrabLimit, configured.WindowSeconds)
		item.Budget = IndexerBudgetView{QueryLimit: budget.QueryLimit, GrabLimit: budget.GrabLimit, BackgroundQueryLimit: indexers.BackgroundQueryLimit(budget.QueryLimit), WindowSeconds: int64(budget.LimitWindow / time.Second), MinimumIntervalMS: budget.MinimumInterval.Milliseconds(), Source: configured.Source}
		if item.Kind == "newznab" {
			item.Budget.PageLimit = indexers.SearchPageLimit(configured.PageLimit, configured.MaximumLimit)
		}
		result = append(result, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	byID := map[string]*IndexerUsage{}
	ptrs := make([]*IndexerUsage, len(result))
	for index := range result {
		item := &result[index]
		byID[item.ID.String()] = item
		ptrs[index] = item
		item.SearchOutcomes24h = []IndexerOutcomeCount{}
	}
	if err := store.populateIndexerAllowancesBatch(ctx, ptrs, []string{"query", "grab"}, now); err != nil {
		return nil, err
	}
	outcomes, err := store.Pool.Query(ctx, `SELECT o.indexer_instance_id::text,o.state,COALESCE(o.detail,''),count(*) FROM search_run_indexers o JOIN search_runs r ON r.id=o.search_run_id
		WHERE r.started_at>$1 GROUP BY 1,2,3 ORDER BY 1,4 DESC`, now.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer outcomes.Close()
	for outcomes.Next() {
		var id string
		var count IndexerOutcomeCount
		if err := outcomes.Scan(&id, &count.State, &count.Detail, &count.Count); err != nil {
			return nil, err
		}
		if item := byID[id]; item != nil {
			item.SearchOutcomes24h = append(item.SearchOutcomes24h, count)
		}
	}
	if err := outcomes.Err(); err != nil {
		return nil, err
	}
	outcomes.Close()
	downloads, err := store.Pool.Query(ctx, `SELECT candidate.indexer_instance_id::text,count(*),count(*) FILTER (WHERE job.acquisition_outcome='output_verified')
		FROM altmount_jobs job JOIN release_candidates candidate ON candidate.id=job.candidate_id
		WHERE job.submitted_at>$1 AND job.acquisition_outcome IS NOT NULL GROUP BY 1`, now.Add(-30*24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer downloads.Close()
	for downloads.Next() {
		var id string
		var count IndexerDownloads
		if err := downloads.Scan(&id, &count.Finished, &count.Verified); err != nil {
			return nil, err
		}
		if item := byID[id]; item != nil {
			item.Downloads30d = count
		}
	}
	if err := downloads.Err(); err != nil {
		return nil, err
	}
	downloads.Close()
	feeds, err := store.IndexerFeedSummaries(ctx, now)
	if err != nil {
		return nil, err
	}
	for id, feed := range feeds {
		if item := byID[id.String()]; item != nil {
			item.NewUploads = &feed
		}
	}
	return result, nil
}
