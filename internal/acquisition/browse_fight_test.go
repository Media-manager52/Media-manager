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
