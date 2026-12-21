package stremio

import (
	"strings"
	"testing"
	"time"
)

func TestStreamLearningUsesIndependentLabels(t *testing.T) {
	var rows []StreamSample
	for i := range 32 {
		rows = append(rows, StreamSample{Indexer: "A", Title: "Film.1080p.BluRay-Solid", Readable: true, Known: true, Danish: true})
		rows = append(rows, StreamSample{Indexer: "B", Title: "Film.1080p.BluRay-Flaky", Readable: i < 20, Known: i < 20, DVOnly: i < 20})
		rows = append(rows, StreamSample{Indexer: "C", Title: "Film.1080p.BluRay-Unknown", Readable: true, Claim: []string{"da"}})
	}
	m := trainStreams(nil, rows)
	predict := func(group string) streamForecast {
		return m.predict(streamFeatures(StreamSample{Title: "Other.1080p.BluRay-" + group}, catalogSnapshotItem{}))
	}
	a, b := predict("Solid"), predict("Flaky")
	if a.Audio <= b.Audio || a.Readable <= b.Readable || a.Compatible <= b.Compatible || a.priority(true) <= b.priority(true) {
		t.Fatalf("expected a preference %v %v", a, b)
	}
	if m.precision["C"].N != 0 || m.rates["group/unknown"].N != 0 {
		t.Fatal("unknown became a language label")
	}
	if m.explore.N != 64 || m.explore.Hits != 32 {
		t.Fatal(m.explore)
	}
	u := &usenetService{}
	u.learning.model.Store(trainStreams(nil, []StreamSample{{Title: "Film.1080p-B", Readable: true, Known: true}}))
	if u.exploreAllowance() != 40 {
		t.Fatal("one observation changed the exploration budget")
	}
	u.learning.model.Store(&streamModel{explore: streamRate{N: 500}})
	if u.exploreAllowance() != 8 {
		t.Fatal("exploration floor lost")
	}
}

func TestSpeechClaimsAreNotMeasurements(t *testing.T) {
	for _, r := range []usenetRelease{
		{Title: "Film.DKDUB", Facts: append(measuredFacts(), releaseFact{Name: "language", Values: []string{"da"}, State: "observed"})},
		{Title: "Film.DKDUB", Facts: append(measuredFacts("da"), releaseFact{Name: "program_audio", Values: []string{"unknown"}, State: "observed"})},
	} {
		if playableDanish(r) || measuredDanishAudio(r) {
			t.Fatal("indirect claim qualified as programme audio")
		}
	}
}

func TestRecentDemandStaysWithinItsPhase(t *testing.T) {
	u := newPremeasureAddon(t, &premeasureMM{}, "en").usenet
	now := time.Now()
	for _, id := range []string{"hot", "new", "new"} {
		if err := u.appendPremeasureLine("first-lists.jsonl", firstListRecord{At: now, IMDb: id, FirstToday: true}, firstListsMaxBytes); err != nil {
			t.Fatal(err)
		}
	}
	films := []premeasureFilm{{ID: "cold", Phase: phaseHomeRows}, {ID: "hot", Phase: phaseHomeRows}, {ID: "new", Phase: phaseCatalog}}
	order := []int{0, 1, 2}
	u.prioritizeDemand(films, order, now)
	if order[0] != 1 || order[1] != 0 || order[2] != 2 {
		t.Fatal(order)
	}
}

func TestSelectionCountsOnlyResolvedForecasts(t *testing.T) {
	p := &streamForecast{Audio: 83}
	s := SelectionSummary{}
	s.count(selectionLog{Covered: true, Attempts: []premeasureAttempt{
		{Forecast: p, Result: attemptDanish, Explored: true, Grab: true},
		{Forecast: p, Result: attemptUnknownSpeech, UnknownCost: true},
		{Forecast: p, Result: attemptNotMeasured},
		{Forecast: p, Result: attemptNoDanish, Grab: true},
		{Result: attemptPreparedAgain},
	}})
	s.count(selectionLog{OnOpen: true, Attempts: []premeasureAttempt{{Grab: true}}})
	if s.Compared != 2 || s.Correct != 1 || s.Grabs != 2 || s.OpenGrabs != 1 || s.Covered != 1 || s.Attempts != 5 || s.Found != 1 || s.UnknownCost != 1 {
		t.Fatal(s)
	}
}

func TestRankingComparisonOnlySamplesDisagreements(t *testing.T) {
	best := premeasureCandidate{id: idDanish, entry: streamEntry{release: usenetRelease{Title: "A"}}}
	old := premeasureCandidate{id: idTag, entry: streamEntry{release: usenetRelease{Title: "B"}}}
	if c := compareChoices(best, best, true, nil); c.comparison != nil {
		t.Fatal("no disagreement")
	}
	if c := compareChoices(best, old, false, nil); c.id != idDanish || c.comparison.Chance != 100 {
		t.Fatal(c)
	}
	controls := 0
	for i := range 10 {
		c := compareChoices(best, old, true, func(n int) int { return i })
		if c.id == idTag {
			controls++
			if !c.comparison.Control || c.comparison.Chance != 10 {
				t.Fatal(c)
			}
		} else if c.id != idDanish || c.comparison.Control || c.comparison.Chance != 90 {
			t.Fatal(c)
		}
	}
	if controls != 1 {
		t.Fatal(controls)
	}
}
func TestUnknownAudioRemainsNeutral(t *testing.T) {
	row := StreamSample{Title: "Film.2019.1080p.WEB-DL-G"}
	base := streamFeatures(row, catalogSnapshotItem{})
	row.Claim = []string{"und"}
	if got := streamFeatures(row, catalogSnapshotItem{}); got.prior != base.prior || got.reason != base.reason {
		t.Fatal(got)
	}
	r := usenetRelease{Facts: append(measuredFacts("da"), releaseFact{Name: "pack_languages", State: "observed", Values: []string{"inherited"}})}
	card := streamCard{release: r, kids: true}
	if strings.Contains(card.name(), confirmedSpeech) || !strings.Contains(card.text(), "Sprog fra sæsonpakken") {
		t.Fatal(card.name(), card.text())
	}
}

func TestKidsTrainingIgnoresUnknownAdultTitlesForExploreAndPlainAudio(t *testing.T) {
	kidsSnap := &catalogSnapshot{
		byID: map[string]catalogSnapshotItem{
			"tt0000001": {ID: "tt0000001", Language: "en"},
		},
	}
	rows := []StreamSample{
		// Adult originally-Danish title absent from the kids snapshot.
		{ID: "tt9999999", Indexer: "A", Title: "En.Chance.Til.2014.1080p.BluRay-GRP", Readable: true, Known: true, Danish: true},
		// Kids English-original title present in the kids snapshot.
		{ID: "tt0000001", Indexer: "A", Title: "Kids.Movie.2020.1080p.BluRay-GRP", Readable: true, Known: true, Danish: false},
	}
	m := trainStreams(kidsSnap, rows)
	if m.explore.N != 1 || m.explore.Hits != 0 {
		t.Fatalf("adult title contaminated kids explore model: %+v", m.explore)
	}
	if r := m.rates["hint/plain"]; r.N != 1 || r.Hits != 0 {
		t.Fatalf("adult title contaminated kids plain audio rate: %+v", r)
	}
	if r := m.rates["read/hint/plain"]; r.N != 2 {
		t.Fatalf("readability should still learn across profiles: %+v", r)
	}
}
