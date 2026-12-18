package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

// IndexerFeedState is what the reader last did for one indexer.
type IndexerFeedState struct {
	IndexerInstanceID uuid.UUID
	// Stream names the request this state belongs to when the indexer's
	// newest uploads are read as separate movie and series requests ("movie",
	// "series"); it is empty for the ordinary single request.
	Stream              string
	LastReadAt          *time.Time
	NextReadAt          *time.Time
	IntervalSeconds     int
	LastOutcome         string
	ConsecutiveFailures int
	LastItemCount       int
	LastNewCount        int
	// RecentGUIDs are the upload IDs the reader saw last, oldest first, so a
	// read after a restart goes on from where the last one stopped.
	RecentGUIDs []string
	// ReadsTotal counts successful reads; GapReadsTotal those that did not
	// reach an upload seen before, so uploads may have been missed.
	ReadsTotal       int64
	GapReadsTotal    int64
	LastReadComplete bool
}

func (store *Store) IndexerFeedStates(ctx context.Context) (map[uuid.UUID]IndexerFeedState, error) {
	rows, err := store.Pool.Query(ctx, `SELECT indexer_instance_id::text,last_read_at,next_read_at,interval_seconds,last_outcome,consecutive_failures,last_item_count,last_new_count,
		recent_guids,reads_total,gap_reads_total,last_read_complete FROM indexer_feed_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[uuid.UUID]IndexerFeedState{}
	for rows.Next() {
		var state IndexerFeedState
		var idText string
		if err := rows.Scan(&idText, &state.LastReadAt, &state.NextReadAt, &state.IntervalSeconds, &state.LastOutcome, &state.ConsecutiveFailures, &state.LastItemCount, &state.LastNewCount,
			&state.RecentGUIDs, &state.ReadsTotal, &state.GapReadsTotal, &state.LastReadComplete); err != nil {
			return nil, err
		}
		state.IndexerInstanceID, _ = uuid.Parse(idText)
		result[state.IndexerInstanceID] = state
	}
	return result, rows.Err()
}

// FeedStreamKey identifies the reader state of one stream of one indexer.
type FeedStreamKey struct {
	IndexerInstanceID uuid.UUID
	Stream            string
}

// IndexerFeedStreamStates returns the reader state of every separately read
// movie and series stream.
func (store *Store) IndexerFeedStreamStates(ctx context.Context) (map[FeedStreamKey]IndexerFeedState, error) {
	rows, err := store.Pool.Query(ctx, `SELECT indexer_instance_id::text,stream,last_read_at,next_read_at,interval_seconds,last_outcome,consecutive_failures,last_item_count,last_new_count,
		recent_guids,reads_total,gap_reads_total,last_read_complete FROM indexer_feed_stream_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[FeedStreamKey]IndexerFeedState{}
	for rows.Next() {
		var state IndexerFeedState
		var idText string
		if err := rows.Scan(&idText, &state.Stream, &state.LastReadAt, &state.NextReadAt, &state.IntervalSeconds, &state.LastOutcome, &state.ConsecutiveFailures, &state.LastItemCount, &state.LastNewCount,
			&state.RecentGUIDs, &state.ReadsTotal, &state.GapReadsTotal, &state.LastReadComplete); err != nil {
			return nil, err
		}
		state.IndexerInstanceID, _ = uuid.Parse(idText)
		result[FeedStreamKey{IndexerInstanceID: state.IndexerInstanceID, Stream: state.Stream}] = state
	}
	return result, rows.Err()
}

// FeedMatch is one new upload that passed the title, identity and scope
// checks of a waiting workflow.
type FeedMatch struct {
	WorkflowID   uuid.UUID
	NativeGUID   string
	ReleaseTitle string
}

// RecordIndexerFeedRead saves the reader's state for one indexer together
// with the matches of that read, and reports how many matches are new. An
// upload that was matched before is left as it is.
func (store *Store) RecordIndexerFeedRead(ctx context.Context, state IndexerFeedState, matches []FeedMatch, now time.Time) (int, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer transaction.Rollback(ctx)
	recent := state.RecentGUIDs
	if recent == nil {
		recent = []string{}
	}
	// A separately read movie or series stream keeps its state in its own
	// table; the ordinary single request keeps using indexer_feed_state.
	table, columns, values, conflict := "indexer_feed_state", "", "", "indexer_instance_id"
	arguments := []any{state.IndexerInstanceID.String(), state.LastReadAt, state.NextReadAt, state.IntervalSeconds, state.LastOutcome, state.ConsecutiveFailures, state.LastItemCount, state.LastNewCount, now.UTC(),
		recent, state.ReadsTotal, state.GapReadsTotal, state.LastReadComplete}
	if state.Stream != "" {
		table, columns, values, conflict = "indexer_feed_stream_state", ",stream", ",$14", "indexer_instance_id,stream"
		arguments = append(arguments, state.Stream)
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO `+table+`(indexer_instance_id,last_read_at,next_read_at,interval_seconds,last_outcome,consecutive_failures,last_item_count,last_new_count,updated_at,
			recent_guids,reads_total,gap_reads_total,last_read_complete`+columns+`)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13`+values+`)
		ON CONFLICT (`+conflict+`) DO UPDATE SET last_read_at=EXCLUDED.last_read_at,next_read_at=EXCLUDED.next_read_at,interval_seconds=EXCLUDED.interval_seconds,
			last_outcome=EXCLUDED.last_outcome,consecutive_failures=EXCLUDED.consecutive_failures,last_item_count=EXCLUDED.last_item_count,last_new_count=EXCLUDED.last_new_count,updated_at=EXCLUDED.updated_at,
			recent_guids=EXCLUDED.recent_guids,reads_total=EXCLUDED.reads_total,gap_reads_total=EXCLUDED.gap_reads_total,last_read_complete=EXCLUDED.last_read_complete`,
		arguments...); err != nil {
		return 0, err
	}
	inserted := 0
	for _, match := range matches {
		title := match.ReleaseTitle
		if len(title) > 500 {
			title = dbcore.TruncateText(title, 500)
		}
		// The workflow may have been removed since the titles were listed.
		tag, err := transaction.Exec(ctx, `INSERT INTO indexer_feed_matches(id,indexer_instance_id,native_guid,workflow_id,release_title,seen_at)
			SELECT $1,$2,$3,$4,$5,$6 WHERE EXISTS(SELECT 1 FROM workflows WHERE id=$4)
			ON CONFLICT (indexer_instance_id,native_guid,workflow_id) DO NOTHING`,
			uuid.NewV7().String(), state.IndexerInstanceID.String(), match.NativeGUID, match.WorkflowID.String(), title, now.UTC())
		if err != nil {
			return 0, err
		}
		inserted += int(tag.RowsAffected())
	}
	return inserted, transaction.Commit(ctx)
}
