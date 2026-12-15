package streamingstore

import (
	"context"
	"time"
)

// OwnerDigestReport is one problem report created in a digest window.
type OwnerDigestReport struct {
	Title     string
	Category  string
	Message   string
	Viewer    string
	Profile   string
	Kind      string
	Season    int
	Episode   int
	CreatedAt time.Time
}

// OwnerDigestAction is one automatic self-healing step recorded in a digest
// window, together with the report it belongs to.
type OwnerDigestAction struct {
	ReportTitle string
	Category    string
	Kind        string
	Status      string
	Release     string
	Detail      string
	CreatedAt   time.Time
}

// OwnerDigest returns problem reports created and automatic actions recorded
// in [since, until), oldest first.
func (store *Streaming) OwnerDigest(ctx context.Context, since, until time.Time) ([]OwnerDigestReport, []OwnerDigestAction, error) {
	reportRows, err := store.Pool.Query(ctx, `SELECT title, category, message, viewer, profile, kind, season, episode, created_at
		FROM support_tickets
		WHERE created_at >= $1 AND created_at < $2
		ORDER BY created_at, id
		LIMIT 1000`, since.UTC(), until.UTC())
	if err != nil {
		return nil, nil, err
	}
	reports := []OwnerDigestReport{}
	for reportRows.Next() {
		var item OwnerDigestReport
		if err := reportRows.Scan(&item.Title, &item.Category, &item.Message, &item.Viewer, &item.Profile, &item.Kind, &item.Season, &item.Episode, &item.CreatedAt); err != nil {
			reportRows.Close()
			return nil, nil, err
		}
		reports = append(reports, item)
	}
	if err := reportRows.Err(); err != nil {
		reportRows.Close()
		return nil, nil, err
	}
	reportRows.Close()

	actionRows, err := store.Pool.Query(ctx, `SELECT ticket.title, ticket.category,
			COALESCE(action->>'kind',''), COALESCE(action->>'status',''),
			COALESCE(action->>'release',''), COALESCE(action->>'detail',''),
			(action->>'created_at')::timestamptz
		FROM support_tickets ticket, jsonb_array_elements(ticket.actions) AS action
		WHERE COALESCE(action->>'created_at','') <> ''
			AND (action->>'created_at')::timestamptz >= $1
			AND (action->>'created_at')::timestamptz < $2
		ORDER BY 7, ticket.id
		LIMIT 1000`, since.UTC(), until.UTC())
	if err != nil {
		return nil, nil, err
	}
	actions := []OwnerDigestAction{}
	for actionRows.Next() {
		var item OwnerDigestAction
		if err := actionRows.Scan(&item.ReportTitle, &item.Category, &item.Kind, &item.Status, &item.Release, &item.Detail, &item.CreatedAt); err != nil {
			actionRows.Close()
			return nil, nil, err
		}
		actions = append(actions, item)
	}
	if err := actionRows.Err(); err != nil {
		actionRows.Close()
		return nil, nil, err
	}
	actionRows.Close()
	return reports, actions, nil
}
