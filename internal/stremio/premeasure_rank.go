package stremio

import (
	"fmt"
	"strings"
)

// premeasureTier favours specific speech evidence over the language of
// the original, then Nordic and Danish name hints, returning 0 for one
// that gives no reason to expect it. A season pack goes first within a tier.
func premeasureTier(r usenetRelease, danishOriginal bool) int {
	switch {
	case hasDanishAudio(r):
		return 4
	case danishOriginal:
		return 3
	case nordicEnglishTag.MatchString(r.Title):
		return 2
	case danishNameTag.MatchString(r.Title):
		return 1
	}
	return 0
}

// premeasureResolutionRank prefers 1080p, then 720p, then 2160p; a Dolby
// Vision name comes after the rest of its resolution.
func premeasureResolutionRank(r usenetRelease) int {
	rank := 6
	switch qualityFromFacts(r) {
	case "1080p":
		rank = 0
	case "720p":
		rank = 2
	case "2160p":
		rank = 4
	}
	if hasDolbyVision(r) {
		rank++
	}
	return rank
}

func lessKey(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// premeasureMissingReason says, in Danish for the owner, why a film still has
// no ready upload with Danish speech.
func premeasureMissingReason(entries []streamEntry, attempts []premeasureAttempt, readyUnmeasured int) string {
	if len(entries) == 0 && len(attempts) == 0 {
		return "Ingen udgaver fundet hos indexerne"
	}
	noDanish, dolbyVision, failed, unreadable, notMeasured, other, unknown := 0, 0, 0, 0, 0, 0, 0
	for _, attempt := range attempts {
		switch {
		case attempt.Result == attemptUnknownSpeech:
			unknown++
		case attempt.Result == attemptNoDanish:
			noDanish++
		case attempt.Result == attemptDanishDV:
			dolbyVision++
		case attempt.Result == attemptUnreadable:
			unreadable++
		case attempt.Result == attemptNotMeasured:
			notMeasured++
		case strings.HasPrefix(attempt.Result, attemptFailedPrefix):
			failed++
		default:
			other++
		}
	}
	if len(attempts) == 0 && readyUnmeasured > 0 {
		return fmt.Sprintf("%d lovende udgave(r) er klar, men kunne ikke måles", readyUnmeasured)
	}
	if len(attempts) == 0 {
		return fmt.Sprintf("Ingen af de %d udgaver tyder på dansk tale (hverken navn eller indexer)", len(entries))
	}
	var parts []string
	if unknown > 0 {
		parts = append(parts, fmt.Sprintf("%d med uafklaret lydsprog", unknown))
	}
	if noDanish > 0 {
		parts = append(parts, fmt.Sprintf("%d uden dansk tale", noDanish))
	}
	if dolbyVision > 0 {
		parts = append(parts, fmt.Sprintf("%d med dansk tale, men kun i Dolby Vision uden HDR10-reserve", dolbyVision))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke klargøres", failed))
	}
	if unreadable > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke læses", unreadable))
	}
	if notMeasured > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke måles", notMeasured))
	}
	if other > 0 {
		parts = append(parts, fmt.Sprintf("%d med dansk tale blev ikke klar", other))
	}
	if len(attempts) == 1 && attempts[0].Explored {
		return fmt.Sprintf("Ingen af de %d udgaver tyder på dansk tale; den mest sandsynlige blev målt: %s", len(entries), strings.Join(parts, ", "))
	}
	if attempts[len(attempts)-1].Explored {
		return fmt.Sprintf("%d prøvet, heraf én uden sproghint. %s", len(attempts), strings.Join(parts, ", "))
	}
	return fmt.Sprintf("Alle %d lovende udgaver prøvet: %s", len(attempts), strings.Join(parts, ", "))
}
