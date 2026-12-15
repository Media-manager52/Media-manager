package postgres

import (
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

// TestLibraryPageFiltersSortsAndCounts drives the server-side library page:
// one call filters by search, kind, status and folder, sorts, pages and
// returns the counts the page shows without loading every title.
func TestLibraryPageFiltersSortsAndCounts(t *testing.T) {
	fixture := newFailureRecoveryFixture(t)
	ctx, store := fixture.ctx, fixture.store
	updateYear := func(mediaID uuid.UUID, year int) {
		t.Helper()
		if _, err := store.Pool.Exec(ctx, `UPDATE media_items SET year=$2 WHERE id=$1`, mediaID.String(), year); err != nil {
			t.Fatal(err)
		}
	}
	// Two titles with a verified file in the movie folder; the first is older.
	borgen, borgenVersion := fixture.publishedMovie(t, "Borgen", "910001")
	updateYear(borgen.ID, 2008)
	// The seeding helper uses fixed release names; rename them before seeding
	// the second title's file.
	for _, statement := range []string{
		`UPDATE release_observations SET native_guid='borgen-guid',operation_key='borgen' WHERE native_guid='old-guid'`,
		`UPDATE altmount_jobs SET upload_name='borgen.nzb' WHERE upload_name='old.nzb'`,
	} {
		if _, err := store.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE library_links SET destination_relative='Borgen (2008)/old.mkv' WHERE id=(SELECT library_link_id FROM library_link_versions WHERE id=$1)`, borgenVersion.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE library_link_versions SET verified_at=now()-interval '2 hours' WHERE workflow_id IN (SELECT id FROM workflows WHERE media_id=$1)`, borgen.ID.String()); err != nil {
		t.Fatal(err)
	}
	dune, _ := fixture.publishedMovie(t, "Dune", "910002")
	updateYear(dune.ID, 2021)
	// One title with open work waiting for the owner and one cancelled title
	// with nothing in Plex.
	æro := fixture.newMovieWorkflow(t, "Ærø", "910003")
	updateYear(æro.MediaID, 2001)
	if _, err := store.Pool.Exec(ctx, `UPDATE workflows SET state='needs_attention' WHERE id=$1`, æro.ID.String()); err != nil {
		t.Fatal(err)
	}
	cyklen := fixture.newMovieWorkflow(t, "Cyklen", "910004")
	updateYear(cyklen.MediaID, 2024)
	if _, err := store.CancelOpenWorkOfMedia(ctx, cyklen.MediaID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	// One series without files or open work, with an original title and alias.
	seriesID := uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at) VALUES($1,'series','Serien',2020,1,now(),now())`, seriesID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO media_metadata(media_id,data,created_at,updated_at) VALUES($1,'{"original_title":"Original Serie","aliases":[{"name":"Alias Navn"}]}'::jsonb,now(),now())`, seriesID.String()); err != nil {
		t.Fatal(err)
	}

	titles := func(page LibraryPage) []string {
		t.Helper()
		result := make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			result = append(result, item.Title)
		}
		return result
	}
	equal := func(got, want []string) bool {
		t.Helper()
		if len(got) != len(want) {
			return false
		}
		for index := range got {
			if got[index] != want[index] {
				return false
			}
		}
		return true
	}
	page, err := store.LibraryPage(ctx, LibraryQuery{Sort: "title"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 5 || page.Limit != 100 || page.Offset != 0 || page.Unknown != 0 {
		t.Fatalf("all titles page=%+v", page)
	}
	if want := []string{"Borgen", "Cyklen", "Dune", "Serien", "Ærø"}; !equal(titles(page), want) {
		t.Fatalf("Danish title order=%v, want %v", titles(page), want)
	}
	if page.KindCounts != (LibraryKindCounts{All: 5, Movies: 4, Series: 1}) {
		t.Fatalf("kind counts=%+v", page.KindCounts)
	}
	if page.StatusCounts != (LibraryStatusCounts{All: 5, Missing: 1, Attention: 1, NotFetched: 2}) {
		t.Fatalf("status counts=%+v", page.StatusCounts)
	}
	if len(page.Folders) != 1 || page.Folders[0].RootID != fixture.root.ID || page.Folders[0].Count != 2 {
		t.Fatalf("folder counts=%+v", page.Folders)
	}
	// Every entry carries its own status so the page never needs the full list.
	for _, entry := range page.Items {
		if entry.Status == nil {
			t.Fatalf("title %q has no status", entry.Title)
		}
		if entry.Title == "Borgen" && (!entry.Status.InPlex || entry.Status.Missing != 0 || len(entry.Status.RootIDs) != 1 || entry.Status.AddedAt == nil) {
			t.Fatalf("Borgen status=%+v", entry.Status)
		}
		if entry.Title == "Ærø" && (!entry.Status.Attention || entry.Status.Missing != 1) {
			t.Fatalf("Ærø status=%+v", entry.Status)
		}
	}

	for _, test := range []struct {
		name  string
		query LibraryQuery
		want  []string
	}{
		{"title", LibraryQuery{Query: "serien", Sort: "title"}, []string{"Serien"}},
		{"original title", LibraryQuery{Query: "original", Sort: "title"}, []string{"Serien"}},
		{"alias", LibraryQuery{Query: "alias", Sort: "title"}, []string{"Serien"}},
		{"year", LibraryQuery{Query: "2024", Sort: "title"}, []string{"Cyklen"}},
		{"no match", LibraryQuery{Query: "findes ikke", Sort: "title"}, []string{}},
		{"film kind", LibraryQuery{Kind: catalog.KindMovie, Sort: "title"}, []string{"Borgen", "Cyklen", "Dune", "Ærø"}},
		{"series kind", LibraryQuery{Kind: catalog.KindSeries, Sort: "title"}, []string{"Serien"}},
		{"missing", LibraryQuery{Status: "missing", Sort: "title"}, []string{"Ærø"}},
		{"attention", LibraryQuery{Status: "attention", Sort: "title"}, []string{"Ærø"}},
		{"not fetched", LibraryQuery{Status: "not_fetched", Sort: "title"}, []string{"Cyklen", "Serien"}},
		{"folder", LibraryQuery{Folder: fixture.root.ID, Sort: "title"}, []string{"Borgen", "Dune"}},
		{"year newest", LibraryQuery{Sort: "year_desc"}, []string{"Cyklen", "Dune", "Serien", "Borgen", "Ærø"}},
		{"year oldest", LibraryQuery{Sort: "year_asc"}, []string{"Ærø", "Borgen", "Serien", "Dune", "Cyklen"}},
		{"newest added", LibraryQuery{Sort: "added"}, []string{"Dune", "Borgen", "Cyklen", "Serien", "Ærø"}},
	} {
		got, err := store.LibraryPage(ctx, test.query)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if !equal(titles(got), test.want) || got.Total != len(test.want) {
			t.Fatalf("%s=%v total=%d, want %v", test.name, titles(got), got.Total, test.want)
		}
	}

	first, err := store.LibraryPage(ctx, LibraryQuery{Sort: "title", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !equal(titles(first), []string{"Borgen", "Cyklen"}) || first.Total != 5 {
		t.Fatalf("first page=%v total=%d", titles(first), first.Total)
	}
	second, err := store.LibraryPage(ctx, LibraryQuery{Sort: "title", Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !equal(titles(second), []string{"Dune", "Serien"}) || second.Total != 5 || second.Offset != 2 {
		t.Fatalf("second page=%v total=%d offset=%d", titles(second), second.Total, second.Offset)
	}
	beyond, err := store.LibraryPage(ctx, LibraryQuery{Sort: "title", Limit: 2, Offset: 99})
	if err != nil {
		t.Fatal(err)
	}
	if len(beyond.Items) != 0 || beyond.Total != 5 {
		t.Fatalf("beyond page=%v total=%d", titles(beyond), beyond.Total)
	}
	// The status counts stay tied to the kind while search and folder filter.
	movies, err := store.LibraryPage(ctx, LibraryQuery{Kind: catalog.KindMovie, Query: "dune", Sort: "title"})
	if err != nil {
		t.Fatal(err)
	}
	if movies.KindCounts != (LibraryKindCounts{All: 5, Movies: 4, Series: 1}) || movies.StatusCounts != (LibraryStatusCounts{All: 4, Missing: 1, Attention: 1, NotFetched: 1}) {
		t.Fatalf("counts under search=%+v %+v", movies.KindCounts, movies.StatusCounts)
	}
	if len(movies.Folders) != 1 || movies.Folders[0].Count != 2 {
		t.Fatalf("movie folders=%+v", movies.Folders)
	}
	series, err := store.LibraryPage(ctx, LibraryQuery{Kind: catalog.KindSeries, Sort: "title"})
	if err != nil {
		t.Fatal(err)
	}
	if len(series.Folders) != 0 || series.StatusCounts != (LibraryStatusCounts{All: 1, NotFetched: 1}) {
		t.Fatalf("series folders=%+v status=%+v", series.Folders, series.StatusCounts)
	}
}
