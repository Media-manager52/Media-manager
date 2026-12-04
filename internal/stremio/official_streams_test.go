package stremio

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestOfficialEpisodeSourceRespectsEpisodeAndProfile(t *testing.T) {
	main, _ := newTestAddon(t, &fakeMM{}, t.TempDir())
	kids, _ := newKidsAddon(t)
	for _, tc := range []struct {
		name, base, path string
		want             []string
	}{
		{"TMDB premiere and IMDb premiere", main.URL, "/stream/series/tt7350428:2:1.json", []string{"tmf7_uczXR8", "J2OUmUkBJeA"}},
		{"second slot", main.URL, "/stream/series/tt7350428:2:2.json", []string{"J2OUmUkBJeA", "fJbioTBP2fU"}},
		{"sixth slot", main.URL, "/stream/series/tt7350428:2:6.json", []string{"gzWCaYxIo6U", "tmf7_uczXR8"}},
		{"outside playlist", main.URL, "/stream/series/tt7350428:2:7.json", nil},
		{"other season", main.URL, "/stream/series/tt7350428:1:1.json", nil},
		{"outside kids catalog", kids.URL, "/stream/series/tt7350428:2:1.json", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := get(t, tc.base+"/"+testToken+tc.path)
			var payload struct {
				Streams []struct {
					YouTubeID string `json:"ytId"`
					External  string `json:"externalUrl"`
				}
			}
			if err := json.Unmarshal([]byte(body), &payload); err != nil || resp.StatusCode != 200 {
				t.Fatalf("stream response %d: %s", resp.StatusCode, body)
			}
			var native, external []string
			for _, stream := range payload.Streams {
				if stream.YouTubeID != "" && stream.External == "" {
					native = append(native, stream.YouTubeID)
				}
				if id, ok := strings.CutPrefix(stream.External, "https://www.youtube.com/watch?v="); ok {
					external = append(external, id)
				}
			}
			if !reflect.DeepEqual(native, tc.want) || !reflect.DeepEqual(external, tc.want) {
				t.Fatalf("official episode choices: native=%v external=%v, want both %v", native, external, tc.want)
			}
		})
	}
}

func TestExplicitTMDBSeason2UsesOnlyItsMatchingGuest(t *testing.T) {
	episode := target{Kind: "series", IMDb: "tt7350428", Season: 2, Episode: 1}
	streams := officialStreams(episode, true)
	if len(streams) != 2 || streams[0]["ytId"] != "tmf7_uczXR8" || streams[1]["externalUrl"] != "https://www.youtube.com/watch?v=tmf7_uczXR8" {
		t.Fatalf("TMDB episode 1 should have only Metta World Peace: %v", streams)
	}
}
