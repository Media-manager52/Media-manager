package stremio

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"time"
)

// SelectionSummary separates provider requests from free preparation and
// from older/failed transports where a cost is genuinely unknown.
type SelectionSummary struct {
	Samples      int             `json:"samples"`
	ExploreLimit int             `json:"explore_limit"`
	Attempts     int             `json:"attempts"`
	Grabs        int             `json:"grabs"`
	UnknownCost  int             `json:"unknown_cost"`
	OpenGrabs    int             `json:"open_grabs"`
	OpenAttempts int             `json:"open_attempts"`
	OpenUnknown  int             `json:"open_unknown"`
	Covered      int             `json:"covered"`
	Compared     int             `json:"compared"`
	Correct      int             `json:"correct"`
	Explored     int             `json:"explored"`
	Found        int             `json:"found"`
	Indexers     []claimAccuracy `json:"indexers,omitempty"`
	Recent       []selectionLog  `json:"recent,omitempty"`
	History      []coveragePoint `json:"history,omitempty"`
}

type claimAccuracy struct {
	Name      string `json:"name"`
	Claims    int    `json:"claims"`
	Confirmed int    `json:"confirmed"`
}

type coveragePoint struct {
	At      time.Time `json:"at"`
	Covered int       `json:"covered"`
	Total   int       `json:"total"`
	Opened  int       `json:"opened"`
	Ready   int       `json:"ready"`
}

func (s *SelectionSummary) count(d selectionLog) {
	if d.Covered {
		s.Covered++
	}
	for _, a := range d.Attempts {
		if d.OnOpen {
			s.OpenAttempts++
			if a.Grab {
				s.OpenGrabs++
			}
			if a.UnknownCost {
				s.OpenUnknown++
			}
			continue
		}
		s.Attempts++
		if a.Grab {
			s.Grabs++
		}
		if a.UnknownCost {
			s.UnknownCost++
		}
		if a.Explored {
			s.Explored++
			if a.Result == attemptDanish {
				s.Found++
			}
		}
		// Score only a forecast that was recorded before a decisive probe.
		if a.Forecast != nil && (a.Result == attemptDanish || a.Result == attemptDanishDV || a.Result == attemptNoDanish) {
			s.Compared++
			if (a.Forecast.Audio >= 50) == (a.Result != attemptNoDanish) {
				s.Correct++
			}
		}
	}
}

func (u *usenetService) selectionSummary(now time.Time) *SelectionSummary {
	s := &SelectionSummary{ExploreLimit: u.exploreAllowance()}
	if m := u.learning.model.Load(); m != nil {
		s.Samples = m.samples
		for name, r := range m.precision {
			s.Indexers = append(s.Indexers, claimAccuracy{name, r.N, r.Hits})
		}
		slices.SortFunc(s.Indexers, func(a, b claimAccuracy) int {
			if a.Claims != b.Claims {
				return b.Claims - a.Claims
			}
			if a.Name < b.Name {
				return -1
			}
			if a.Name > b.Name {
				return 1
			}
			return 0
		})
	}
	scanSelectionLines(u.premeasurePath(decisionFile), func(line []byte) {
		var d selectionLog
		if json.Unmarshal(line, &d) != nil || d.At.After(now) || now.Sub(d.At) > 24*time.Hour {
			return
		}
		s.count(d)
		if len(s.Recent) == 20 {
			s.Recent = s.Recent[1:]
		}
		s.Recent = append(s.Recent, d)
	})
	slices.Reverse(s.Recent)
	scanSelectionLines(u.premeasurePath("history.jsonl"), func(line []byte) {
		var r premeasureReport
		if json.Unmarshal(line, &r) != nil || r.Finished.IsZero() || r.Total == 0 {
			return
		}
		if len(s.History) == 7 {
			s.History = s.History[1:]
		}
		s.History = append(s.History, coveragePoint{r.Finished, r.Covered, r.Total, r.FirstLists.Opened, r.FirstLists.WithReadyDanish})
	})
	if len(s.Recent) == 0 && len(s.History) == 0 && s.Samples == 0 {
		return nil
	}
	return s
}

func scanSelectionLines(path string, consume func([]byte)) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		consume(scanner.Bytes())
	}
}
