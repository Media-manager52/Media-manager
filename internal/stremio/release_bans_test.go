package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type memoryBans struct{ bans []ReleaseBan }

func (m *memoryBans) List(context.Context) ([]ReleaseBan, error) { return m.bans, nil }
func (m *memoryBans) Add(_ context.Context, ban ReleaseBan) error {
	for i := range m.bans {
		if m.bans[i].Key == ban.Key {
			m.bans[i].ReleaseKey, m.bans[i].Release, m.bans[i].Reason, m.bans[i].Scope = ban.ReleaseKey, ban.Release, ban.Reason, ban.Scope
			return nil
		}
	}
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

func TestReleaseBanKeyNormalization(t *testing.T) {
	sameKey := []struct {
		name     string
		releases []string
	}{
		{"language hints", []string{
			"Klaus.2019.NORDiC.1080p.WEB-DL-GRP",
			"Klaus.2019.DANiSH.1080p.WEB-DL-GRP",
			"Klaus.2019.MULTi.1080p.WEB-DL-GRP",
			"Klaus.2019.DK.1080p.WEB-DL-GRP",
			"Klaus.2019.1080p.WEB-DL-GRP",
		}},
		{"dots and brackets", []string{
			"MobLand.S01E01.NORDiC.1080p.WEB-DL.H.264-TWASERiES",
			"MobLand S01E01 NORDiC 1080p WEB DL H 264 -TWASERiES",
			"MobLand.S01E01.[NORDiC].[1080p].WEB-DL.H.264-TWASERiES",
			"MobLand.[S01E01].[NORDiC].1080p.WEB-DL.H.264-TWASERiES[rarbg]",
		}},
		{"group suffix and sample tag", []string{
			"Frost.2013.DANiSH.1080p",
			"Frost.2013.DANiSH.1080p-iMCARE",
			"Frost.2013.DANiSH.1080p[rarbg]",
			"Frost.2013.DANiSH.1080p-SAMPLE",
			"Frost.2013.DANiSH.1080p-iMCARE.SAMPLE",
			"Frost.2013.DANiSH.1080p [SAMPLE]",
		}},
		{"existing fixture punctuation", []string{
			"Wrong.Audio.2020.1080p.WEB-DL",
			"Wrong Audio 2020 1080p WEB DL",
		}},
		{"fixture group and indexer noise", []string{
			"Movie.2024.1080p.WEB-DL-GRP",
			"Movie.2024.1080p.WEB-DL-GRP[rarbg]",
			"Movie.2024.1080p.WEB-DL-GRP[SAMPLE]",
		}},
	}
	for _, tc := range sameKey {
		t.Run(tc.name, func(t *testing.T) {
			want := releaseBanKey(tc.releases[0], nil)
			if want == "" {
				t.Fatalf("empty key for %q", tc.releases[0])
			}
			for _, release := range tc.releases[1:] {
				if got := releaseBanKey(release, nil); got != want {
					t.Errorf("%q = %q, want %q (from %q)", release, got, want, tc.releases[0])
				}
			}
		})
	}

	distinct := []struct {
		name   string
		first  string
		second string
	}{
		{"different resolution", "Klaus.2019.NORDiC.1080p.WEB-DL-GRP", "Klaus.2019.NORDiC.2160p.WEB-DL-GRP"},
		{"different episode", "MobLand.S01E01.NORDiC.1080p.WEB-DL.H.264-TWASERiES", "MobLand.S01E02.NORDiC.1080p.WEB-DL.H.264-TWASERiES"},
	}
	for _, tc := range distinct {
		t.Run(tc.name, func(t *testing.T) {
			if a, b := releaseBanKey(tc.first, nil), releaseBanKey(tc.second, nil); a == "" || b == "" || a == b {
				t.Fatalf("keys collided or empty: %q vs %q", a, b)
			}
		})
	}
}

func TestDegenerateReleaseNamesAreRejectedWithoutWildcardBan(t *testing.T) {
	t.Cleanup(func() { setReleaseBans(nil) })
	bans := &memoryBans{}
	server := &Server{bans: bans}
	for _, name := range []string{
		"", "   ", "._-[](){}", "-GRP", "[GRP]", "-RAPiDCOWS",
		"NORDiC", "DANiSH", "MULTi", "DK", "sample", "[SAMPLE]",
		"1080p", "WEB-DL", "the", "Audio", "GRP",
	} {
		if key := releaseBanKey(name, nil); key != "" {
			t.Errorf("releaseBanKey(%q) = %q, want empty", name, key)
		}
		ban, err := server.BanRelease(context.Background(), name, "degenerate")
		if !errors.Is(err, ErrBansUnavailable) || ban.Key != "" {
			t.Errorf("BanRelease(%q) = %+v, %v; want rejected", name, ban, err)
		}
	}
	if len(bans.bans) != 0 {
		t.Fatalf("degenerate bans were stored: %+v", bans.bans)
	}
	if releaseBanned("") || releaseBanned("...") || releaseBanned("Anything.2024.1080p") {
		t.Fatal("a rejected name produced a wildcard ban")
	}
}

func TestReleaseBanScopedToTitleAndLiftedWithoutRestart(t *testing.T) {
	t.Cleanup(func() { setReleaseBans(nil) })
	const release = "Wrong.Audio.2020.1080p.WEB-DL"
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":{"releases":[{"id":%q,"title":%q,"indexer":"Other"}]}}`, choiceID, release)
	})
	server := &Server{bans: &memoryBans{}, profiles: []*addon{a}}
	other := target{Kind: "movie", IMDb: "tt0000666"}

	if cards, err := a.streamsFor(t.Context(), movie); err != nil || !hasUsenetCard(cards) {
		t.Fatalf("before ban movie cards=%v err=%v", cards, err)
	}
	if cards, err := a.streamsFor(t.Context(), other); err != nil || !hasUsenetCard(cards) {
		t.Fatalf("before ban other cards=%v err=%v", cards, err)
	}
	ban, err := server.BanReleaseForTarget(context.Background(), ReleaseBanScope{Kind: "movie", IMDb: movie.IMDb}, release, "wrong audio")
	if err != nil {
		t.Fatal(err)
	}
	if cards, _ := a.streamsFor(t.Context(), movie); hasUsenetCard(cards) {
		t.Fatalf("banned release still listed for its title: %v", cards)
	}
	if cards, _ := a.streamsFor(t.Context(), other); !hasUsenetCard(cards) {
		t.Fatalf("scoped ban leaked to another title: %v", cards)
	}
	if err := server.UnbanRelease(context.Background(), ban.Key); err != nil {
		t.Fatal(err)
	}
	if cards, err := a.streamsFor(t.Context(), movie); err != nil || !hasUsenetCard(cards) {
		t.Fatalf("lifted ban did not restore release in same process: cards=%v err=%v", cards, err)
	}
}

func hasUsenetCard(cards []map[string]any) bool {
	for _, card := range cards {
		if u, _ := card["url"].(string); strings.Contains(u, "/usenet/") {
			return true
		}
	}
	return false
}

func TestReleaseBansAndUnbansAreIdempotentAndSurviveReload(t *testing.T) {
	t.Cleanup(func() { setReleaseBans(nil) })
	bans := &memoryBans{}
	server := &Server{bans: bans}
	const release = "Klaus.2019.NORDiC.1080p.WEB-DL-GRP"
	const variant = "Klaus 2019 DANiSH 1080p WEB-DL [SAMPLE]-GRP"
	first, err := server.BanRelease(context.Background(), release, "wrong language")
	if err != nil {
		t.Fatal(err)
	}
	second, err := server.BanRelease(context.Background(), variant, "wrong language")
	if err != nil {
		t.Fatal(err)
	}
	if first.Key != second.Key || len(bans.bans) != 1 || !releaseBanned(release) || !releaseBanned(variant) {
		t.Fatalf("repeat ban not idempotent: first=%+v second=%+v stored=%d", first, second, len(bans.bans))
	}
	// Simulate a fresh process re-reading the stored bans.
	setReleaseBans(nil)
	if releaseBanned(release) {
		t.Fatal("in-memory bans survived reset")
	}
	if err := server.reloadReleaseBans(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !releaseBanned(release) || !releaseBanned(variant) {
		t.Fatal("stored ban did not survive re-read")
	}
	for range 2 {
		if err := server.UnbanRelease(context.Background(), first.Key); err != nil {
			t.Fatalf("repeat unban: %v", err)
		}
	}
	if releaseBanned(release) || len(bans.bans) != 0 {
		t.Fatalf("ban remained after unban: stored=%+v", bans.bans)
	}
}
