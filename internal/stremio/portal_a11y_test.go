package stremio

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// portalA11yFixtures returns the fixed Min side views the browser axe tests
// load. They keep the checked-in HTML fixtures in sync with portalPage.
func portalA11yFixtures() map[string]portalView {
	base := func() portalView {
		return portalView{
			Name:               "Liv",
			Profile:            "Voksen",
			ManifestURL:        "https://stremio.example.test/liv-token/manifest.json",
			PortalURL:          "https://stremio.example.test/liv-token/min-side",
			CollectionsURL:     "https://stremio.example.test/liv-token/collections.json",
			StremioURL:         template.URL("stremio://stremio.example.test/liv-token/manifest.json"),
			QR:                 template.HTML(`<svg role="img" aria-label="QR-kode med din adresse" viewBox="-2 -2 14 14" xmlns="http://www.w3.org/2000/svg" shape-rendering="crispEdges"><path fill="#000" d="M0 0h1v1h-1z"/></svg>`),
			Device:             DeviceHD,
			DolbyVision:        DolbyVisionNo,
			Language:           LanguageAny,
			DeviceHint:         deviceHint(DeviceHD),
			DolbyVisionHint:    dolbyVisionHint(DolbyVisionNo),
			LanguageHint:       languageHint(LanguageAny),
			Devices:            portalDevices,
			DolbyVisionChoices: portalDolbyVision,
			Languages:          portalLanguages,
			MaxStreams:         2,
			HistoryDays:        portalHistoryDays,
			CanReport:          true,
			Categories:         supportCategories,
			CanList:            true,
			List: []portalTitle{{
				IMDb: "tt2294629", Title: "Frost", Detail: "film · 2013", Saved: true,
			}},
		}
	}

	empty := base()
	empty.Week = &portalWeek{Watched: "0 min"}
	empty.History = &portalHistory{}

	history := base()
	history.Week = &portalWeek{Watched: "2 t 30 min", Titles: []portalWeekTitle{
		{Title: "Frost", Count: "2 gange"},
		{Title: "Bluey", Count: "1 gang"},
	}}
	items := make([]portalHistoryItem, 0, 7)
	for i, title := range []string{"Frost", "Bluey", "Barnaby", "Rasmus Klump", "Bamse", "Pettson", "Findus"} {
		items = append(items, portalHistoryItem{
			ID: "rec-" + string(rune('1'+i)), Title: title, Detail: "(2013)",
			Progress: "1 t 10 min af 1 t 58 min", When: "i dag",
		})
	}
	history.History = &portalHistory{Items: items[:5], More: items[5:]}
	history.Watches = []portalWatch{
		{ID: "rec-1", Title: "Frost", Detail: "(2013)", When: "i dag", Done: true},
		{ID: "rec-2", Title: "Bluey", Detail: "sæson 2, afsnit 3", When: "i går"},
	}
	history.Continue = []portalContinue{{
		Title: "Bluey", Detail: "sæson 2, afsnit 3", Progress: "8 min af 20 min",
	}}
	history.Cases = []portalCase{{
		Title: "Frost", Category: "Mangler dansk tale", When: "i går", Reply: "Rettet nu", Resolved: true,
	}}

	playing := base()
	playing.Week = &portalWeek{Watched: "8 min", Titles: []portalWeekTitle{
		{Title: "Bluey", Count: "1 gang"},
	}}
	playing.History = &portalHistory{Items: []portalHistoryItem{{
		ID: "live-1", Title: "Bluey", Detail: "sæson 2, afsnit 3", Progress: "8 min af 20 min", When: "i dag",
	}}}
	playing.Watches = []portalWatch{{
		ID: "live-1", Title: "Bluey", Detail: "sæson 2, afsnit 3", When: "i dag",
	}}
	playing.Continue = []portalContinue{{
		Title: "Bluey", Detail: "sæson 2, afsnit 3", Progress: "8 min af 20 min",
	}}

	streams := base()
	streams.Week = &portalWeek{Watched: "8 min"}
	streams.History = &portalHistory{}
	streams.Streams = []portalStream{
		{ID: "live-1", Title: "Bluey", Device: "Nuvio", Playing: "I gang i 8 min"},
		{ID: "live-2", Title: "Ukendt titel", Device: "Ukendt enhed", Playing: "I gang i under 1 min"},
	}
	streams.StreamUsage = "2 af 2 i brug"

	return map[string]portalView{"empty": empty, "history": history, "playing": playing, "streams": streams}
}

func renderPortalFixture(t *testing.T, view portalView) string {
	t.Helper()
	var buffer bytes.Buffer
	if err := portalPage.Execute(&buffer, view); err != nil {
		t.Fatal(err)
	}
	return buffer.String()
}

func TestPortalA11yFixturesMatchTemplate(t *testing.T) {
	for name, view := range portalA11yFixtures() {
		path := filepath.Join("..", "..", "web", "tests", "fixtures", "min-side", name+".html")
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := renderPortalFixture(t, view); got != string(want) {
			t.Fatalf("%s: fixture is stale; regenerate it from portalPage (%d bytes rendered, %d bytes on disk)", name, len(got), len(want))
		}
	}
}

func TestPortalInstallCardHiddenWithoutPersonalAddress(t *testing.T) {
	view := portalA11yFixtures()["empty"]
	view.ManifestURL, view.PortalURL, view.CollectionsURL, view.StremioURL, view.QR = "", "", "", "", ""
	page := renderPortalFixture(t, view)
	for _, unwanted := range []string{"Sådan kommer du i gang", "Kopiér", "Åbn i Stremio", "Din addon-adresse", "Din Min side-adresse"} {
		if strings.Contains(page, unwanted) {
			t.Fatalf("page without personal address contains %q", unwanted)
		}
	}
}
