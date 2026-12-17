package newznab

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestProviderMediaFieldsAndNFO(t *testing.T) {
	body := []byte("General\nFormat : Matroska\nDuration : 1 h 42 min\nVideo\nFormat : HEVC\nAudio #1\nFormat : E-AC-3\nLanguage : English\nChannel(s) : 6 channels\nText #1\nFormat : UTF-8\nLanguage : Danish\nText #2\nLanguage : English\nMenu\nLanguage : German\n")
	fields := MediaInfoFields(body)
	facts := normalizeFacts(fields, time.Now())
	values := map[string][]string{}
	for _, f := range facts {
		if f.State != releases.FactObserved {
			t.Fatal(f)
		}
		values[f.Name] = f.Values
	}
	if len(values["subtitle_languages"]) != 2 || values["subtitle_languages"][0] != "da" || values["audio_languages"][0] != "en" || values["video_codec"][0] != "hevc" {
		t.Fatalf("wrong media fields: %v", values)
	}
	if got := MediaInfoFields([]byte("Movie.DANISH.NORDIC\nLanguage : Danish\n")); len(got) != 0 {
		t.Fatal("unscoped language became subtitle evidence", got)
	}
}
func TestProviderMediaAttributesRepeatedAndSeparate(t *testing.T) {
	o, err := ParseSearch([]byte(`<rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel><item><title>Movie.2025</title><guid>native-1</guid><newznab:attr name="video" value="HEVC"/><newznab:attr name="audio" value="E-AC-3"/><newznab:attr name="audiolanguage" value="Danish"/><newznab:attr name="subs" value="English"/><newznab:attr name="subs" value="Swedish"/></item></channel></rss>`), "", "movie", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range o[0].Facts {
		if f.Name == "subtitle_languages" {
			for _, v := range f.Values {
				if v == "da" {
					t.Fatal("Danish audio treated as Danish subtitles")
				}
			}
		}
	}
	if len(o[0].Fields) != 5 {
		t.Fatal("lost repeated attributes")
	}
}

// TestTreasureMapsMediaInfoAttributes uses the values treasure-maps sends with
// extended=1: MediaInfo codec IDs, cinema-cropped frame sizes, "fps" frame
// rates and a bare tmdb attribute.
func TestTreasureMapsMediaInfoAttributes(t *testing.T) {
	o, err := ParseSearch([]byte(`<rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel><item><title>Movie.2025.1080p.BluRay.x264-GRP</title><guid>native-1</guid>`+
		`<newznab:attr name="video" value="V_MPEG4/ISO/AVC"/><newznab:attr name="resolution" value="1920x800 2.4:1"/><newznab:attr name="framerate" value="23.976 fps"/>`+
		`<newznab:attr name="tmdb" value="10710"/></item></channel></rss>`), "", "movie", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	values := map[string][]string{}
	for _, f := range o[0].Facts {
		values[f.Name] = f.Values
	}
	want := map[string]string{"video_codec": "avc", "resolution": "1080p", "frame_rate": "23.976", "tmdb_id": "10710"}
	for name, value := range want {
		if len(values[name]) != 1 || values[name][0] != value {
			t.Errorf("%s=%v, want [%s]", name, values[name], value)
		}
	}
	for raw, codec := range map[string]string{"V_MPEGH/ISO/HEVC": "hevc", "V_AV1": "av1", "avc1": "avc", "hvc1": "hevc"} {
		if got := canonicalMediaValue("video_codec", raw); got != codec {
			t.Errorf("%s -> %s, want %s", raw, got, codec)
		}
	}
}

func TestDetailsRedundantMatchesOnlyMeasuredEndpoints(t *testing.T) {
	t.Parallel()
	for base, want := range map[string]bool{
		"https://drunkenslug.com/api":      true,
		"https://DRUNKENSLUG.com/api/":     true,
		"https://drunkenslug.com:443/api":  true,
		"https://nzbfinder.ws/api":         true,
		"https://api.nzbgeek.info/api":     true,
		"https://drunkenslug.com/api/v2":   false,
		"http://drunkenslug.com/api":       false,
		"https://drunkenslug.com.evil/api": false,
		"https://drunkenslug.com:8443/api": false,
		"https://api.msgnews.live/api":     false,
		"https://api.althub.co.za/api":     false,
		"https://ninjacentral.co.za/api":   false,
	} {
		if got := detailsRedundant(base); got != want {
			t.Errorf("%s: %v, want %v", base, got, want)
		}
	}
}

func TestInspectMediaSkipsRedundantDetailsWithoutRequest(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"https://drunkenslug.com/api", "https://nzbfinder.ws/api", "https://api.nzbgeek.info/api"} {
		transport := &recordingTransport{respond: func(request *http.Request) *http.Response {
			t.Fatalf("redundant details reached the transport: %s", request.URL)
			return nil
		}}
		scheduler := indexers.NewScheduler(1, nil)
		client, err := New(Config{IndexerID: "provider", BaseURL: base, APIKey: "test-key", Timeout: time.Second}, scheduler, transport)
		if err != nil {
			t.Fatal(err)
		}
		observation := releases.Observation{NativeGUID: "native-1", Title: "Example"}
		got, err := client.InspectMedia(context.Background(), observation)
		if err != nil || len(got.Fields) != 0 || len(transport.requests) != 0 {
			t.Fatalf("%s: err=%v fields=%d requests=%d", base, err, len(got.Fields), len(transport.requests))
		}
	}
}
