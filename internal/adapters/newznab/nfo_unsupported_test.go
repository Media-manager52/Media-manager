package newznab

import (
	"context"
	"errors"
	"io"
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
		{"https://api.nzbgeek.info/api", false},
		{"https://API.NZBGeek.INFO/api/", false},
		{"https://api.nzbgeek.info:443/api", false},
		{"https://nzbgeek.info/api", true},
		{"https://api.nzbgeek.info/api/v2", true},
		{"https://api.nzbgeek.info.evil/api", true},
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

func TestNZBgeekNFOIsSkippedWithoutRequestsOrBudget(t *testing.T) {
	t.Parallel()
	transport := &recordingTransport{respond: func(request *http.Request) *http.Response {
		t.Fatal("unsupported NFO reached the transport")
		return nil
	}}
	scheduler := indexers.NewScheduler(1, nil)
	client, err := New(Config{IndexerID: "nzbgeek", BaseURL: "https://api.nzbgeek.info/api", APIKey: "test-key", Timeout: time.Second}, scheduler, transport)
	if err != nil {
		t.Fatal(err)
	}
	observation := releases.Observation{NativeGUID: "native-1", Fields: []releases.RawField{{Name: "info", Value: "https://api.nzbgeek.info/api?t=getnfo&id=native-1&raw=1"}, {Name: "nfo", Value: "1"}}}
	if client.AdvertisesNFO(observation) {
		t.Fatal("NZBgeek's unsupported getnfo must not be advertised")
	}
	if _, err := client.InspectAdvertisedNFO(context.Background(), observation); !errors.Is(err, ErrNFOUnavailable) {
		t.Fatalf("direct inspection must also skip: %v", err)
	}
	if len(transport.requests) != 0 {
		t.Fatalf("skipped NFO spent %d requests", len(transport.requests))
	}
}

func TestStreamingBackgroundNFOProvidersMatchOnlyVerifiedEndpoints(t *testing.T) {
	t.Parallel()
	for base, want := range map[string]bool{
		"https://api.omgwtfnzbs.org/api":    true,
		"https://api.althub.co.za/api":      true,
		"https://ninjacentral.co.za/api":    true,
		"https://drunkenslug.com/api":       true,
		"https://api.msgnews.live/api":      false,
		"https://nzbfinder.ws/api":          false,
		"https://api.nzbgeek.info/api":      false,
		"https://treasure-maps.com/api":     false,
		"https://api.althub.co.za/api/v2":   false,
		"http://api.althub.co.za/api":       false,
		"https://api.althub.co.za.evil/api": false,
	} {
		client, err := New(Config{IndexerID: "provider", BaseURL: base, APIKey: "test-key", AllowHTTP: true, Timeout: time.Second}, indexers.NewScheduler(1, nil), http.DefaultTransport)
		if err != nil {
			t.Fatal(err)
		}
		if got := client.FetchesNFOInBackground(); got != want {
			t.Errorf("%s: %v, want %v", base, got, want)
		}
	}
}

func TestDrunkenSlugInspectMediaSkipsDetailsButStillUsesInfoNFO(t *testing.T) {
	t.Parallel()
	const reviewID = "0123456789abcdef0123456789abcdef01234567"
	var requests []string
	transport := &recordingTransport{respond: func(request *http.Request) *http.Response {
		requests = append(requests, request.URL.Query().Get("t"))
		if request.URL.Query().Get("t") != "info" || request.URL.Query().Get("id") != reviewID {
			t.Fatalf("unexpected request: %s", request.URL)
		}
		body := "<br />\n  ▓▓  FORMAT.......: .mkv  ▓▓<br />\n       SUBTiTLES....: DA, EN<br />"
		header := http.Header{"Content-Type": []string{"text/html"}}
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: request}
	}}
	scheduler := indexers.NewScheduler(1, nil)
	client, err := New(Config{IndexerID: "drunkenslug", BaseURL: "https://drunkenslug.com/api", APIKey: "test-key", Timeout: time.Second}, scheduler, transport)
	if err != nil {
		t.Fatal(err)
	}
	observation := releases.Observation{
		NativeGUID: reviewID,
		Title:      "Example.2026.1080p.WEB",
		Fields: []releases.RawField{{
			Name:  "info",
			Value: "https://drunkenslug.com/api?t=info&id=" + reviewID,
		}},
	}
	observation, err = client.InspectMedia(context.Background(), observation)
	if err != nil || len(requests) != 0 {
		t.Fatalf("details must be skipped: err=%v requests=%v", err, requests)
	}
	observation, err = client.InspectNFO(context.Background(), observation)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0] != "info" {
		t.Fatalf("requests=%v, want only info", requests)
	}
	found := false
	for _, fact := range observation.Facts {
		if fact.Name == "subtitle_languages" && len(fact.Values) == 2 && fact.Values[0] == "da" && fact.Values[1] == "en" {
			found = true
		}
	}
	if !found {
		t.Fatalf("NFO language evidence missing: %+v", observation.Facts)
	}
}
