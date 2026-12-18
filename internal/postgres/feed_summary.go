package postgres

import (
	"context"
	"time"
	"uuid"
)

// IndexerFeedSummary is the owner's view of the newest-uploads reader for one
// indexer. LastOutcome is "ok" after a read, "deferred" when the indexer's
// pacing or daily limit postponed it, else the failure code of the last
// attempt. Matches24h counts uploads that matched a waiting title.
type IndexerFeedSummary struct {
	LastReadAt  *time.Time `json:"last_read_at,omitempty"`
	NextReadAt  *time.Time `json:"next_read_at,omitempty"`
	LastOutcome string     `json:"last_outcome,omitempty"`
	Matches24h  int        `json:"matches_24h"`
	// Reads counts successful reads; GapReads those that did not reach an
	// upload seen before, so uploads may have been missed between them.
	Reads    int64 `json:"reads"`
	GapReads int64 `json:"gap_reads"`
}

func (store *Store) IndexerFeedSummaries(ctx context.Context, now time.Time) (map[uuid.UUID]IndexerFeedSummary, error) {
	// An indexer read as separate movie and series requests is shown as one
	// reader: the latest read, the earliest next read, the sums of the counts
	// and, when the streams differ, the outcome that is not "ok". Its rows
	// replace the single-request row once they are the newer ones.
	rows, err := store.Pool.Query(ctx, `WITH streams AS (
			SELECT indexer_instance_id,max(last_read_at) last_read_at,min(next_read_at) next_read_at,
				COALESCE(min(last_outcome) FILTER (WHERE last_outcome NOT IN ('ok','')),min(last_outcome)) last_outcome,
				sum(reads_total)::bigint reads_total,sum(gap_reads_total)::bigint gap_reads_total,max(updated_at) updated_at
			FROM indexer_feed_stream_state GROUP BY indexer_instance_id),
		feed AS (
			SELECT single.indexer_instance_id,single.last_read_at,single.next_read_at,single.last_outcome,single.reads_total,single.gap_reads_total FROM indexer_feed_state single
			WHERE NOT EXISTS(SELECT 1 FROM streams WHERE streams.indexer_instance_id=single.indexer_instance_id AND streams.updated_at>=single.updated_at)
			UNION ALL
			SELECT streams.indexer_instance_id,streams.last_read_at,streams.next_read_at,streams.last_outcome,streams.reads_total,streams.gap_reads_total FROM streams
			WHERE NOT EXISTS(SELECT 1 FROM indexer_feed_state single WHERE single.indexer_instance_id=streams.indexer_instance_id AND single.updated_at>streams.updated_at))
		SELECT feed.indexer_instance_id::text,feed.last_read_at,feed.next_read_at,feed.last_outcome,
		(SELECT count(*) FROM indexer_feed_matches hit WHERE hit.indexer_instance_id=feed.indexer_instance_id AND hit.seen_at>$1),
		feed.reads_total,feed.gap_reads_total
		FROM feed`, now.UTC().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[uuid.UUID]IndexerFeedSummary{}
	for rows.Next() {
		var summary IndexerFeedSummary
		var idText string
		if err := rows.Scan(&idText, &summary.LastReadAt, &summary.NextReadAt, &summary.LastOutcome, &summary.Matches24h, &summary.Reads, &summary.GapReads); err != nil {
			return nil, err
		}
		if id, parseErr := uuid.Parse(idText); parseErr == nil {
			result[id] = summary
		}
	}
	return result, rows.Err()
}
