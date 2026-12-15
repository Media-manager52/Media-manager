package commissioningstore

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/indexers"
)

func TestSaveIndexerBudgetFailingStreak(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	indexerID := uuid.New().String()
	created := time.Date(2026, 12, 15, 9, 55, 0, 0, time.UTC)
	if _, err := store.Pool.Exec(ctx, `INSERT INTO integration_instances(id,kind,name,enabled,is_default,config,secret_ref,created_at,updated_at) VALUES($1,'newznab','Budget test indexer',false,false,'{}'::jsonb,'',$2,$2)`, indexerID, created); err != nil {
		t.Fatal(err)
	}

	first := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	second := first.Add(5 * time.Minute)
	third := second.Add(5 * time.Minute)
	fourth := third.Add(5 * time.Minute)

	save := func(consecutive uint32, outcome indexers.Outcome, at time.Time) {
		t.Helper()
		snapshot := indexers.Snapshot{IndexerID: indexerID, ConsecutiveFailure: consecutive, LastOutcome: outcome, LastOutcomeAt: at, UpdatedAt: at}
		if err := store.SaveIndexerBudget(ctx, snapshot); err != nil {
			t.Fatalf("save budget at %s: %v", at.Format(time.RFC3339), err)
		}
	}

	save(1, indexers.Outcome("failure"), first)
	if got := budgetFailingSince(t, ctx, store, indexerID); got == nil || !got.Equal(first) {
		t.Fatalf("failing_since after first failure = %v, want %v", got, first)
	}

	save(2, indexers.Outcome("failure"), second)
	if got := budgetFailingSince(t, ctx, store, indexerID); got == nil || !got.Equal(first) {
		t.Fatalf("failing_since after consecutive failure = %v, want the streak start %v", got, first)
	}

	save(0, indexers.Outcome("success"), third)
	if got := budgetFailingSince(t, ctx, store, indexerID); got != nil {
		t.Fatalf("failing_since after success = %v, want NULL", *got)
	}

	save(1, indexers.Outcome("failure"), fourth)
	if got := budgetFailingSince(t, ctx, store, indexerID); got == nil || !got.Equal(fourth) {
		t.Fatalf("failing_since after a new streak = %v, want %v", got, fourth)
	}
}

func budgetFailingSince(t *testing.T, ctx context.Context, store *Commissioning, indexerID string) *time.Time {
	t.Helper()
	var since *time.Time
	if err := store.Pool.QueryRow(ctx, `SELECT failing_since FROM indexer_budget_state WHERE indexer_instance_id=$1`, indexerID).Scan(&since); err != nil {
		t.Fatal(err)
	}
	return since
}
