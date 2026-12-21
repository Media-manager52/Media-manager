package stremio

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Outcomes of one film in a night's report.
const (
	premeasureLibrary = "library" // a library file has Danish speech
	premeasureReady   = "ready"   // a ready, measured Danish upload was there already
	premeasureCovered = "covered" // covered tonight
	premeasureMissing = "missing" // still no ready Danish upload; see the reason
)

// Results of one tried upload.
const (
	attemptDanish        = "Dansk tale"
	attemptDanishDV      = "Dansk tale, men kræver Dolby Vision-tv"
	attemptUnknownSpeech = "Lydsporenes sprog er uafklaret"
	attemptNoDanish      = "Ingen dansk tale"
	attemptUnreadable    = "Udgaven kunne ikke læses"
	attemptNotMeasured   = "Klargjort, men ikke målt"
	attemptPreparedAgain = "Målt dansk udgave klargjort igen"
	attemptNotReady      = "Målt dansk udgave klargjort igen, men den blev ikke klar"
	attemptFailedPrefix  = "Klargøring fejlede: "
)

var (
	premeasureClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	// danishNameTag is a Danish tag in an upload's name that does not by
	// itself say the voice is Danish (DANiSH also marks Danish subtitles).
	danishNameTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:danish|dansk|dkdub|dan[.\s_-]eng|eng[.\s_-]dan)(?:[.\s_-]|$)`)
)

// loadPremeasureSettings reads STREMIO_KIDS_PREMEASURE_AT, _SCOPE, _ROWS and
// _DEPTH.
func loadPremeasureSettings(cfg *config) error {
	return loadPremeasureSettingsFor(cfg, "KIDS_PREMEASURE_")
}

// loadPremeasureSettingsFor reads STREMIO_<prefix>AT, _SCOPE, _ROWS and _DEPTH.
func loadPremeasureSettingsFor(cfg *config, prefix string) error {
	at := strings.TrimSpace(getenv(prefix + "AT"))
	if at != "" && !premeasureClock.MatchString(at) {
		return fmt.Errorf("STREMIO_%sAT must be a time of day such as 05:30", prefix)
	}
	cfg.PremeasureAt = at
	switch scope := strings.TrimSpace(getenv(prefix + "SCOPE")); scope {
	case "", "home":
		cfg.PremeasureCatalog = false
	case "catalog":
		cfg.PremeasureCatalog = true
	default:
		return fmt.Errorf("STREMIO_%sSCOPE must be home or catalog", prefix)
	}
	cfg.PremeasureRows = nil
	for _, row := range strings.Split(getenv(prefix+"ROWS"), ",") {
		if row = strings.TrimSpace(row); row != "" {
			cfg.PremeasureRows = append(cfg.PremeasureRows, row)
		}
	}
	cfg.PremeasureDepth = premeasureDefaultDepth
	if raw := strings.TrimSpace(getenv(prefix + "DEPTH")); raw != "" {
		depth, err := strconv.Atoi(raw)
		if err != nil || depth < 1 || depth > catalogPageSize {
			return fmt.Errorf("STREMIO_%sDEPTH must be a number from 1 to %d", prefix, catalogPageSize)
		}
		cfg.PremeasureDepth = depth
	}
	return nil
}
