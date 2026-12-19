package stremio

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// StreamingReadiness is the owner's view of how ready one profile's catalog
// is to play at once, and how its latest searches went.
type StreamingReadiness struct {
	Selection *SelectionSummary `json:"selection,omitempty"`
	Profile   string            `json:"profile"`
	// Shield is the live Playback Shield state. It is global, so every
	// profile carries the same snapshot.
	Shield     *PlaybackShieldStatus `json:"shield,omitempty"`
	Premeasure *PremeasureSummary    `json:"premeasure,omitempty"`
	// LastRun is the compact summary of the last night run, hidden until a
	// run has been recorded.
	LastRun  *PremeasureRunSummary `json:"last_run,omitempty"`
	Searches []SearchReport        `json:"searches"`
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
	IMDb        string               `json:"imdb"`
	Name        string               `json:"name"`
	Kind        string               `json:"kind"`
	Season      int                  `json:"season,omitempty"`
	Episode     int                  `json:"episode,omitempty"`
	Reason      string               `json:"reason"`
	Explanation ReadinessExplanation `json:"explanation"`
}

// ReadinessExplanation is the owner-facing answer to "why is this title not
// ready yet?". It is derived from recorded data only and never changes what is
// measured or when.
type ReadinessExplanation struct {
	State    string `json:"state"`
	Sentence string `json:"sentence"`
	Severity string `json:"severity"`
}

// ReadinessState names one reason a title is not ready yet.
type ReadinessState string

const (
	ReadinessReady             ReadinessState = "ready"
	ReadinessNotMeasured       ReadinessState = "not_measured"
	ReadinessUnknownSpeech     ReadinessState = "unknown_speech"
	ReadinessNoDanishAudio     ReadinessState = "no_danish_audio"
	ReadinessNoDanishSubtitles ReadinessState = "no_danish_subtitles"
	ReadinessIndexerLimit      ReadinessState = "indexer_limit"
	ReadinessReleaseFailed     ReadinessState = "release_failed"
	ReadinessWaitingNightRun   ReadinessState = "waiting_for_night_run"
	ReadinessShieldPaused      ReadinessState = "shield_paused"
)

const readinessUnknownState = "unknown"

var readinessExplanations = map[ReadinessState]ReadinessExplanation{
	ReadinessReady:             {State: string(ReadinessReady), Sentence: "Klar til afspilning med det samme.", Severity: "good"},
	ReadinessNotMeasured:       {State: string(ReadinessNotMeasured), Sentence: "Titlen er ikke målt endnu.", Severity: "neutral"},
	ReadinessUnknownSpeech:     {State: string(ReadinessUnknownSpeech), Sentence: "Det er endnu uafklaret, om der er dansk tale.", Severity: "neutral"},
	ReadinessNoDanishAudio:     {State: string(ReadinessNoDanishAudio), Sentence: "Ingen udgave har dansk tale ifølge målingen.", Severity: "warn"},
	ReadinessNoDanishSubtitles: {State: string(ReadinessNoDanishSubtitles), Sentence: "Ingen udgave har danske undertekster ifølge målingen.", Severity: "warn"},
	ReadinessIndexerLimit:      {State: string(ReadinessIndexerLimit), Sentence: "Indexerens kvote er opbrugt lige nu.", Severity: "warn"},
	ReadinessReleaseFailed:     {State: string(ReadinessReleaseFailed), Sentence: "Udgivelsen kunne ikke starte.", Severity: "bad"},
	ReadinessWaitingNightRun:   {State: string(ReadinessWaitingNightRun), Sentence: "Venter på nattens kørsel.", Severity: "neutral"},
	ReadinessShieldPaused:      {State: string(ReadinessShieldPaused), Sentence: "Afspilningsskjoldet holder klargøringen tilbage, fordi nogen ser noget lige nu.", Severity: "info"},
}

var readinessUnknownExplanation = ReadinessExplanation{State: readinessUnknownState, Sentence: "Klargøres.", Severity: "neutral"}

// ExplainReadiness maps a readiness state to exactly one plain Danish sentence
// and a severity. Unknown states get the neutral "Klargøres." sentence; the
// result never has an empty sentence or the raw state as its text.
func ExplainReadiness(state ReadinessState) ReadinessExplanation {
	if explanation, ok := readinessExplanations[state]; ok {
		return explanation
	}
	return readinessUnknownExplanation
}

// missingTitleState reads the premeasure report's own reason text to pick a
// readiness state. It only reads; scheduling and job logic are untouched.
func missingTitleState(reason string) ReadinessState {
	normalized := strings.ToLower(strings.TrimSpace(reason))
	switch {
	case strings.Contains(normalized, "udsat") || strings.Contains(normalized, "udforskningens kvote") || strings.Contains(normalized, "udforskning er sat på pause"):
		return ReadinessWaitingNightRun
	case strings.Contains(normalized, "uafklaret lydsprog") || strings.Contains(normalized, "tyder på dansk tale") && !strings.Contains(normalized, "uden dansk tale"):
		return ReadinessUnknownSpeech
	case normalized == "" || strings.Contains(normalized, "ikke målt"):
		return ReadinessNotMeasured
	case strings.Contains(normalized, "dansk tale"):
		return ReadinessNoDanishAudio
	case strings.Contains(normalized, "danske undertekster") || strings.Contains(normalized, "dansk undertekst"):
		return ReadinessNoDanishSubtitles
	case strings.Contains(normalized, "kvote") || strings.Contains(normalized, "grænse"):
		return ReadinessIndexerLimit
	case strings.Contains(normalized, "kunne ikke starte"):
		return ReadinessReleaseFailed
	case strings.Contains(normalized, "nattens kørsel"):
		return ReadinessWaitingNightRun
	case strings.Contains(normalized, "ser noget") || strings.Contains(normalized, "klargøringen venter"):
		return ReadinessShieldPaused
	default:
		return ReadinessState(readinessUnknownState)
	}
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
			status.Selection = u.selectionSummary(time.Now())
			if report, ok := readPremeasureReport(u.premeasurePath("report.json")); ok {
				status.Premeasure = summarizePremeasureSummary(report)
				status.LastRun = summarizePremeasureRun(report)
			}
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

func readPremeasureReport(path string) (premeasureReport, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return premeasureReport{}, false
	}
	var report premeasureReport
	if json.Unmarshal(raw, &report) != nil {
		return premeasureReport{}, false
	}
	return report, true
}

func readPremeasureSummary(path string) *PremeasureSummary {
	report, ok := readPremeasureReport(path)
	if !ok {
		return nil
	}
	return summarizePremeasureSummary(report)
}

func summarizePremeasureSummary(report premeasureReport) *PremeasureSummary {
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
				summary.MissingTitles = append(summary.MissingTitles, MissingTitle{
					IMDb: film.IMDb, Name: film.Name, Kind: kind, Season: film.Season, Episode: film.Episode, Reason: film.Reason,
					Explanation: ExplainReadiness(missingTitleState(film.Reason)),
				})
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
