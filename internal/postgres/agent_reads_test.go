package postgres

import "testing"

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
