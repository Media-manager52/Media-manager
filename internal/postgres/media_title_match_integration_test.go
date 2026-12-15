package postgres

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

// TestMatchMediaTitlesMatchesExactKindTitlesInOneBatch checks the bounded
// title-guess lookup used by the adoption review: one call matches many
// guesses only against active titles of the requested kind, ignoring case,
// accents and punctuation, and returns only the small candidate rows.
func TestMatchMediaTitlesMatchesExactKindTitlesInOneBatch(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	now := time.Now().UTC()
	insert := func(kind, title string, year int, archived bool) uuid.UUID {
		t.Helper()
		id := uuid.NewV7()
		var yearValue any
		if year != 0 {
			yearValue = int16(year)
		}
		var deletedAt *time.Time
		if archived {
			deletedAt = &now
		}
		if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at,deleted_at)
			VALUES($1,$2,$3,$4,1,$5,$5,$6)`, id.String(), kind, title, yearValue, now, deletedAt); err != nil {
			t.Fatal(err)
		}
		return id
	}
	spider := insert("movie", "Spider-Man", 2002, false)
	insert("movie", "Dune", 1984, false)
	dune2021 := insert("movie", "Dune", 2021, false)
	amelie := insert("movie", "Amélie", 2001, false)
	insert("movie", "Archived", 2020, true)
	insert("movie", "Ambiguous", 2000, false)
	ambiguous2001 := insert("movie", "Ambiguous", 2001, false)
	insert("series", "Dune", 2021, false)
	insert("series", "Spider-Man", 2002, false)

	guesses := []MediaTitleGuess{
		{Title: "spider man", Year: 2002},
		{Title: "dune", Year: 2021},
		{Title: "dune"},
		{Title: "amelie"},
		{Title: "ambiguous"},
		{Title: "ambiguous", Year: 2001},
		{Title: "archived", Year: 2020},
		{Title: "spider man", Year: 2002},
	}
	matches, err := store.MatchMediaTitles(ctx, catalog.KindMovie, guesses)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != len(guesses) {
		t.Fatalf("got %d matches for %d guesses: %+v", len(matches), len(guesses), matches)
	}
	matchedID := func(index int) uuid.UUID {
		t.Helper()
		if matches[index].Media == nil {
			return uuid.Nil()
		}
		return matches[index].Media.ID
	}
	if matchedID(0) != spider || matchedID(7) != spider {
		t.Fatalf("spider guess=%+v want %s", matches[0], spider)
	}
	if matchedID(1) != dune2021 {
		t.Fatalf("dune with year=%+v want %s (not the 1984 film or series)", matches[1], dune2021)
	}
	if matchedID(2) != uuid.Nil() {
		t.Fatalf("dune without year must stay ambiguous: %+v", matches[2])
	}
	if matchedID(3) != amelie {
		t.Fatalf("accented title=%+v want %s", matches[3], amelie)
	}
	if matchedID(4) != uuid.Nil() || matchedID(5) != ambiguous2001 {
		t.Fatalf("ambiguous guesses=%+v %+v", matches[4], matches[5])
	}
	if matchedID(6) != uuid.Nil() {
		t.Fatalf("archived title must never match: %+v", matches[6])
	}
	if matches[1].Media.Title != "Dune" || matches[1].Media.Kind != catalog.KindMovie || matches[1].Media.Year == nil || *matches[1].Media.Year != 2021 {
		t.Fatalf("candidate fields=%+v", matches[1].Media)
	}
	if matches[1].Title != "dune" || matches[1].Year != 2021 {
		t.Fatalf("echoed guess=%+v", matches[1])
	}
	empty, err := store.MatchMediaTitles(ctx, catalog.KindMovie, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty guesses=%+v err=%v", empty, err)
	}
	if _, err := store.MatchMediaTitles(ctx, catalog.MediaKind("book"), guesses); !errors.Is(err, catalog.ErrInvalidMediaKind) {
		t.Fatalf("invalid kind err=%v", err)
	}
}
