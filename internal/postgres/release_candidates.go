package postgres

import (
	"context"
	"encoding/json"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

type ReleaseCandidateSummary struct {
	ID              uuid.UUID         `json:"id"`
	WorkflowID      uuid.UUID         `json:"workflow_id"`
	MediaID         uuid.UUID         `json:"media_id"`
	MediaKind       catalog.MediaKind `json:"media_kind"`
	MediaTitle      string            `json:"media_title"`
	MediaYear       *uint16           `json:"media_year,omitempty"`
	Variant         string            `json:"variant"`
	Title           string            `json:"title"`
	IndexerID       uuid.UUID         `json:"indexer_id"`
	IndexerName     string            `json:"indexer_name"`
	SizeBytes       *int64            `json:"size_bytes,omitempty"`
	PublishedAt     *time.Time        `json:"published_at,omitempty"`
	Verdict         string            `json:"verdict,omitempty"`
	Score           *int              `json:"score,omitempty"`
	Reasons         json.RawMessage   `json:"reasons"`
	NormalizedFacts json.RawMessage   `json:"normalized_facts"`
	Problems        json.RawMessage   `json:"problems"`
	Selected        bool              `json:"selected"`
	ObservedAt      time.Time         `json:"observed_at"`
	LastObservedAt  time.Time         `json:"last_observed_at"`
	// DecisionExplanation is additive presentation metadata. It describes the
	// stored decision and the currently linked observation; it never
	// re-evaluates the release or changes the persisted verdict/score.
	DecisionExplanation *releases.DecisionExplanation `json:"decision_explanation,omitempty"`
}

func (store *Store) ListReleaseCandidates(ctx context.Context, limit int) ([]ReleaseCandidateSummary, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := store.Pool.Query(ctx, `SELECT candidate.id::text,candidate.workflow_id::text,media.id::text,media.kind,media.title,media.year,workflow.variant,
		candidate.title,indexer.id::text,indexer.name,candidate.size_bytes,candidate.published_at,
		COALESCE(decision.verdict,''),decision.score,COALESCE(decision.reasons,'[]'::jsonb),observation.normalized_facts,observation.problems,
		(selection.candidate_id IS NOT NULL),observation.observed_at,candidate.last_observed_at
		FROM release_candidates candidate
		JOIN workflows workflow ON workflow.id=candidate.workflow_id
		JOIN media_items media ON media.id=workflow.media_id
		JOIN integration_instances indexer ON indexer.id=candidate.indexer_instance_id
		JOIN release_observations observation ON observation.id=candidate.observation_id
		LEFT JOIN LATERAL (
			SELECT verdict,score,reasons FROM candidate_decisions item
			WHERE item.workflow_id=candidate.workflow_id AND item.candidate_id=candidate.id
			ORDER BY policy_version DESC LIMIT 1
		) decision ON true
		LEFT JOIN candidate_selections selection ON selection.workflow_id=candidate.workflow_id AND selection.candidate_id=candidate.id
		ORDER BY candidate.last_observed_at DESC,candidate.id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ReleaseCandidateSummary{}
	for rows.Next() {
		var item ReleaseCandidateSummary
		var idText, workflowText, mediaText, indexerText string
		var year *int16
		var reasons, facts, problems []byte
		if err := rows.Scan(&idText, &workflowText, &mediaText, &item.MediaKind, &item.MediaTitle, &year, &item.Variant, &item.Title, &indexerText, &item.IndexerName, &item.SizeBytes, &item.PublishedAt, &item.Verdict, &item.Score, &reasons, &facts, &problems, &item.Selected, &item.ObservedAt, &item.LastObservedAt); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.WorkflowID, _ = uuid.Parse(workflowText)
		item.MediaID, _ = uuid.Parse(mediaText)
		item.IndexerID, _ = uuid.Parse(indexerText)
		if year != nil {
			converted := uint16(*year)
			item.MediaYear = &converted
		}
		item.Reasons = append(json.RawMessage(nil), reasons...)
		item.NormalizedFacts = append(json.RawMessage(nil), facts...)
		item.Problems = append(json.RawMessage(nil), problems...)
		if item.Verdict != "" {
			score := 0
			if item.Score != nil {
				score = *item.Score
			}
			explanation := releases.ExplainDecision(releases.Verdict(item.Verdict), score, releases.ParseDecisionReasons(item.Reasons), releases.ParseObservationFacts(item.NormalizedFacts))
			item.DecisionExplanation = &explanation
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
