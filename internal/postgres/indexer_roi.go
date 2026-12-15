package postgres

import (
	"context"
	"sort"
	"time"
)

// IndexerROI is the owner-facing return on investment per configured indexer
// over the last 30 days: searches made, current API limit use, uploads that
// viewers played to the end, measured Danish audio and recorded failures.
type IndexerROI struct {
	WindowDays int             `json:"window_days"`
	Indexers   []IndexerROIRow `json:"indexers"`
}

// IndexerROIAPILimit is how much of an indexer's query allowance is used right
// now. FromIndexer is true when the indexer's own stated usage counter is
// included; otherwise the Media Manager rolling budget is the source.
type IndexerROIAPILimit struct {
	Used          int   `json:"used"`
	Limit         int   `json:"limit"`
	WindowSeconds int64 `json:"window_seconds"`
	FromIndexer   bool  `json:"from_indexer"`
}

// IndexerROIRow is one indexer's 30-day return. finished_uploads_30d counts
// distinct uploads whose playback reached at least 90 % of the file, measured
// and danish_audio count measured uploads in the window, and the failure
// counts cover distinct releases recorded dead (missing articles) or blocked
// (could not start) in the durable failure history. api_limit is a current
// snapshot, not a 30-day sum. ambiguous_name is true when playback or failure
// evidence in the window was omitted because several integrations share the
// display name; per-integration searches and measurements still count.
type IndexerROIRow struct {
	IntegrationID      string             `json:"integration_id"`
	Name               string             `json:"name"`
	Kind               string             `json:"kind"`
	Enabled            bool               `json:"enabled"`
	AmbiguousName      bool               `json:"ambiguous_name"`
	Verdict            string             `json:"verdict"`
	Searches30d        int                `json:"searches_30d"`
	APILimit           IndexerROIAPILimit `json:"api_limit"`
	FinishedUploads30d int                `json:"finished_uploads_30d"`
	Measured30d        int                `json:"measured_30d"`
	DanishAudio30d     int                `json:"danish_audio_30d"`
	MissingArticles30d int                `json:"missing_articles_30d"`
	StartFailures30d   int                `json:"start_failures_30d"`
}

// IndexerROIWindowDays is the owner-facing window for the return counts.
const IndexerROIWindowDays = 30

// Plain verdict codes; web/src/i18n.ts maps them to Danish text.
const (
	IndexerROIVerdictGivesMuch   = "giver_meget"
	IndexerROIVerdictGivesLittle = "giver_lidt"
	IndexerROIVerdictOnlyQueries = "bruger_kun_forespoergsler"
	IndexerROIVerdictNoData      = "ingen_data"
)

// indexerROIGivesMuchAt is how many distinct uploads played to the end make
// an indexer "Giver meget" in a 30-day window.
const indexerROIGivesMuchAt = 3

// IndexerROI computes each indexer's recent return. It reads only; it never
// contacts an indexer or spends a query.
func (store *Store) IndexerROI(ctx context.Context, now time.Time) (IndexerROI, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	cutoff := now.Add(-IndexerROIWindowDays * 24 * time.Hour)

	budgets, err := store.StreamingBudgets(ctx, now)
	if err != nil {
		return IndexerROI{}, err
	}
	searches, err := store.indexerSearchCountsSince(ctx, cutoff)
	if err != nil {
		return IndexerROI{}, err
	}
	usage, err := store.Streaming.IndexerROIUsageStats(ctx, cutoff)
	if err != nil {
		return IndexerROI{}, err
	}

	roi := IndexerROI{WindowDays: IndexerROIWindowDays, Indexers: make([]IndexerROIRow, 0, len(budgets))}
	for _, budget := range budgets {
		u := usage[budget.ID.String()]
		row := IndexerROIRow{
			IntegrationID:      budget.ID.String(),
			Name:               budget.Name,
			Kind:               budget.Kind,
			Enabled:            budget.Enabled,
			AmbiguousName:      u.AmbiguousName,
			Searches30d:        searches[budget.ID.String()],
			APILimit:           IndexerROIAPILimit{Used: budget.Usage.QueriesUsed, Limit: budget.Budget.QueryLimit, WindowSeconds: budget.Budget.WindowSeconds},
			FinishedUploads30d: u.FinishedUploads,
			Measured30d:        u.Measured,
			DanishAudio30d:     u.DanishAudio,
			MissingArticles30d: u.MissingArticles,
			StartFailures30d:   u.StartFailures,
		}
		if budget.EffectiveBudget != nil {
			row.APILimit.Used = budget.EffectiveBudget.Queries.Used
			row.APILimit.Limit = budget.EffectiveBudget.Queries.Limit
		}
		if budget.ProviderCounters != nil && budget.ProviderCounters.Queries != nil && budget.ProviderCounters.Queries.Used != nil {
			row.APILimit.FromIndexer = true
		}
		row.Verdict = indexerROIVerdict(row)
		roi.Indexers = append(roi.Indexers, row)
	}
	sort.Slice(roi.Indexers, func(i, j int) bool {
		a, b := roi.Indexers[i], roi.Indexers[j]
		if indexerROIVerdictRank(a.Verdict) != indexerROIVerdictRank(b.Verdict) {
			return indexerROIVerdictRank(a.Verdict) < indexerROIVerdictRank(b.Verdict)
		}
		if a.FinishedUploads30d != b.FinishedUploads30d {
			return a.FinishedUploads30d > b.FinishedUploads30d
		}
		if a.DanishAudio30d != b.DanishAudio30d {
			return a.DanishAudio30d > b.DanishAudio30d
		}
		if a.Searches30d != b.Searches30d {
			return a.Searches30d > b.Searches30d
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.IntegrationID < b.IntegrationID
	})
	return roi, nil
}

// indexerROIVerdict turns the counts into one of the plain verdict codes.
func indexerROIVerdict(row IndexerROIRow) string {
	switch {
	case row.FinishedUploads30d >= indexerROIGivesMuchAt:
		return IndexerROIVerdictGivesMuch
	case row.FinishedUploads30d > 0 || row.DanishAudio30d > 0:
		return IndexerROIVerdictGivesLittle
	case row.Searches30d > 0 || row.APILimit.Used > 0 || row.Measured30d > 0 || row.MissingArticles30d > 0 || row.StartFailures30d > 0:
		return IndexerROIVerdictOnlyQueries
	default:
		return IndexerROIVerdictNoData
	}
}

func indexerROIVerdictRank(verdict string) int {
	switch verdict {
	case IndexerROIVerdictGivesMuch:
		return 0
	case IndexerROIVerdictGivesLittle:
		return 1
	case IndexerROIVerdictOnlyQueries:
		return 2
	default:
		return 3
	}
}

// indexerSearchCountsSince counts the searches each indexer ran since the
// cutoff. Planned entries and deferred entries that waited for quota were not
// sent and are not searches made.
func (store *Store) indexerSearchCountsSince(ctx context.Context, since time.Time) (map[string]int, error) {
	rows, err := store.Pool.Query(ctx, `
		SELECT outcome.indexer_instance_id::text, count(*)
		FROM search_run_indexers outcome
		JOIN search_runs run ON run.id = outcome.search_run_id
		WHERE run.started_at >= $1 AND outcome.state IN ('succeeded', 'failed')
		GROUP BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var id string
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		counts[id] = count
	}
	return counts, rows.Err()
}
