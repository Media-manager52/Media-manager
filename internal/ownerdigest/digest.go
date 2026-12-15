// Package ownerdigest sends the owner one plain Danish daily summary of new
// problem reports and automatic self-healing steps from the last 24 hours
// through the existing notification destinations, and only when there is
// something new.
package ownerdigest

import (
	"fmt"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

// Report is one problem report from the last 24 hours.
type Report = streamingstore.OwnerDigestReport

// Action is one automatic self-healing step from the last 24 hours.
type Action = streamingstore.OwnerDigestAction

// Digest is the plain Danish message sent to the owner.
type Digest struct {
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	Reports int       `json:"reports"`
	Actions int       `json:"actions"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
}

// DigestAction is the audit action that fans the digest out to notification
// destinations subscribed to notice.owner_digest or "*".
const DigestAction = "notice.owner_digest"

// DigestNoticeKey is the daily deduplication key for the digest.
const DigestNoticeKey = "owner_digest"

const maxDigestLines = 20

// Build renders one plain Danish digest. It returns false when there is
// nothing new to tell the owner.
func Build(reports []Report, actions []Action) (Digest, bool) {
	if len(reports) == 0 && len(actions) == 0 {
		return Digest{}, false
	}
	digest := Digest{
		Title:   "Daglig oversigt fra Media Manager",
		Reports: len(reports),
		Actions: len(actions),
	}
	sections := []string{}
	if len(reports) > 0 {
		lines := []string{fmt.Sprintf("Nye fejlrapporter det seneste døgn (%d):", len(reports))}
		for index, report := range reports {
			if index == maxDigestLines {
				lines = append(lines, fmt.Sprintf("- … og %d flere", len(reports)-maxDigestLines))
				break
			}
			lines = append(lines, "- "+reportLine(report))
		}
		sections = append(sections, strings.Join(lines, "\n"))
	}
	if len(actions) > 0 {
		lines := []string{fmt.Sprintf("Automatiske handlinger det seneste døgn (%d):", len(actions))}
		for index, action := range actions {
			if index == maxDigestLines {
				lines = append(lines, fmt.Sprintf("- … og %d flere", len(actions)-maxDigestLines))
				break
			}
			lines = append(lines, "- "+actionLine(action))
		}
		sections = append(sections, strings.Join(lines, "\n"))
	}
	digest.Body = strings.Join(sections, "\n\n")
	return digest, true
}

var categoryLabels = map[string]string{
	"danish_audio":     "Mangler dansk tale",
	"wrong_language":   "Forkert sprog",
	"danish_subtitles": "Mangler danske undertekster",
	"wont_start":       "Starter ikke",
	"stutters":         "Hakker eller stopper",
	"wrong_title":      "Forkert film eller afsnit",
	"poor_quality":     "Dårlig billedkvalitet",
	"other":            "Andet",
}

func categoryLabel(code string) string {
	if label, ok := categoryLabels[code]; ok {
		return label
	}
	return "Ukendt kategori"
}

func reportTitle(title string, season, episode int) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Ukendt titel"
	}
	if season > 0 || episode > 0 {
		title += fmt.Sprintf(" S%dE%d", season, episode)
	}
	return title
}

func reportLine(report Report) string {
	line := fmt.Sprintf("%s (%s)", reportTitle(report.Title, report.Season, report.Episode), categoryLabel(report.Category))
	if viewer := strings.TrimSpace(report.Viewer); viewer != "" {
		line += " fra " + viewer
	}
	if message := strings.TrimSpace(report.Message); message != "" {
		line += ": " + message
	}
	return line
}

func actionLine(action Action) string {
	title := strings.TrimSpace(action.ReportTitle)
	if title == "" {
		title = strings.TrimSpace(action.Release)
	}
	if title == "" {
		title = "Ukendt titel"
	}
	detail := strings.TrimSpace(action.Detail)
	if detail == "" {
		detail = actionFallback(action.Kind, action.Status)
	}
	return title + ": " + detail
}

func actionFallback(kind, status string) string {
	switch kind {
	case "ban_release":
		if status == "applied" {
			return "Udgaven er skjult for denne titel, indtil du fortryder."
		}
		return "Udgaven er sprunget over, så en anden udgave kan vises."
	case "fail_release":
		if status == "applied" {
			return "Udgaven er markeret som defekt for denne titel i 7 dage."
		}
		return "Udgaven er sprunget over, så en anden udgave kan vises."
	case "language_check":
		switch status {
		case "applied":
			return "Udgaven er skjult for denne titel."
		case "no_change":
			return "Målingen viste dansk tale, så udgaven er ikke skjult."
		case "failed":
			return "Den automatiske kontrol kunne ikke gennemføres."
		default:
			return "Den automatiske kontrol blev sprunget over."
		}
	default:
		if status == "failed" {
			return "Den automatiske handling kunne ikke gennemføres."
		}
		return "Automatisk handling gennemført."
	}
}
