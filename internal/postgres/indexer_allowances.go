package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres/commissioningstore"
	"uuid"
)

// StreamingGrabAllowances is the current read-only grab decision for viewer
// sources, without the historical statistics of the owner indexer dashboard.
func (store *Store) StreamingGrabAllowances(ctx context.Context, now time.Time) (map[string]IndexerAllowance, error) {
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return nil, err
	}
	result := map[string]IndexerAllowance{}
	var active []*IndexerUsage
	var names []string
	for _, integration := range integrations {
		if integration.Kind != "newznab" && integration.Kind != "oldboys" {
			continue
		}
		result[integration.Name] = IndexerAllowance{Blocked: true}
		var cfg struct {
			MinimumIntervalMS int64 `json:"minimum_interval_ms"`
			QueryLimit        int   `json:"query_limit"`
			GrabLimit         int   `json:"grab_limit"`
			WindowSeconds     int64 `json:"budget_window_seconds"`
			ModeVerified      bool  `json:"mode_verified"`
		}
		if !integration.Enabled || json.Unmarshal(integration.Config, &cfg) != nil || integration.Kind == "newznab" && !cfg.ModeVerified {
			continue
		}
		budget := indexers.IndexerBudget(integration.Kind, cfg.MinimumIntervalMS, cfg.QueryLimit, cfg.GrabLimit, cfg.WindowSeconds)
		active = append(active, &IndexerUsage{ID: integration.ID, Budget: IndexerBudgetView{QueryLimit: budget.QueryLimit, GrabLimit: budget.GrabLimit, WindowSeconds: int64(budget.LimitWindow / time.Second)}})
		names = append(names, integration.Name)
	}
	if err := store.populateIndexerAllowancesBatch(ctx, active, []string{"grab"}, now); err != nil {
		return nil, err
	}
	for i, item := range active {
		result[names[i]] = item.EffectiveBudget.Grabs
	}
	return result, nil
}

// StreamingBudgets returns every indexer's current rolling-window query and
// grab allowances without loading 24h/30d owner dashboard statistics.
func (store *Store) StreamingBudgets(ctx context.Context, now time.Time) ([]IndexerUsage, error) {
	rows, err := store.Pool.Query(ctx, `SELECT i.id::text,i.name,i.kind,i.enabled,i.config
		FROM integration_instances i
		WHERE i.kind IN ('newznab','oldboys') ORDER BY i.enabled DESC,i.name,i.id`)
	if err != nil {
		return nil, err
	}
	result := []IndexerUsage{}
	for rows.Next() {
		var item IndexerUsage
		var idText string
		var config []byte
		if err := rows.Scan(&idText, &item.Name, &item.Kind, &item.Enabled, &config); err != nil {
			rows.Close()
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		var configured struct {
			MinimumIntervalMS int64 `json:"minimum_interval_ms"`
			QueryLimit        int   `json:"query_limit"`
			GrabLimit         int   `json:"grab_limit"`
			WindowSeconds     int64 `json:"budget_window_seconds"`
		}
		_ = json.Unmarshal(config, &configured)
		budget := indexers.IndexerBudget(item.Kind, configured.MinimumIntervalMS, configured.QueryLimit, configured.GrabLimit, configured.WindowSeconds)
		item.Budget = IndexerBudgetView{
			QueryLimit:           budget.QueryLimit,
			GrabLimit:            budget.GrabLimit,
			BackgroundQueryLimit: indexers.BackgroundQueryLimit(budget.QueryLimit),
			WindowSeconds:        int64(budget.LimitWindow / time.Second),
			MinimumIntervalMS:    budget.MinimumInterval.Milliseconds(),
		}
		result = append(result, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ptrs := make([]*IndexerUsage, len(result))
	for i := range result {
		ptrs[i] = &result[i]
	}
	if err := store.populateIndexerAllowancesBatch(ctx, ptrs, []string{"query", "grab"}, now); err != nil {
		return nil, err
	}
	return result, nil
}

// IndexerAllowance is the same decision a reservation would make, without
// reserving anything. Configured budgets and local counts remain separate.
type IndexerAllowance struct {
	Limit     int        `json:"limit"`
	Used      int        `json:"used"`
	Remaining int        `json:"remaining"`
	Blocked   bool       `json:"blocked"`
	RetryAt   *time.Time `json:"retry_at,omitempty"`
}

type IndexerAllowances struct {
	Queries           IndexerAllowance `json:"queries"`
	Grabs             IndexerAllowance `json:"grabs"`
	BackgroundQueries IndexerAllowance `json:"background_queries"`
}

type IndexerProviderCounter struct {
	Maximum           int        `json:"maximum"`
	Used              *int       `json:"used,omitempty"`
	CountMaximum      *int       `json:"count_maximum,omitempty"`
	ObservedAt        *time.Time `json:"observed_at,omitempty"`
	MaximumObservedAt time.Time  `json:"maximum_observed_at"`
}

type IndexerProviderCounters struct {
	Queries *IndexerProviderCounter `json:"queries,omitempty"`
	Grabs   *IndexerProviderCounter `json:"grabs,omitempty"`
}

type reservationCountKey struct {
	indexerID string
	family    string
}

type reservationCount struct {
	own    int
	since  int
	oldest *time.Time
}

func (store *Store) populateIndexerAllowancesBatch(ctx context.Context, items []*IndexerUsage, families []string, now time.Time) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID.String()
	}
	statedByID := map[string]indexers.ProviderLimits{}
	if !commissioningstore.IgnoreProviderLimits.Load() {
		var err error
		statedByID, err = store.LoadAllProviderLimits(ctx, ids)
		if err != nil {
			return err
		}
	}
	n := len(items) * len(families)
	specIDs := make([]string, 0, n)
	specFamilies := make([]string, 0, n)
	specWindowSince := make([]time.Time, 0, n)
	specProviderSince := make([]time.Time, 0, n)
	for i, item := range items {
		stated := statedByID[ids[i]]
		window := time.Duration(item.Budget.WindowSeconds) * time.Second
		windowSince := now.Add(-window)
		for _, family := range families {
			specIDs = append(specIDs, ids[i])
			specFamilies = append(specFamilies, family)
			specWindowSince = append(specWindowSince, windowSince)
			specProviderSince = append(specProviderSince, indexers.ProviderReservationsSince(stated, family))
		}
	}
	counts := make(map[reservationCountKey]reservationCount, n)
	rows, err := store.Pool.Query(ctx, `WITH specs AS (
		SELECT * FROM unnest($1::uuid[], $2::text[], $3::timestamptz[], $4::timestamptz[])
			AS s(indexer_instance_id, request_family, window_since, provider_since)
	)
	SELECT s.indexer_instance_id::text, s.request_family,
		count(r.indexer_instance_id),
		count(r.indexer_instance_id) FILTER (WHERE r.reserved_at > s.provider_since),
		min(r.reserved_at)
	FROM specs s
	LEFT JOIN indexer_request_reservations r
		ON r.indexer_instance_id = s.indexer_instance_id
		AND r.request_family = s.request_family
		AND r.reserved_at > s.window_since
	GROUP BY s.indexer_instance_id, s.request_family`,
		specIDs, specFamilies, specWindowSince, specProviderSince)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, family string
		var c reservationCount
		if err := rows.Scan(&id, &family, &c.own, &c.since, &c.oldest); err != nil {
			return err
		}
		counts[reservationCountKey{indexerID: id, family: family}] = c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i, item := range items {
		stated := statedByID[ids[i]]
		window := time.Duration(item.Budget.WindowSeconds) * time.Second
		item.EffectiveBudget = &IndexerAllowances{}
		for _, family := range families {
			c := counts[reservationCountKey{indexerID: ids[i], family: family}]
			if c.oldest != nil && (item.Usage.OldestReservationAt == nil || c.oldest.Before(*item.Usage.OldestReservationAt)) {
				item.Usage.OldestReservationAt = c.oldest
			}
			ownLimit := item.Budget.QueryLimit
			if family == "grab" {
				ownLimit = item.Budget.GrabLimit
			}
			allowance := indexerAllowance(stated, family, ownLimit, c.own, c.since, window, c.oldest, now)
			if family == "grab" {
				item.Usage.GrabsUsed, item.Usage.GrabsRemaining = c.own, allowance.Remaining
				item.EffectiveBudget.Grabs = allowance
			} else {
				item.Usage.QueriesUsed, item.Usage.QueriesRemaining = c.own, allowance.Remaining
				item.EffectiveBudget.Queries = allowance
				background := indexerAllowance(stated, family, item.Budget.BackgroundQueryLimit, c.own, c.since, window, c.oldest, now)
				item.EffectiveBudget.BackgroundQueries = background
				item.Usage.BackgroundQueriesRemaining = background.Remaining
			}
		}
		applyProviderCounters(item, stated)
	}
	return nil
}

func applyProviderCounters(item *IndexerUsage, stated indexers.ProviderLimits) {
	counters := &IndexerProviderCounters{}
	for _, field := range []struct {
		family string
		target **IndexerProviderCounter
	}{{"query", &counters.Queries}, {"grab", &counters.Grabs}} {
		used, maximum, ok := stated.Family(field.family)
		if !ok {
			continue
		}
		view := &IndexerProviderCounter{Maximum: maximum, MaximumObservedAt: stated.MaximumObservedAt(field.family)}
		if used >= 0 {
			at := stated.CounterObservedAt(field.family)
			view.Used, view.ObservedAt = &used, &at
			paired := stated.QueryCounterMax
			if field.family == "grab" {
				paired = stated.GrabCounterMax
			}
			if paired <= 0 {
				paired = maximum
			}
			view.CountMaximum = &paired
		}
		*field.target = view
	}
	if counters.Queries != nil || counters.Grabs != nil {
		item.ProviderCounters = counters
	}
}

func indexerAllowance(stated indexers.ProviderLimits, family string, ownLimit, own, since int, window time.Duration, oldest *time.Time, now time.Time) IndexerAllowance {
	limit, used, retry := indexers.ProviderLimitDecision(stated, family, ownLimit, own, since, window, now)
	result := IndexerAllowance{Limit: limit, Used: used, Remaining: max(limit-used, 0), Blocked: used >= limit || !retry.IsZero()}
	if result.Blocked {
		result.Remaining = 0
		if retry.IsZero() {
			retry = now.Add(window)
			if oldest != nil {
				retry = oldest.Add(window)
			}
		}
		result.RetryAt = &retry
	}
	return result
}
