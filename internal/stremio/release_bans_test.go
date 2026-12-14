package stremio

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type memoryBans struct{ bans []ReleaseBan }

func (m *memoryBans) List(context.Context) ([]ReleaseBan, error) { return m.bans, nil }
func (m *memoryBans) Add(_ context.Context, ban ReleaseBan) error {
	m.bans = append(m.bans, ban)
	return nil
}
func (m *memoryBans) Remove(_ context.Context, key string) error {
	kept := m.bans[:0]
	for _, ban := range m.bans {
		if ban.Key != key {
			kept = append(kept, ban)
		}
	}
	m.bans = kept
	return nil
}

func TestBannedReleaseDisappearsFromEveryIndexerUntilLifted(t *testing.T) {
	t.Cleanup(func() { setReleaseBans(nil) })
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":{"releases":[{"id":%q,"title":"Wrong.Audio.2020.1080p.WEB-DL","indexer":"Other"},{"id":"rel-2","title":"Wrong Audio 2020 1080p WEB DL","indexer":"Third"}]}}`, choiceID)
	})
	server := &Server{bans: &memoryBans{}, profiles: []*addon{a}}
	cards, err := a.streamsFor(t.Context(), movie)
	if err != nil || len(cards) < 2 {
		t.Fatalf("before ban: %d cards, %v", len(cards), err)
	}
	ban, err := server.BanRelease(context.Background(), "Wrong.Audio.2020.1080p.WEB-DL", "Fejlrapport: Mangler dansk tale")
	if err != nil {
		t.Fatal(err)
	}
	if !releaseBanned("wrong audio 2020 1080p web dl") {
		t.Fatal("a copy with other punctuation is not banned")
	}
	a.forgetStreams()
	cards, _ = a.streamsFor(t.Context(), movie)
	for _, card := range cards {
		if strings.Contains(fmt.Sprint(card), "Wrong") || strings.Contains(card["url"].(string), "/usenet/") {
			t.Fatalf("banned release still offered: %v", card)
		}
	}
	if err := server.UnbanRelease(context.Background(), ban.Key); err != nil {
		t.Fatal(err)
	}
	if releaseBanned("Wrong.Audio.2020.1080p.WEB-DL") {
		t.Fatal("ban not lifted")
	}
}
