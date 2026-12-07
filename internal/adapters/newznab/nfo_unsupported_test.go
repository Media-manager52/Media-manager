package newznab

import (
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestTreasureMapsNFOIsSkippedWithoutRequestsOrBudgetButNZBStillWorks(t *testing.T) {
	t.Parallel()
	info := releases.RawField{Name: "info", Value: "https://treasure-maps.com/api?t=getnfo&id=" + treasureMapsReleaseID + "&raw=1"}
	flag := releases.RawField{Name: "nfo", Value: "1"}
	for _, fields := range [][]releases.RawField{{info}, {flag}, {info, flag}} {
		transport := &recordingTransport{respond: func(request *http.Request) *http.Response {
			if request.URL.Host != "file.treasure-maps.com" {
				t.Fatal("optional NFO must not reach the transport")
			}
			return textResponse(request, http.StatusOK, redirectTestNZB, http.Header{"Content-Type": []string{"application/x-nzb"}})
		}}
		client := treasureMapsTestClient(t, transport)
		observation := releases.Observation{NativeGUID: treasureMapsReleaseID, Fields: fields}
		before := client.scheduler.Snapshot(client.config.IndexerID)
		if client.AdvertisesNFO(observation) {
			t.Fatal("known unsupported NFO must not be advertised to acquisition")
		}
		if _, err := client.InspectAdvertisedNFO(context.Background(), observation); !errors.Is(err, ErrNFOUnavailable) {
			t.Fatalf("direct inspection must also skip: %v", err)
		}
		if len(transport.requests) != 0 || !reflect.DeepEqual(before, client.scheduler.Snapshot(client.config.IndexerID)) {
			t.Fatal("skipped NFO spent a request, pacing or budget")
		}
		pack, err := client.GetNZBPackageFromLocatorGuarded(context.Background(), treasureMapsReleaseID, "native:"+treasureMapsReleaseID, nil)
		if err != nil || len(pack.Body) == 0 || len(transport.requests) != 1 {
			t.Fatalf("normal bounded NZB retrieval must remain available: requests=%d error=%v", len(transport.requests), err)
		}
	}
}

func TestNFOCompatibilityExceptionOnlyForVerifiedEndpoint(t *testing.T) {
	t.Parallel()
	for _, check := range []struct {
		base string
		want bool
	}{
		{"https://treasure-maps.com/api", false},
		{"https://TREASURE-MAPS.COM/api/", false},
		{"https://treasure-maps.com:443/api", false},
		{"https://abnzb.com/api", true},
		{"https://drunkenslug.com/api", true},
		{"https://www.treasure-maps.com/api", true},
		{"https://file.treasure-maps.com/api", true},
		{"https://treasure-maps.com.evil.example/api", true},
		{"https://treasure-maps.com:8443/api", true},
		{"http://treasure-maps.com/api", true},
		{"https://treasure-maps.com/api/v2", true},
	} {
		observation := releases.Observation{NativeGUID: treasureMapsReleaseID, Fields: []releases.RawField{{Name: "info", Value: check.base + "?t=getnfo&id=" + treasureMapsReleaseID}}}
		_, _, ok := AdvertisedNFOFunction(observation, check.base)
		if ok != check.want {
			t.Errorf("%s: advertised=%v, want=%v", check.base, ok, check.want)
		}
	}
}

func TestOmgwtfnzbsServesNFOWithoutAdvertisingIt(t *testing.T) {
	t.Parallel()
	for _, check := range []struct {
		base string
		want bool
	}{
		{"https://api.omgwtfnzbs.org/api", true},
		{"https://API.OMGWTFNZBS.ORG/api/", true},
		{"https://api.omgwtfnzbs.org:443/api", true},
		{"http://api.omgwtfnzbs.org/api", false},
		{"https://omgwtfnzbs.org/api", false},
		{"https://api.omgwtfnzbs.org.evil.example/api", false},
		{"https://api.omgwtfnzbs.org/api/v2", false},
		{"https://abnzb.com/api", false},
	} {
		if got := servesUnadvertisedNFO(check.base); got != check.want {
			t.Errorf("%s: %v, want %v", check.base, got, check.want)
		}
	}
	client, err := New(Config{IndexerID: "omg", BaseURL: "https://api.omgwtfnzbs.org/api", APIKey: "key", Timeout: time.Second}, indexers.NewScheduler(1, nil), http.DefaultTransport)
	if err != nil {
		t.Fatal(err)
	}
	if !client.AdvertisesNFO(releases.Observation{NativeGUID: "KYqXlQ"}) {
		t.Fatal("an omgwtfnzbs release has an NFO although its search item names none")
	}
}

func TestSceneNFOAudioLinesNameAudioLanguages(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/omgwtfnzbs_getnfo.html")
	if err != nil {
		t.Fatal(err)
	}
	audio, subtitles := []string{}, map[string]bool{}
	for _, f := range MediaInfoFields(body) {
		switch f.Name {
		case "audiolanguage":
			audio = append(audio, f.Value)
		case "subtitles":
			subtitles[f.Value] = true
		}
	}
	if strings.Join(audio, ",") != "de,en" || len(subtitles) != 2 || !subtitles["de"] || !subtitles["en"] {
		t.Fatalf("audio=%v subtitles=%v", audio, subtitles)
	}
	for line, want := range map[string]string{
		"AUDIO......: English DD5.1":                            "en",
		"AUDiO......: DD5.1 English":                            "",
		"Audio: Dolby Digital 5.1":                              "",
		"AUDIO.......: Danish AAC 2.0":                          "da",
		"AUDiO......: HE-AAC 5.1":                               "",
		"AUDIO......: PL2":                                      "",
		"AUDIO......: GER/ENG DTS":                              "de,en",
		"&#9553; AUDiO...: English DD5.1 &#9553;":               "en",
		"<pre>\n=== AUDIO ===\nAUDIO.....: Swedish AC3\n</pre>": "sv",
	} {
		got := ""
		for _, f := range MediaInfoFields([]byte(line)) {
			if f.Name == "audiolanguage" {
				got = strings.TrimPrefix(got+","+f.Value, ",")
			}
		}
		if got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}
