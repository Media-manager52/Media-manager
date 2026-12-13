package acquisition

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestFightCardQueryAndMatches(t *testing.T) {
	year := uint16(2025)
	for _, tc := range []struct {
		title, query string
		matches      map[string]bool
	}{
		{"UFC 322: Della Maddalena vs. Makhachev", "UFC 322", map[string]bool{
			"UFC.322.PPV.Jack.Della.Maddalena.vs.Islam.Makhachev.1080p.WEB.h264-Star": true,
			"UFC.322.Della.Maddalena.vs.Makhachev.1080p.WEB-DL.H264-FBB":              true,
			"UFC.322.Prelims.1080p.WEB.H264-RBB":                                      true,
			"UFC.322.Early.Prelims.720p.WEB.H264-RBB":                                 true,
			"UFC.322.Embedded-Vlog.Series-Episode.6.1080p.WEB.h264-Star":              false,
			"UFC.322.Press.Conference.1080p.WEB.h264-Star":                            false,
			"UFC.3220.Something.1080p":                                                false,
			"UFC.Fight.Night.322.Someone.vs.Other.1080p.WEB-FBB":                      false,
			"UFC.32.1080p.WEB-FBB":                                                    false,
		}},
		{"UFC Fight Night: Cortes-Acosta vs. Walker", "UFC Fight Night acosta walker", map[string]bool{
			"UFC.Fight.Night.293.Cortes-Acosta.vs.Walker.WEB-DL.H264-FBB":      true,
			"UFC.Fight.Night.293.Cortes-Acosta.vs.Walker.Prelims.WEB.H264-RBB": true,
			"UFC.Fight.Night.Cortes.Acosta.vs.Walker.1080p.WEB.h264-GRP":       true,
			"UFC.Fight.Night.294.Prochazka.vs.Stirling.WEB-DL.H.264-FBB":       false,
			"UFC.Fight.Night.293.Pre-Show.HDTV.H264-RBB":                       false,
			"UFC.293.Cortes-Acosta.vs.Walker.WEB-DL.H264-FBB":                  false,
		}},
		{"UFC Fight Night: Procházka vs. Stirling", "UFC Fight Night prochazka stirling", map[string]bool{
			"UFC.Fight.Night.294.Prochazka.vs.Stirling.WEB-DL.H.264-FBB": true,
			"UFC.Fight.Night.Procházka.vs.Stirling.1080p.WEB.h264-GRP":   true,
		}},
		{"UFC Fight Night: Rosas Jr. vs. Barcelos", "UFC Fight Night rosas barcelos", map[string]bool{
			"UFC.Fight.Night.291.Rosas.Jr.vs.Barcelos.1080p.WEB.h264-GRP": true,
		}},
		{"UFC on ESPN: Taira vs. Park", "UFC taira park", map[string]bool{
			"UFC.on.ESPN.70.Taira.vs.Park.1080p.WEB.h264-GRP":         true,
			"UFC.Fight.Night.Taira.vs.Park.Prelims.720p.WEB.h264-GRP": true,
			"UFC.on.ABC.9.Taira.vs.Park.1080p.WEB.h264-GRP":           false,
			"UFC.322.Taira.vs.Park.1080p.WEB.h264-GRP":                false,
		}},
		{"UFC Freedom 250", "UFC freedom 250", map[string]bool{
			"UFC.Freedom.250.Topuria.vs.Gaethje.PPV.1080p.WEB.h264-TRUMP": true,
			"UFC.Freedom.250.Lewis.vs.Hokit.1080p.x264.AAC-SOk":           true,
			"UFC.Freedom.25.Topuria.vs.Gaethje.1080p":                     false,
			"UFC.334.Gane.vs.Hokit.1080p.WEB-DL":                          false,
		}},
		{"UFC: Fight Night 7", "UFC Fight Night 7", map[string]bool{
			"UFC.Fight.Night.7.DVDRip.x264-GRP":  true,
			"UFC.Fight.Night.70.DVDRip.x264-GRP": false,
		}},
	} {
		card, ok := parseFightCard(tc.title)
		if !ok || card.query() != tc.query {
			t.Fatalf("%s: ok=%v query=%q", tc.title, ok, card.query())
		}
		media := catalog.MediaItem{Kind: catalog.KindMovie, Title: tc.title, Year: &year}
		in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt38943063", Title: tc.title, Year: 2025}
		for release, want := range tc.matches {
			o := releases.InferTitleFacts(releases.Observation{Title: release}, time.Now())
			if got := browseMatches(o, media, in); got != want {
				t.Errorf("%s / %s: match=%v want=%v", tc.title, release, got, want)
			}
		}
	}
	for _, title := range []string{"UFC Fight Night", "WWE Crown Jewel 2026", "The UFC Story"} {
		if _, ok := parseFightCard(title); ok {
			t.Errorf("%s parsed as a card", title)
		}
	}
}

func TestSportsExtrasKeepFullShowsWithTheirPreShow(t *testing.T) {
	for title, extra := range map[string]bool{
		"AEW.Revolution.2026.Zero.Hour.1080p.WEB.h264-TRILLERtV":      true,
		"AEW.Revolution.2026.PPV.with.Zero.Hour.1080p.WEB.h264-MyAEW": false,
		"AEW.Revolution.2026.Buy.In.720p.WEB.h264-GRP":                true,
		"WWE.Crown.Jewel.2026.Kickoff.1080p.WEB.h264-HEEL":            true,
		"WWE.Crown.Jewel.2026.1080p.WEB.h264-HEEL":                    false,
		"UFC.322.Early.Prelims.720p.WEB.H264-RBB":                     false,
		"UFC.Fight.Night.293.Preliminary.HDTV.H264-RBB":               false,
		"UFC.322.Ceremonial.Weigh-Ins.1080p.WEB.h264-Star":            true,
	} {
		if got := sportsExtra(title); got != extra {
			t.Errorf("%s: extra=%v want=%v", title, got, extra)
		}
	}
}

func TestBrowseRejectsFullDiscReleases(t *testing.T) {
	for _, title := range []string{
		"Bora.Bora.2011.DANiSH.DVDR.PAL-FX",
		"Some.Movie.2024.COMPLETE.BLURAY-GRP",
		"Some.Movie.2024.NTSC.DVD9-GRP",
		"Some.Movie.2024.BDMV-GRP",
	} {
		if !releases.FullDiscRelease(title) {
			t.Errorf("expected full disc release %q to be rejected by browse", title)
		}
	}
	for _, title := range []string{
		"Bora.Bora.2011.DANiSH.1080p.WEB-DL.H.264-GRP",
		"Some.Movie.2024.1080p.BluRay.REMUX.AVC-GRP",
		"Some.Movie.2024.DVDRip.x264-GRP",
	} {
		if releases.FullDiscRelease(title) {
			t.Errorf("expected playable release %q to stay allowed in browse", title)
		}
	}
}

func TestBrowseInputAcceptsEventIdentityOnlyForSportsEvents(t *testing.T) {
	night := BrowseInput{Kind: catalog.KindMovie, Event: "ufc:2026-11-21", Title: "UFC Fight Night: Procházka vs. Stirling", Year: 2026}
	if !night.Valid() {
		t.Fatal("a Fight Night with an event id was rejected")
	}
	if special := (BrowseInput{Kind: catalog.KindMovie, Event: "ufc:2026-06-14", Title: "UFC Freedom 250", Year: 2026}); !special.Valid() {
		t.Fatal("a UFC event without a card number was rejected")
	}
	if night.identities() != nil || night.identityKey() != "event:ufc:2026-11-21" {
		t.Fatalf("identities = %v, key = %q", night.identities(), night.identityKey())
	}
	for name, in := range map[string]BrowseInput{
		"not a sports event": {Kind: catalog.KindMovie, Event: "ufc:2026-11-21", Title: "Some Movie", Year: 2026},
		"series":             {Kind: catalog.KindSeries, Event: "ufc:2026-11-21", Title: "UFC 334", Year: 2026, Season: 1, Episode: 1},
		"bad id":             {Kind: catalog.KindMovie, Event: "ufc:latest", Title: "UFC 334", Year: 2026},
		"with imdb":          {Kind: catalog.KindMovie, Event: "ufc:2026-11-21", IMDb: "tt47660488", Title: "UFC 334", Year: 2026},
	} {
		if in.Valid() {
			t.Errorf("%s: accepted", name)
		}
	}
}
