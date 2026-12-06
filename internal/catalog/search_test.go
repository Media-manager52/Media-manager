package catalog

import (
	"testing"
	"uuid"
)

func TestRankSearchMatchesLikeTheWebsiteAndPutsPrefixesFirst(t *testing.T) {
	year := uint16(2001)
	ids := map[string]uuid.UUID{}
	candidates := []SearchCandidate{}
	add := func(title string, names ...string) {
		id := uuid.NewV7()
		ids[title] = id
		candidates = append(candidates, SearchCandidate{ID: id, Title: title, Names: names})
	}
	add("The Bridge", "Broen")
	add("Broen", "The Bridge")
	add("Amélie", "Le Fabuleux Destin d'Amélie Poulain")
	add("Ødemarken")
	add("A Bridge Too Far")
	candidates = append(candidates, SearchCandidate{ID: uuid.NewV7(), Title: "Space Odyssey", Year: &year})

	// Every name contains "bridge"; none starts with it, so Danish title order.
	if got := RankSearch(candidates, "bridge", 10); len(got) != 3 || got[0] != ids["A Bridge Too Far"] || got[1] != ids["Broen"] || got[2] != ids["The Bridge"] {
		t.Fatalf("contains, title order: %v", got)
	}
	// "far" starts no name but is in one; "bro" starts Broen's title and The
	// Bridge's alias, so both come before titles that only contain it.
	add("Brothers", "")
	add("Embrold")
	got := RankSearch(candidates, "bro", 10)
	if len(got) != 4 || got[3] != ids["Embrold"] {
		t.Fatalf("prefix matches must come first: %v", got)
	}
	if r := RankSearch(candidates, "AMELIE", 10); len(r) != 1 || r[0] != ids["Amélie"] {
		t.Fatalf("accents and case must be ignored: %v", r)
	}
	if r := RankSearch(candidates, "øde", 10); len(r) != 1 || r[0] != ids["Ødemarken"] {
		t.Fatalf("Danish letters: %v", r)
	}
	if r := RankSearch(candidates, "2001", 10); len(r) != 1 {
		t.Fatalf("year match: %v", r)
	}
	if r := RankSearch(candidates, "b", 10); r != nil {
		t.Fatal("one letter is too short")
	}
	if r := RankSearch(candidates, "bri", 1); len(r) != 1 {
		t.Fatal("limit")
	}
}
