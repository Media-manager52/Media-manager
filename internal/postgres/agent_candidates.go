package postgres

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/releases"
)

type CandidateDecisionView struct {
	Verdict       string          `json:"verdict"`
	Score         int             `json:"score"`
	Reasons       json.RawMessage `json:"reasons"`
	PolicyVersion int64           `json:"policy_version"`
	DecidedAt     time.Time       `json:"decided_at"`
	// DecisionExplanation is additive presentation metadata derived from the
	// stored reasons and the candidate's currently linked observation.
	DecisionExplanation *releases.DecisionExplanation `json:"decision_explanation,omitempty"`
}

type CandidateExclusionView struct {
	Reason      string    `json:"reason"`
	FailureKind string    `json:"failure_kind"`
	CreatedAt   time.Time `json:"created_at"`
}

type WorkflowCandidateView struct {
	ID               uuid.UUID               `json:"id"`
	Title            string                  `json:"title"`
	IndexerID        uuid.UUID               `json:"indexer_id"`
	IndexerName      string                  `json:"indexer_name"`
	IndexerKind      string                  `json:"indexer_kind"`
	SizeBytes        *int64                  `json:"size_bytes,omitempty"`
	PublishedAt      *time.Time              `json:"published_at,omitempty"`
	FirstObservedAt  time.Time               `json:"first_observed_at"`
	LastObservedAt   time.Time               `json:"last_observed_at"`
	ObservationCount int64                   `json:"observation_count"`
	Decision         *CandidateDecisionView  `json:"decision,omitempty"`
	Attempted        bool                    `json:"attempted"`
	Selected         bool                    `json:"selected"`
	Exclusion        *CandidateExclusionView `json:"exclusion,omitempty"`
}

// WorkflowCandidates lists one workflow's stored release candidates with the
// latest decision (verdict, score and reasons), whether it was attempted or
// excluded, and whether it is the selected release. verdict filters by the
// latest decision ("eligible", "held" or "rejected"); empty means all.
func (store *Store) WorkflowCandidates(ctx context.Context, workflowID uuid.UUID, verdict string, limit int) ([]WorkflowCandidateView, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	if err := store.requireWorkflow(ctx, workflowID); err != nil {
		return nil, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT c.id::text,c.title,i.id::text,i.name,i.kind,c.size_bytes,c.published_at,c.first_observed_at,c.last_observed_at,c.observation_count,
		d.verdict,d.score,d.reasons,d.policy_version,d.decided_at,
		EXISTS(SELECT 1 FROM workflow_attempted_releases a WHERE a.workflow_id=c.workflow_id AND a.candidate_id=c.id),
		COALESCE(w.selected_release_id=c.id,false),
		e.reason,e.failure_kind,e.created_at,COALESCE(o.normalized_facts,'[]'::jsonb)
		FROM release_candidates c JOIN integration_instances i ON i.id=c.indexer_instance_id JOIN workflows w ON w.id=c.workflow_id
		LEFT JOIN release_observations o ON o.id=c.observation_id
		LEFT JOIN LATERAL (SELECT verdict,score,reasons,policy_version,decided_at FROM candidate_decisions d WHERE d.workflow_id=c.workflow_id AND d.candidate_id=c.id ORDER BY d.policy_version DESC,d.decided_at DESC LIMIT 1) d ON true
		LEFT JOIN LATERAL (SELECT reason,failure_kind,created_at FROM workflow_release_exclusions e WHERE e.workflow_id=c.workflow_id AND e.candidate_id=c.id ORDER BY e.created_at DESC LIMIT 1) e ON true
		WHERE c.workflow_id=$1 AND ($2='' OR d.verdict=$2)
		ORDER BY (d.verdict='eligible') DESC NULLS LAST,d.score DESC NULLS LAST,c.last_observed_at DESC,c.id LIMIT $3`, workflowID.String(), verdict, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []WorkflowCandidateView{}
	for rows.Next() {
		var item WorkflowCandidateView
		var idText, indexerText string
		var decisionVerdict, exclusionReason, exclusionKind *string
		var score *int
		var reasons, facts []byte
		var policy *int64
		var decidedAt, excludedAt *time.Time
		if err := rows.Scan(&idText, &item.Title, &indexerText, &item.IndexerName, &item.IndexerKind, &item.SizeBytes, &item.PublishedAt, &item.FirstObservedAt, &item.LastObservedAt, &item.ObservationCount,
			&decisionVerdict, &score, &reasons, &policy, &decidedAt, &item.Attempted, &item.Selected, &exclusionReason, &exclusionKind, &excludedAt, &facts); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.IndexerID, _ = uuid.Parse(indexerText)
		if decisionVerdict != nil && score != nil && policy != nil && decidedAt != nil {
			reasonJSON := json.RawMessage(reasons)
			explanation := releases.ExplainDecision(releases.Verdict(*decisionVerdict), *score, releases.ParseDecisionReasons(reasonJSON), releases.ParseObservationFacts(json.RawMessage(facts)))
			item.Decision = &CandidateDecisionView{Verdict: *decisionVerdict, Score: *score, Reasons: reasonJSON, PolicyVersion: *policy, DecidedAt: *decidedAt, DecisionExplanation: &explanation}
		}
		if exclusionReason != nil && exclusionKind != nil && excludedAt != nil {
			item.Exclusion = &CandidateExclusionView{Reason: *exclusionReason, FailureKind: *exclusionKind, CreatedAt: *excludedAt}
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
