package stremio

import (
	"strconv"
	"strings"
	"testing"
)

func TestTVChoices(t *testing.T) {
	var cards []map[string]any
	for i := range 6 {
		cards = append(cards, map[string]any{"url": "https://lab.invalid/" + strconv.Itoa(i), "name": "Dansk tale", "title": "1080p"})
	}
	got := tvChoices(cards)
	if len(got) != 4 || !strings.Contains(got[0]["name"].(string), "Førstevalg") || !strings.Contains(got[0]["name"].(string), "Dansk tale") || got[0]["title"] != "1080p" {
		t.Fatal(got)
	}
	for _, kids := range []bool{false, true} {
		a := addon{cfg: config{KidsMode: kids}}
		before := a.manifestID()
		a.cfg.ReadyFirst = true
		if a.manifestID() != before {
			t.Fatal("playback option changed installed manifest")
		}
	}

}

func TestTVChoicesKeepDistinctLinksAndOriginalCards(t *testing.T) {
	first := map[string]any{"url": "https://lab.invalid/one", "name": "Dansk tale"}
	cards := []map[string]any{nil, {"url": " "}, first, first, {"url": "https://lab.invalid/two", "name": "Dansk tale"}}
	for range 2 {
		got := tvChoices(cards)
		if len(got) != 2 || got[0]["url"] != first["url"] || got[1]["url"] != cards[4]["url"] || first["name"] != "Dansk tale" {
			t.Fatal(got)
		}
	}
}

func TestTVChoicesReplacesPlayLabelWithoutDuplication(t *testing.T) {
	cards := []map[string]any{
		{"url": "https://lab.invalid/1", "name": "▶ Afspil · 1080p", "title": "Streamingtjeneste · 5,0 GB"},
		{"url": "https://lab.invalid/2", "name": "1080p", "title": "Optaget fra streaming · 6,4 GB"},
	}
	got := tvChoices(cards)
	if got[0]["name"] != "▶ Førstevalg · 1080p" {
		t.Fatalf("first choice name = %q, want %q", got[0]["name"], "▶ Førstevalg · 1080p")
	}
	if got[1]["name"] != "1080p" {
		t.Fatalf("second choice name = %q, want %q", got[1]["name"], "1080p")
	}
}

func TestTVChoicesReservesNon4KSlotWhenTopFourAre4K(t *testing.T) {
	cards := []map[string]any{
		{"url": "https://lab.invalid/lib-4k", "name": "⚡ Starter med det samme · 4K", "title": "I dit bibliotek · 61 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-2160p"}},
		{"url": "https://lab.invalid/u-4k-1", "name": "▶ Afspil · 4K Dolby Vision", "title": "22 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-2160p"}},
		{"url": "https://lab.invalid/u-4k-2", "name": "4K HDR", "title": "18 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-2160p"}},
		{"url": "https://lab.invalid/u-4k-3", "name": "4K", "title": "15 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-2160p"}},
		{"url": "https://lab.invalid/u-720p", "name": "720p", "title": "2,5 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-720p"}},
		{"url": "https://lab.invalid/u-1080p", "name": "1080p", "title": "6,4 GB", "behaviorHints": map[string]any{"bingeGroup": "media-manager-1080p"}},
	}
	got := tvChoices(cards)
	if len(got) != 4 {
		t.Fatalf("len=%d want 4", len(got))
	}
	if got[0]["url"] != "https://lab.invalid/lib-4k" || got[1]["url"] != "https://lab.invalid/u-1080p" || got[3]["url"] != "https://lab.invalid/u-4k-2" {
		t.Fatalf("expected 1080p in slot 2 and the same top three 4K choices, got %v", got)
	}

	// Kids Danish-speech protection: an English 1080p must not displace a Danish-speech 4K card.
	kidsCards := []map[string]any{
		{"url": "https://lab.invalid/dk-4k-1", "name": "🇩🇰 Dansk tale · 4K"},
		{"url": "https://lab.invalid/dk-4k-2", "name": "🇩🇰 Dansk tale · 4K"},
		{"url": "https://lab.invalid/dk-4k-3", "name": "🇩🇰 Dansk tale · 4K"},
		{"url": "https://lab.invalid/dk-4k-4", "name": "🇩🇰 Dansk tale · 4K"},
		{"url": "https://lab.invalid/en-1080p", "name": "1080p", "title": "Engelsk tale"},
	}
	gotKids := tvChoices(kidsCards)
	if gotKids[3]["url"] != "https://lab.invalid/dk-4k-4" {
		t.Fatalf("English 1080p displaced Danish-speech 4K card: %v", gotKids[3])
	}
}

func TestTVChoicesSeparateHDFromSmallerFile(t *testing.T) {
	cards := []map[string]any{
		{"url": "library", "name": "⚡ Klar · 4K HDR"},
		{"url": "remux", "name": "▶ Afspil · 4K", "title": "Blu-ray i fuld kvalitet"},
		{"url": "other", "name": "4K"},
		{"url": "light", "name": "1080p · Mindre fil"},
		{"url": "hd", "name": "1080p", "title": "Danske undertekster"},
	}
	got := tvChoices(cards)
	for i, want := range []string{"library", "hd", "remux", "light"} {
		if got[i]["url"] != want {
			t.Fatalf("card %d: %v", i, got)
		}
	}
	if got[2]["name"] != "4K" || cards[1]["name"] != "▶ Afspil · 4K" {
		t.Fatal("duplicate recommendation or changed source card")
	}
}
