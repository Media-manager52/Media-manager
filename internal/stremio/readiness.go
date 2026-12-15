package stremio

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"time"
)

// StreamingReadiness is the owner's view of how ready one profile's catalog
// is to play at once, and how its latest searches went.
type StreamingReadiness struct {
	Profile string `json:"profile"`
	// Shield is the live Playback Shield state. It is global, so every
	// profile carries the same snapshot.
	Shield     *PlaybackShieldStatus `json:"shield,omitempty"`
	Premeasure *PremeasureSummary    `json:"premeasure,omitempty"`
	Searches   []SearchReport        `json:"searches"`
}

// PremeasureSummary is the latest night run of measuring catalog titles.
type PremeasureSummary struct {
	Started        time.Time       `json:"started"`
	Finished       *time.Time      `json:"finished,omitempty"`
	Running        bool            `json:"running"`
	Total          int             `json:"total"`
	Covered        int             `json:"covered"`
	FromLibrary    int             `json:"from_library"`
	Missing        int             `json:"missing"`
	CoveredTonight int             `json:"covered_tonight"`
	FirstScreen    premeasureCount `json:"first_screen"`
	Personal       premeasureCount `json:"personal"`
	Reasons        []ReasonCount   `json:"missing_reasons"`
	MissingTitles  []MissingTitle  `json:"missing_titles"`
}

type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type MissingTitle struct {
	IMDb    string `json:"imdb"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Reason  string `json:"reason"`
}

// SearchReport is one recent search for a title, per indexer.
type SearchReport struct {
	Title     string           `json:"title"`
	Episode   string           `json:"episode,omitempty"`
	At        time.Time        `json:"at"`
	Providers []SearchProvider `json:"providers"`
}

type SearchProvider struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Found  int    `json:"found"`
	Listed int    `json:"listed"`
}

// missingTitleLimit caps the missing titles listed per profile.
const missingTitleLimit = 100

var releaseCount = regexp.MustCompile(`\b\d+\b`)

// Readiness returns each profile's latest premeasure run and searches.
func (server *Server) Readiness() []StreamingReadiness {
	var out []StreamingReadiness
	var shield *PlaybackShieldStatus
	if server.tracker != nil {
		status := server.PlaybackShield()
		shield = &status
	}
	for _, profile := range server.profiles {
		if profile == nil {
			continue
		}
		status := StreamingReadiness{Profile: profile.profileID(), Shield: shield, Searches: []SearchReport{}}
		if u := profile.usenet; u != nil {
			status.Premeasure = readPremeasureSummary(u.premeasurePath("report.json"))
			u.mu.Lock()
			for _, report := range u.reports {
				if !profile.kidsAllowed(report.Target) {
					continue
				}
				entry := SearchReport{Title: report.Title, Episode: report.Episode, At: report.At, Providers: []SearchProvider{}}
				for _, p := range report.Providers {
					entry.Providers = append(entry.Providers, SearchProvider(p))
				}
				status.Searches = append(status.Searches, entry)
			}
			u.mu.Unlock()
			sort.Slice(status.Searches, func(i, j int) bool { return status.Searches[i].At.After(status.Searches[j].At) })
		}
		out = append(out, status)
	}
	return out
}

func readPremeasureSummary(path string) *PremeasureSummary {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var report premeasureReport
	if json.Unmarshal(raw, &report) != nil {
		return nil
	}
	summary := &PremeasureSummary{
		Started: report.Started, Running: report.Running, Total: report.Total, Covered: report.Covered, Missing: report.Missing,
		CoveredTonight: report.CoveredThisRun, FirstScreen: report.FirstScreen, Personal: report.Personal, Reasons: []ReasonCount{}, MissingTitles: []MissingTitle{},
	}
	if !report.Finished.IsZero() {
		finished := report.Finished
		summary.Finished = &finished
	}
	reasons := map[string]int{}
	for _, film := range report.Films {
		switch film.Outcome {
		case "library":
			summary.FromLibrary++
		case "missing":
			// "Ingen af de 4 udgaver ..." and "... 5 udgaver ..." are one reason.
			reason := releaseCount.ReplaceAllString(film.Reason, "N")
			reasons[reason]++
			if len(summary.MissingTitles) < missingTitleLimit {
				kind := film.Kind
				if kind == "" {
					kind = "movie"
					if film.Season > 0 || film.Episode > 0 {
						kind = "series"
					}
				}
				summary.MissingTitles = append(summary.MissingTitles, MissingTitle{IMDb: film.IMDb, Name: film.Name, Kind: kind, Season: film.Season, Episode: film.Episode, Reason: film.Reason})
			}
		}
	}
	for reason, count := range reasons {
		summary.Reasons = append(summary.Reasons, ReasonCount{Reason: reason, Count: count})
	}
	sort.Slice(summary.Reasons, func(i, j int) bool {
		if summary.Reasons[i].Count != summary.Reasons[j].Count {
			return summary.Reasons[i].Count > summary.Reasons[j].Count
		}
		return summary.Reasons[i].Reason < summary.Reasons[j].Reason
	})
	return summary
}
