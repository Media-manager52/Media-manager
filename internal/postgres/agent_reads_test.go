package postgres

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"uuid"
)

func TestAcquiringWorkflowPagesCombineStates(t *testing.T) {
	f := newFailureRecoveryFixture(t)
	for i, state := range []string{"searching", "queued", "publishing", "waiting", "needs_attention"} {
		w := f.newMovieWorkflow(t, "Paged workflow", string(rune('1'+i)))
		if _, err := f.store.Pool.Exec(f.ctx, `UPDATE workflows SET state=$2,updated_at=now()+($3 * interval '1 second') WHERE id=$1`, w.ID.String(), state, i); err != nil {
			t.Fatal(err)
		}
	}
	first, err := f.store.ListWorkflowSummariesPage(f.ctx, 2, 0, true, "acquiring", false)
	if err != nil || len(first) != 2 {
		t.Fatalf("first page=%+v err=%v", first, err)
	}
	second, err := f.store.ListWorkflowSummariesPage(f.ctx, 2, 2, true, "acquiring", false)
	if err != nil || len(second) != 1 {
		t.Fatalf("second page=%+v err=%v", second, err)
	}
	seen := map[string]bool{}
	for _, item := range append(first, second...) {
		if item.State != "searching" && item.State != "queued" && item.State != "publishing" {
			t.Fatalf("unrelated state %q in acquiring", item.State)
		}
		if seen[item.ID.String()] {
			t.Fatal("workflow repeated across pages")
		}
		seen[item.ID.String()] = true
	}
}

func TestWorkflowSummaryPageKeepsOrderAndAppliesFiltersBeforeLimit(t *testing.T) {
	f := newFailureRecoveryFixture(t)
	for i, state := range []string{"waiting", "waiting", "needs_attention", "plex_confirmed"} {
		w := f.newMovieWorkflow(t, "Ordered workflow", string(rune('1'+i)))
		if _, err := f.store.Pool.Exec(f.ctx, `UPDATE workflows SET state=$2,updated_at='2026-01-01',terminal_at=CASE WHEN $2='plex_confirmed' THEN now() END WHERE id=$1`, w.ID.String(), state); err != nil {
			t.Fatal(err)
		}
	}
	all, err := f.store.ListWorkflowSummaries(f.ctx, 4, false)
	if err != nil || len(all) != 4 {
		t.Fatal(err, len(all))
	}
	for i, item := range all {
		if i > 0 && item.ID.String() <= all[i-1].ID.String() {
			t.Fatal("tied rows lost ID order")
		}
		page, err := f.store.ListWorkflowSummariesPage(f.ctx, 1, i, false, "", false)
		if err != nil || len(page) != 1 || page[0].ID != item.ID {
			t.Fatalf("offset %d: %v %v", i, page, err)
		}
	}
	active, err := f.store.ListWorkflowSummaries(f.ctx, 4, true)
	if err != nil || len(active) != 3 {
		t.Fatal(err, len(active))
	}
	attention, err := f.store.ListWorkflowSummariesPage(f.ctx, 1, 0, true, "", true)
	if err != nil || len(attention) != 1 || attention[0].State != "needs_attention" {
		t.Fatal(err, attention)
	}
}

func TestStreamingBudgetsMatchesIndexerUsagesAndBatchAllowances(t *testing.T) {
	f := newFailureRecoveryFixture(t)
	now := time.Now().UTC().Truncate(time.Second)

	// Add a second enabled indexer (OldBoys) alongside the fixture's Newznab indexer.
	oldBoysID := uuid.NewV7()
	const oldBoysName = "OldBoys Batch"
	if _, err := f.store.Pool.Exec(f.ctx,
		`INSERT INTO integration_instances(id,kind,name,enabled,is_default,config,secret_ref,created_at,updated_at) VALUES($1,'oldboys',$2,true,false,$3::jsonb,'',$4,$4)`,
		oldBoysID.String(), oldBoysName, `{"base_url":"https://oldboys.example","mode":"oldboys_filter","mode_verified":true,"query_limit":500,"grab_limit":100,"budget_window_seconds":86400}`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ReserveIndexerRequest(f.ctx, f.indexer.ID.String(), "query", 1000, 24*time.Hour, now.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ReserveIndexerRequest(f.ctx, f.indexer.ID.String(), "grab", 100, 24*time.Hour, now.Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ReserveIndexerRequest(f.ctx, oldBoysID.String(), "grab", 100, 24*time.Hour, now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SaveProviderLimits(f.ctx, f.indexer.ID.String(), indexers.ProviderLimits{
		ObservedAt: now.Add(-30 * time.Minute),
		QueryUsed:  12, QueryMax: 1000,
		GrabUsed: 4, GrabMax: 50,
	}); err != nil {
		t.Fatal(err)
	}

	usages, err := f.store.IndexerUsages(f.ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	budgets, err := f.store.StreamingBudgets(f.ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(budgets) != len(usages) {
		t.Fatalf("StreamingBudgets len=%d != IndexerUsages len=%d", len(budgets), len(usages))
	}
	for i := range usages {
		if budgets[i].ID != usages[i].ID || budgets[i].Name != usages[i].Name || budgets[i].Enabled != usages[i].Enabled {
			t.Fatalf("row %d identity mismatch: budget=%+v usage=%+v", i, budgets[i], usages[i])
		}
		if budgets[i].EffectiveBudget == nil || usages[i].EffectiveBudget == nil {
			t.Fatalf("row %d missing EffectiveBudget", i)
		}
		if budgets[i].EffectiveBudget.Queries.Used != usages[i].EffectiveBudget.Queries.Used ||
			budgets[i].EffectiveBudget.Queries.Remaining != usages[i].EffectiveBudget.Queries.Remaining ||
			budgets[i].EffectiveBudget.Grabs.Used != usages[i].EffectiveBudget.Grabs.Used ||
			budgets[i].EffectiveBudget.Grabs.Remaining != usages[i].EffectiveBudget.Grabs.Remaining {
			t.Fatalf("row %d allowance mismatch: budget=%+v usage=%+v", i, budgets[i].EffectiveBudget, usages[i].EffectiveBudget)
		}
	}

	grabs, err := f.store.StreamingGrabAllowances(f.ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := grabs[oldBoysName]; got.Blocked || got.Used != 1 || got.Remaining != 99 {
		t.Fatalf("OldBoys grab allowance=%+v, want used=1 remaining=99", got)
	}
	if got := grabs[f.indexer.Name]; got.Blocked || got.Used != 5 || got.Remaining != 45 {
		t.Fatalf("Newznab grab allowance=%+v, want used=5 (4 stated + 1 since) remaining=45", got)
	}
}

func TestListMediaReportsPlayableCurrentAltMountFiles(t *testing.T) {
	f := newFailureRecoveryFixture(t)
	wanted := f.newMovieWorkflow(t, "Wanted Film", "1")
	ready, versionID := f.publishedMovie(t, "Ready Film", "2")

	items, err := f.store.ListMedia(f.ctx, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]int{}
	for _, item := range items {
		byID[item.ID] = item.PlayableFiles
	}
	if byID[wanted.MediaID] != 0 {
		t.Fatalf("wanted media without files reported playable_files=%d, want 0", byID[wanted.MediaID])
	}
	if byID[ready.ID] != 1 {
		t.Fatalf("ready media with current version reported playable_files=%d, want 1", byID[ready.ID])
	}

	found, err := f.store.SearchMedia(f.ctx, "Ready Film", 10)
	if err != nil || len(found) != 1 || found[0].PlayableFiles != 1 {
		t.Fatalf("SearchMedia ready=%+v err=%v", found, err)
	}
	got, err := f.store.GetMedia(f.ctx, ready.ID)
	if err != nil || got.PlayableFiles != 1 {
		t.Fatalf("GetMedia ready=%+v err=%v", got, err)
	}

	if _, err := f.store.Pool.Exec(f.ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=now() WHERE id=$1`, versionID.String()); err != nil {
		t.Fatal(err)
	}
	itemsAfter, err := f.store.ListMedia(f.ctx, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range itemsAfter {
		if item.ID == ready.ID && item.PlayableFiles != 0 {
			t.Fatalf("displaced media in ListMedia reported playable_files=%d, want 0", item.PlayableFiles)
		}
	}
	gotDisplaced, err := f.store.GetMedia(f.ctx, ready.ID)
	if err != nil || gotDisplaced.PlayableFiles != 0 {
		t.Fatalf("GetMedia displaced=%+v err=%v", gotDisplaced, err)
	}

	matched, err := f.store.ListMediaByTMDBIDs(f.ctx, []string{"2", "999999"})
	if err != nil || len(matched) != 1 || matched[0].ID != ready.ID {
		t.Fatalf("ListMediaByTMDBIDs=%+v err=%v", matched, err)
	}
}
