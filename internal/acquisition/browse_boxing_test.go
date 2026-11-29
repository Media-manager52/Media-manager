package acquisition

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestBoxingCardQueryAndMatches(t *testing.T) {
	in := BrowseInput{Kind: catalog.KindMovie, Event: "boxing:2026-10-31", Title: "Canelo Álvarez vs. Christian Mbilli", Year: 2026}
	if !in.Valid() {
		t.Fatal("boxing fight rejected")
	}
	card, ok := parseBoxingCard(in)
	if !ok || card.query() != "alvarez mbilli" {
		t.Fatalf("card=%+v ok=%v", card, ok)
	}
	year := uint16(2026)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: in.Title, Year: &year}
	for title, want := range map[string]bool{
		"Boxing.2026.10.31.Canelo.Alvarez.vs.Christian.Mbilli.1080p.WEB.h264-VERUM":   true,
		"Boxing.2026.11.01.Canelo.Alvarez.vs.Christian.Mbilli.720p.WEB.h264-VERUM":    true,
		"Canelo.Alvarez.vs.Christian.Mbilli.2026.1080p.NF.WEB-DL.DDP5.1.H.264-GRP":    true,
		"DAZN.Boxing.Alvarez.vs.Mbilli.2026.1080p.WEB.h264-GRP":                       true,
		"Boxing.2025.05.03.Canelo.Alvarez.vs.William.Scull.1080p.WEB.h264-VERUM":      false,
		"Boxing.2026.10.31.Canelo.Alvarez.vs.Christian.Mbilli.Press.Conference.1080p": false,
		"Zuffa.Boxing.13.Canelo.Alvarez.vs.Christian.Mbilli.1080p.WEB.h264-GRP":       true,
		"Divorce.Court.S20E01.Alvarez.vs.Mbilli.1080p.HULU.WEB-DL.AAC2.0.H.264-QOQ":   false,
		"Canelo.Alvarez.Mbilli.Highlights.2026.1080p":                                 false,
		"Boxing.2024.09.14.Canelo.Alvarez.vs.Edgar.Berlanga.1080p":                    false,
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, in); got != want {
			t.Errorf("%s: match=%v want=%v", title, got, want)
		}
	}
	for name, bad := range map[string]BrowseInput{
		"no vs":      {Kind: catalog.KindMovie, Event: "boxing:2026-10-31", Title: "Canelo Night", Year: 2026},
		"series":     {Kind: catalog.KindSeries, Event: "boxing:2026-10-31", Title: "A vs. B", Year: 2026, Season: 1, Episode: 1},
		"same names": {Kind: catalog.KindMovie, Event: "boxing:2026-10-31", Title: "Smith vs. Smith", Year: 2026},
	} {
		if bad.Valid() {
			t.Errorf("%s: accepted", name)
		}
	}
}
