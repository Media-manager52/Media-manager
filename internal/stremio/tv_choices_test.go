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
