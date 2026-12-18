package postgres

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

// Newest-uploads watching: the store side. The reader in internal/acquisition
// compares each indexer's newest uploads with the waiting titles; this file
// lists those titles, remembers what was read and matched, and brings a
// matched title's own, already scheduled search forward. Nothing here selects
// a release. A download round is opened only where the owner's own "start
// next round" would be accepted: for a title whose round is used up and whose
// discovery holds an eligible release (openFeedRound).

// feedMatchLifetime is how long an unsettled match keeps trying to bring a
// search forward. After that the title's normal schedule has covered it.
const feedMatchLifetime = 24 * time.Hour

// feedMatchRetention is how long settled matches are kept for the owner to
// read.
const feedMatchRetention = 30 * 24 * time.Hour

// feedRoundInterval is the least time between two rounds opened for one title
// because of new uploads. With the attempts per round and the retained-output
// limit it bounds what a title that keeps failing can cost.
const feedRoundInterval = 24 * time.Hour

// feedRoundReason is the transition reason of a round opened for a new upload.
const feedRoundReason = "a new upload matched this title; a new bounded acquisition round was opened after new eligible discovery"

// rescanRoundReason is the transition reason of a round opened because the
// title's own scheduled rescan found a newly observed eligible release.
const rescanRoundReason = "the scheduled rescan found a newly observed eligible release; a new bounded acquisition round was opened"

// automaticRoundReasons are every reason the worker opens a round with. A
// title gets at most one such round per feedRoundInterval, whichever path
// opened it.
var automaticRoundReasons = []string{feedRoundReason, rescanRoundReason}

// FeedWorkflow is one waiting title the newest uploads are compared with.
// Media carries the saved titles and identities only.
type FeedWorkflow struct {
	WorkflowID uuid.UUID
	Variant    string
	Media      catalog.MediaItem
}

// ListFeedWorkflows returns every workflow that is waiting for a release:
// waiting ones, held ones and new episodes waiting for their first search
// (monitored). Each has a search of its own scheduled.
func (store *Store) ListFeedWorkflows(ctx context.Context) ([]FeedWorkflow, error) {
	rows, err := store.Pool.Query(ctx, `SELECT workflow.id::text,workflow.variant,media.id::text,media.kind,media.title,media.year,
		COALESCE(metadata.data->>'original_title',''),COALESCE(metadata.data->'aliases','[]'::jsonb),
		COALESCE((SELECT jsonb_agg(jsonb_build_object('namespace',identity.namespace,'value',identity.value,'state',identity.state,'source',identity.source) ORDER BY identity.namespace,identity.value)
			FROM external_identities identity WHERE identity.media_id=media.id),'[]'::jsonb)
		FROM workflows workflow
		JOIN media_items media ON media.id=workflow.media_id
		LEFT JOIN media_metadata metadata ON metadata.media_id=media.id
		WHERE workflow.state IN ('waiting','held','monitored') AND media.deleted_at IS NULL
		ORDER BY media.id,workflow.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []FeedWorkflow{}
	media := map[string]catalog.MediaItem{}
	for rows.Next() {
		var workflowText, mediaText, kind, title, originalTitle string
		var item FeedWorkflow
		var year *int16
		var aliases, identities []byte
		if err := rows.Scan(&workflowText, &item.Variant, &mediaText, &kind, &title, &year, &originalTitle, &aliases, &identities); err != nil {
			return nil, err
		}
		item.WorkflowID, _ = uuid.Parse(workflowText)
		known, found := media[mediaText]
		if !found {
			known = catalog.MediaItem{Kind: catalog.MediaKind(kind), Title: title, Metadata: &catalog.MediaMetadata{OriginalTitle: originalTitle}}
			known.ID, _ = uuid.Parse(mediaText)
			if year != nil && *year > 0 {
				value := uint16(*year)
				known.Year = &value
			}
			// A malformed alias or identity list leaves that list empty: the
			// title then simply matches less, never more.
			_ = json.Unmarshal(aliases, &known.Metadata.Aliases)
			_ = json.Unmarshal(identities, &known.Identities)
			media[mediaText] = known
		}
		item.Media = known
		result = append(result, item)
	}
	return result, rows.Err()
}
