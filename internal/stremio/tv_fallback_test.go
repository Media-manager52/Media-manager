package stremio

import (
	"fmt"
	"testing"
	"time"
)

// The player sees only four cards, including any direct library files.
// When a provider has a duplicate of the selected release, it still takes
// precedence over switching the viewer to a different release.
func TestTVFallbackListOrder(t *testing.T) {
	a := newAddon(config{ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	show := func(offset int) []string {
		var entries []streamEntry
		var ids []string
		for i := range 5 {
			id := fmt.Sprintf("11111111-1111-4111-8111-%012d", offset+i)
			ids = append(ids, id)
			info := choiceInfo{target: movie, year: 1999, indexer: "A", title: fmt.Sprintf("Movie.1999.1080p-G%d", offset+i), seenAt: time.Now(), evidence: "Release tag", healthKey: id}
			u.choices[id] = info
			entries = append(entries, streamEntry{release: usenetRelease{ID: id, Title: info.title}})
		}
		u.rememberRanks(entries)
		// Card 1 is trimmed as a look-alike. Card 4 is beyond the TV limit.
		cards := []map[string]any{{"url": a.baseURL() + "/play/fixture"}}
		for _, i := range []int{0, 2, 3, 4} {
			cards = append(cards, map[string]any{"url": a.baseURL() + "/usenet/" + ids[i]})
		}
		cards = a.tvChoices(cards)
		if len(cards) != 4 {
			t.Fatal(cards)
		}
		return ids
	}
	want := func(id, expected string) {
		t.Helper()
		got, _, ok := u.alternateChoice(id, true)
		if got != expected || ok != (expected != "") {
			t.Errorf("want %q got %q", expected, got)
		}
	}
	old := show(0)
	want(old[0], old[2])
	newer := show(10)
	want(old[0], old[2])
	want(newer[0], newer[2])
	want(old[2], old[3])
	u.blocked[old[2]] = time.Now()
	want(old[0], old[3])
	u.blocked[old[3]] = time.Now()
	want(old[0], old[1])
	copy := u.choices[old[0]]
	copy.indexer = "B"
	copy.evidence = "Not listed by indexer"
	u.choices["other"] = copy
	want(old[0], old[1])
	copy.evidence = "Verified"
	u.choices["other"] = copy
	want(old[0], "other")
}
