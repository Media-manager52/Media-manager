package streamingstore

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
)

// WeeklySummaryWindow is how far back the overview's weekly summary looks.
const WeeklySummaryWindow = 7 * 24 * time.Hour

// weeklySummaryTopTitles is how many titles the summary lists.
const weeklySummaryTopTitles = 5

// WeeklySummary is what happened in the last week: playback sessions, the
// estimated watch time, the most played titles, failed sessions and the
// problem reports people sent from their own page.
type WeeklySummary struct {
	Since            time.Time
	Until            time.Time
	Plays            int
	WatchedSeconds   int64
	TopTitles        []WeeklySummaryTitle
	Failures         int
	TopFailureReason string
	TopFailureCount  int
	ProblemReports   int
	SelfHealed       int
}

// WeeklySummaryTitle is one title and how many times it was played.
type WeeklySummaryTitle struct {
	Title string
	Kind  string
	Plays int
}

type playbackSummaryRow struct {
	DurationSeconds float64
	PositionBytes   int64
	SizeBytes       int64
	Title           string
	Kind            string
}

// weeklySummarySince is the start of the seven-day window that ends at now.
func weeklySummarySince(now time.Time) time.Time {
	return now.Add(-WeeklySummaryWindow)
}

// watchedSeconds estimates one session's watch time by applying the share of
// the file the player reached to the file's duration.
func watchedSeconds(durationSeconds float64, positionBytes, sizeBytes int64) float64 {
	if durationSeconds <= 0 || positionBytes <= 0 {
		return 0
	}
	if sizeBytes <= 0 {
		return durationSeconds
	}
	if positionBytes > sizeBytes {
		positionBytes = sizeBytes
	}
	return durationSeconds * float64(positionBytes) / float64(sizeBytes)
}

// summarizePlays counts the sessions, estimates their watch time and returns
// the most played titles.
func summarizePlays(rows []playbackSummaryRow) (int, int64, []WeeklySummaryTitle) {
	byTitle := map[string]*WeeklySummaryTitle{}
	var watched float64
	for _, row := range rows {
		watched += watchedSeconds(row.DurationSeconds, row.PositionBytes, row.SizeBytes)
		title := strings.TrimSpace(row.Title)
		if title == "" {
			continue
		}
		key := title + "\x00" + row.Kind
		entry, exists := byTitle[key]
		if !exists {
			entry = &WeeklySummaryTitle{Title: title, Kind: row.Kind}
			byTitle[key] = entry
		}
		entry.Plays++
	}
	top := make([]WeeklySummaryTitle, 0, len(byTitle))
	for _, entry := range byTitle {
		top = append(top, *entry)
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Plays != top[j].Plays {
			return top[i].Plays > top[j].Plays
		}
		if top[i].Title != top[j].Title {
			return top[i].Title < top[j].Title
		}
		return top[i].Kind < top[j].Kind
	})
	if len(top) > weeklySummaryTopTitles {
		top = top[:weeklySummaryTopTitles]
	}
	return len(rows), int64(math.Round(watched)), top
}

// summarizeFailures returns the total and the most common failure reason.
func summarizeFailures(counts map[string]int) (int, string, int) {
	total, topReason, topCount := 0, "", 0
	for reason, count := range counts {
		total += count
		if count > topCount || (count == topCount && (topReason == "" || reason < topReason)) {
			topReason, topCount = reason, count
		}
	}
	return total, topReason, topCount
}

// WeeklySummary reads the last seven days of playback history, support tickets
// and their automatic actions. The window is started_at/created_at in
// [since, now).
func (store *Streaming) WeeklySummary(ctx context.Context, now time.Time) (WeeklySummary, error) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	summary := WeeklySummary{Since: weeklySummarySince(now), Until: now, TopTitles: []WeeklySummaryTitle{}}

	rows, err := store.Pool.Query(ctx, `
		SELECT duration_seconds, position_bytes, size_bytes, title, kind
		FROM streaming_playback_history
		WHERE started_at >= $1 AND started_at < $2 AND state <> 'failed' AND failure_code = ''`,
		summary.Since, summary.Until)
	if err != nil {
		return WeeklySummary{}, err
	}
	plays := []playbackSummaryRow{}
	for rows.Next() {
		var row playbackSummaryRow
		if err := rows.Scan(&row.DurationSeconds, &row.PositionBytes, &row.SizeBytes, &row.Title, &row.Kind); err != nil {
			rows.Close()
			return WeeklySummary{}, err
		}
		plays = append(plays, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return WeeklySummary{}, err
	}
	rows.Close()
	summary.Plays, summary.WatchedSeconds, summary.TopTitles = summarizePlays(plays)

	failureCounts := map[string]int{}
	failureRows, err := store.Pool.Query(ctx, `
		SELECT COALESCE(NULLIF(failure_code, ''), 'unknown'), count(*)
		FROM streaming_playback_history
		WHERE started_at >= $1 AND started_at < $2 AND (state = 'failed' OR failure_code <> '')
		GROUP BY 1`, summary.Since, summary.Until)
	if err != nil {
		return WeeklySummary{}, err
	}
	for failureRows.Next() {
		var reason string
		var count int
		if err := failureRows.Scan(&reason, &count); err != nil {
			failureRows.Close()
			return WeeklySummary{}, err
		}
		failureCounts[reason] = count
	}
	if err := failureRows.Err(); err != nil {
		failureRows.Close()
		return WeeklySummary{}, err
	}
	failureRows.Close()
	summary.Failures, summary.TopFailureReason, summary.TopFailureCount = summarizeFailures(failureCounts)

	err = store.Pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE EXISTS (
			SELECT 1 FROM jsonb_array_elements(actions) AS action WHERE action->>'status' = 'applied'))
		FROM support_tickets
		WHERE created_at >= $1 AND created_at < $2`, summary.Since, summary.Until).
		Scan(&summary.ProblemReports, &summary.SelfHealed)
	if err != nil {
		return WeeklySummary{}, err
	}
	return summary, nil
}
