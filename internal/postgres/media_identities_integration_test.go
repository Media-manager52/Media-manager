package postgres

import (
	"testing"
	"time"
	"uuid"
)

func TestListMediaByIdentitiesMatchesVerifiedTmdbAndImdbValues(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	now := time.Now().UTC()
	insert := func(title string, archived bool, identities [][3]string) uuid.UUID {
		t.Helper()
		id := uuid.NewV7()
		var deletedAt *time.Time
		if archived {
			deletedAt = &now
		}
		if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at,deleted_at) VALUES($1,'movie',$2,2024,1,$3,$3,$4)`, id.String(), title, now, deletedAt); err != nil {
			t.Fatal(err)
		}
		for _, identity := range identities {
			if _, err := store.Pool.Exec(ctx, `INSERT INTO external_identities(id,media_id,media_kind,namespace,value,state,source,observed_at) VALUES($1,$2,'movie',$3,$4,$5,'test',$6)`, uuid.NewV7().String(), id.String(), identity[0], identity[1], identity[2], now); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	tmdbOnly := insert("TMDB Movie", false, [][3]string{{"tmdb", "700001", "verified"}, {"imdb", "tt7000011", "verified"}})
	imdbOnly := insert("IMDb Movie", false, [][3]string{{"imdb", "tt7000022", "verified"}})
	insert("Unverified Movie", false, [][3]string{{"tmdb", "700003", "unverified"}})
	insert("Archived Movie", true, [][3]string{{"tmdb", "700004", "verified"}})

	onlyTMDB, err := store.ListMediaByTMDBIDs(ctx, []string{"700001", "700003", "700004", "999999"})
	if err != nil || len(onlyTMDB) != 1 || onlyTMDB[0].ID != tmdbOnly {
		t.Fatalf("TMDB lookup=%+v err=%v", onlyTMDB, err)
	}
	both, err := store.ListMediaByIdentities(ctx, []string{"700001"}, []string{"tt7000022", "tt7000011", "tt9999999"})
	if err != nil || len(both) != 2 {
		t.Fatalf("combined lookup=%+v err=%v", both, err)
	}
	seen := map[uuid.UUID]bool{}
	for _, item := range both {
		seen[item.ID] = true
	}
	if !seen[tmdbOnly] || !seen[imdbOnly] {
		t.Fatalf("combined lookup missed a title: %+v", both)
	}
	if items, err := store.ListMediaByIMDbIDs(ctx, []string{"tt7000022"}); err != nil || len(items) != 1 || items[0].ID != imdbOnly {
		t.Fatalf("IMDb lookup=%+v err=%v", items, err)
	}
	if items, err := store.ListMediaByIdentities(ctx, nil, nil); err != nil || len(items) != 0 {
		t.Fatalf("empty lookup=%+v err=%v", items, err)
	}
}
