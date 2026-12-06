package postgres

import (
	"testing"
	"time"
	"uuid"
)

func TestSearchMediaMatchesNamesAndSkipsDeletedTitles(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	now := time.Now().UTC()
	insert := func(title string, year int, metadata string, deleted bool) uuid.UUID {
		id := uuid.NewV7()
		var deletedAt *time.Time
		if deleted {
			deletedAt = &now
		}
		if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at,deleted_at) VALUES($1,'series',$2,$3,1,$4,$4,$5)`, id.String(), title, year, now, deletedAt); err != nil {
			t.Fatal(err)
		}
		if metadata != "" {
			if _, err := store.Pool.Exec(ctx, `INSERT INTO media_metadata(media_id,data,created_at,updated_at) VALUES($1,$2::jsonb,$3,$3)`, id.String(), metadata, now); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	bridge := insert("The Bridge", 2013, `{"original_title":"Bron","aliases":[{"name":"Broen","language":"da","source":"tvdb"}]}`, false)
	insert("Broen 2", 2020, "", true)
	amelie := insert("Amélie", 2001, "", false)

	items, err := store.SearchMedia(ctx, "broen", 10)
	if err != nil || len(items) != 1 || items[0].ID != bridge || items[0].Metadata == nil || items[0].Metadata.OriginalTitle != "Bron" {
		t.Fatalf("alias search items=%+v err=%v", items, err)
	}
	if items, err := store.SearchMedia(ctx, "AMELIE", 10); err != nil || len(items) != 1 || items[0].ID != amelie {
		t.Fatalf("accent search items=%+v err=%v", items, err)
	}
	if items, err := store.SearchMedia(ctx, "2013", 10); err != nil || len(items) != 1 || items[0].ID != bridge {
		t.Fatalf("year search items=%+v err=%v", items, err)
	}
	if items, err := store.SearchMedia(ctx, "x", 10); err != nil || len(items) != 0 {
		t.Fatalf("too short items=%+v err=%v", items, err)
	}
}
