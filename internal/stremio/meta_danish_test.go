package stremio

import "testing"

func TestApplyDanishMetaDanishTitleAndMissingOverviewFallback(t *testing.T) {
	meta := map[string]any{"name": "Frozen", "description": "English plot."}
	applyDanishMeta(meta, tmdbDanishMeta{Name: "Frost", matched: true})
	if meta["name"] != "Frost" {
		t.Fatalf("name = %v, want Frost", meta["name"])
	}
	if meta["description"] != "English plot." {
		t.Fatalf("empty Danish overview should keep English description, got %v", meta["description"])
	}

	nordic := map[string]any{"name": "Seaside Hotel"}
	applyDanishMeta(nordic, tmdbDanishMeta{Name: "Badehotellet", matched: true})
	if nordic["name"] != "Badehotellet" {
		t.Fatalf("name = %v, want Badehotellet", nordic["name"])
	}
}
