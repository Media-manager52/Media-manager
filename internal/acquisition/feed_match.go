package acquisition

import (
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// feedTitles is the list of waiting titles in a form new uploads can be
// compared with quickly.
type feedTitles struct {
	index *releases.TitleIndex
	media []feedMedia
}

type feedMedia struct {
	media     catalog.MediaItem
	workflows []feedWorkflow
}

type feedWorkflow struct {
	id    uuid.UUID
	scope []releases.Rule
}

func newFeedTitles(waiting []postgres.FeedWorkflow) *feedTitles {
	titles := &feedTitles{index: releases.NewTitleIndex()}
	position := map[uuid.UUID]int{}
	for _, item := range waiting {
		scope, err := workflowScopeRules(item.Variant)
		if err != nil {
			// A variant the search itself refuses is never matched.
			continue
		}
		entry, known := position[item.Media.ID]
		if !known {
			entry = len(titles.media)
			position[item.Media.ID] = entry
			titles.media = append(titles.media, feedMedia{media: item.Media})
			year := uint16(0)
			if item.Media.Kind == catalog.KindMovie && item.Media.Year != nil {
				year = *item.Media.Year
			}
			for _, title := range item.Media.SavedTitles() {
				titles.index.Add(title, year, entry)
			}
		}
		titles.media[entry].workflows = append(titles.media[entry].workflows, feedWorkflow{id: item.WorkflowID, scope: scope})
	}
	return titles
}

// match returns the uploads that a waiting workflow's search could accept as
// far as the name and the provider's IDs can tell: the release begins with a
// saved title, no provider ID contradicts the verified identity, the identity
// is positively supported, and the season and episode fit the workflow. These
// are the search's own checks (constrainMediaMatch, workflowScopeRules), so
// the list never matches more loosely than a search would.
func (titles *feedTitles) match(uploads []releases.Observation, now time.Time) []postgres.FeedMatch {
	var matches []postgres.FeedMatch
	for _, upload := range uploads {
		candidates := titles.index.Lookup(upload.Title)
		if len(candidates) == 0 {
			continue
		}
		observation := releases.InferTitleFacts(upload, now)
		for _, entry := range candidates {
			item := titles.media[entry]
			for _, workflow := range item.workflows {
				// A movie workflow has no scope rules; every upload starts
				// eligible, as in the search.
				evaluation := releases.Evaluation{ObservationID: observation.ID, Verdict: releases.VerdictEligible}
				if len(workflow.scope) > 0 {
					var err error
					if evaluation, err = releases.Evaluate(observation, workflow.scope); err != nil {
						continue
					}
				}
				if constrainMediaMatch(observation, evaluation, item.media).Verdict != releases.VerdictEligible {
					continue
				}
				matches = append(matches, postgres.FeedMatch{WorkflowID: workflow.id, NativeGUID: upload.NativeGUID, ReleaseTitle: upload.Title})
			}
		}
	}
	return matches
}
