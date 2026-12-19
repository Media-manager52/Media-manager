package stremio

import (
	"fmt"
	"time"
)

// A bounded profile-local audit trail keeps the forecast made before each
// decision separate from the result. No paths, opaque tokens or viewer IDs.
type selectionLog struct {
	At       time.Time           `json:"at"`
	Title    string              `json:"title"`
	OnOpen   bool                `json:"on_open,omitempty"`
	Covered  bool                `json:"covered,omitempty"`
	Attempts []premeasureAttempt `json:"attempts,omitempty"`
	Skipped  []selectionSkip     `json:"skipped,omitempty"`
	Reason   string              `json:"reason,omitempty"`
}

type selectionSkip struct {
	Release string `json:"release"`
	Reason  string `json:"reason"`
}

const decisionFile = "selection.jsonl"

func (u *usenetService) recordOpenMeasurement(info choiceInfo, cost *measurementCost, err error) {
	a := premeasureAttempt{Release: info.title, Indexer: info.indexer, Result: "Klargjort ved åbning"}
	if !info.measured {
		a.Forecast = &info.forecast
	}
	if err != nil {
		a.Result = "Kunne ikke klargøres ved åbning"
	}
	cost.record(&a)
	u.logDecision(selectionLog{At: time.Now().UTC(), Title: info.displayTitle, OnOpen: true, Attempts: []premeasureAttempt{a}})
}

func (u *usenetService) logDecision(d selectionLog) {
	if u.a.cfg.UsenetStateDir == "" {
		return
	}
	if err := u.appendPremeasureLine(decisionFile, d, firstListsMaxBytes); err != nil {
		logf("could not save selection details: %v", err)
	}
}

func (u *usenetService) recordSelection(film premeasureFilm, entries []streamEntry, result premeasureResult) {
	if len(result.Attempts) == 0 && (!result.Checked.IsZero() || coveredOutcome(result.Outcome) || len(entries) == 0) {
		return
	}
	d := selectionLog{At: time.Now().UTC(), Title: film.Name, Attempts: result.Attempts, Covered: result.Outcome == premeasureCovered, Reason: result.Reason}
	if film.Kind == "series" {
		t := film.target()
		d.Title += fmt.Sprintf(" S%02dE%02d", t.Season, t.Episode)
	}
	tried := map[string]bool{}
	for _, a := range result.Attempts {
		tried[normalizeReleaseTitle(a.Release)] = true
	}
	for _, entry := range entries {
		if len(d.Skipped) >= 5 {
			break
		}
		r := entry.release
		if tried[normalizeReleaseTitle(r.Title)] {
			continue
		}
		why := "Lavere prioritet ved denne søgning"
		switch {
		case skipMeasuring(r.Indexer):
			why = "Indexeren er friholdt fra baggrundsmåling"
		case isPackEntry(entry):
			why = "Hel seriepakke"
		case r.Unreadable:
			why = "Filen kunne ikke læses ved seneste måling"
		case needsDolbyVision(r):
			why = "Kræver Dolby Vision-tv"
		case u.a.cfg.KidsMode && isMeasured(r) && !measuredDanishAudio(r):
			why = "Dansk programlyd er ikke bekræftet"
		case !r.Cached && u.grabsReserved(r.Indexer):
			why = "Grabs gemt til seerne"
		case u.a.cfg.KidsMode && foreignSpeechTag.MatchString(r.Title) && !hasDanishAudio(r):
			why = "Navnet peger på et andet sprog"
		case d.Covered:
			why = "En brugbar udgave blev fundet først"
		case result.Limited:
			why = "Udsat til næste kørsel"
		case u.a.cfg.KidsMode && premeasureTier(r, film.Language == "da") == 0:
			why = "Ingen tydelige tegn på dansk tale"
		}
		d.Skipped = append(d.Skipped, selectionSkip{r.Title, why})
	}
	u.logDecision(d)
}
