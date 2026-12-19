package stremio

import (
	"regexp"
	"strings"
	"sync"
	"time"
)

// A list considers up to five candidates and prepares at most one in the
// background. Preparing registers the upload with
// AltMount (one NZB from the indexer, nothing is downloaded); Media Manager
// then reads the file's tracks and the upload's NFO and remembers them for
// that exact upload. The next time the list opens, those cards say which
// languages are really spoken and subtitled, and they start at once.
const (
	measurePerList  = 5
	measurePerDay   = 100
	measureParallel = 2
	measureCooldown = 30 * time.Minute
	// unknownSpeech is shown on kids cards whose spoken language is unknown.
	unknownSpeech = "Ukendt sprog"
	// maybeDanishSpeech is the speech of an unmeasured NORDiC.ENG upload.
	maybeDanishSpeech = "Engelsk og måske dansk tale"
)

// nordicEnglishTag is the scene convention for an upload with Nordic voice
// tracks besides the English one (Klaus.2019.NORDiC.ENG..., Minions and
// Monsters NORDiC.ENG: English plus Danish, Finnish, Norwegian, Swedish
// audio). NORDiC on its own mostly marks Nordic subtitles over English audio,
// so only the pair counts, and only as a hint until the file is measured.
var nordicEnglishTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:nordic[.\s_-]eng(?:lish)?|eng(?:lish)?[.\s_-]nordic)(?:[.\s_-]|$)`)

// mayHaveDanishSpeech reports an unmeasured upload whose name suggests a Danish
// voice track.
func mayHaveDanishSpeech(r usenetRelease) bool {
	return !isMeasured(r) && !hasDanishAudio(r) && nordicEnglishTag.MatchString(r.Title)
}

// measureRefreshes are when a title's cached list is dropped after one of
// its cards was prepared: Media Manager stores the measurement a moment
// after the preparation, usually within seconds, at most about a minute
// and a half for a cold file.
var measureRefreshes = []time.Duration{15 * time.Second, 95 * time.Second}

var (
	// measureSlots bounds the preparations measuring runs at once, across
	// profiles, so a viewer's own play is never queued behind them.
	measureSlots = make(chan struct{}, measureParallel)
)

// measureState is one profile's cooldown per title and daily budget: the
// kids profile keeps its own measurements however much the adults browse.
type measureState struct {
	mu      sync.Mutex
	targets map[target]time.Time
	busy    map[target]bool
	budget  prewarmBudget
}

func (m *measureState) takeBudget(now time.Time) bool {
	m.budget.mu.Lock()
	if m.budget.limit == 0 {
		m.budget.limit = measurePerDay
	}
	m.budget.mu.Unlock()
	return m.budget.take(now)
}

// Facts Media Manager adds to a release whose exact upload was measured.
const (
	measuredFactName   = "media_measured"
	measuredPathName   = "measured_path"
	measuredFieldsName = "media_measured_fields"
)

// measuredLanguageFacts are the facts a measurement states about one exact
// file; they must not describe a card that plays another file.
var measuredLanguageFacts = map[string]bool{"pack_languages": true, "program_audio": true, measuredFactName: true, measuredPathName: true, "audio_languages": true,
	"subtitle_languages": true, "forced_subtitle_languages": true, "extra_audio_languages": true}

// isMeasured reports whether Media Manager read this exact upload's file.
func isMeasured(r usenetRelease) bool {
	return len(r.values(measuredFactName)) > 0
}

func measuredPath(r usenetRelease) string {
	return r.value(measuredPathName)
}

// measuredUpload reports whether a prepared file belongs to the measured
// upload: the measured file itself, or for a season pack another episode in
// the same prepared upload. AltMount keeps every prepared NZB in its own
// folder, and a season pack has the same spoken and subtitle languages in
// every episode (upload rules), so one measured episode describes the pack's
// other episodes. A film is only ever its measured file.
func measuredUpload(measured, raw string, pack bool) bool {
	a, okA := preparedPath(measured)
	b, okB := preparedPath(raw)
	if !okA || !okB {
		return measured == raw
	}
	if a == b || !pack {
		return a == b
	}
	rootA, okA := packRootOf(a)
	rootB, okB := packRootOf(b)
	return okA && okB && rootA == rootB
}

// withoutMeasurement drops what a measurement said about its file: the
// language facts and every detail Media Manager filled in from the file
// (listed in media_measured_fields).
func withoutMeasurement(r usenetRelease) usenetRelease {
	drop := map[string]bool{measuredFieldsName: true}
	for name := range measuredLanguageFacts {
		drop[name] = true
	}
	for _, name := range r.values(measuredFieldsName) {
		drop[name] = true
	}
	facts := make([]releaseFact, 0, len(r.Facts))
	for _, fact := range r.Facts {
		if !drop[fact.Name] {
			facts = append(facts, fact)
		}
	}
	r.Facts = facts
	return r
}

// dolbyVisionOnlyLabel is shown on a card whose measured file is Dolby
// Vision without an HDR10 fallback (profile 5): players and TVs without
// Dolby Vision show it in purple and green.
const dolbyVisionOnlyLabel = "Kræver Dolby Vision-tv"

// needsDolbyVision reports a measured Dolby Vision track with no HDR10 base
// layer (profile 5, compatibility id 0).
func needsDolbyVision(r usenetRelease) bool {
	return isMeasured(r) && (r.value("dv_profile") == "5" || r.value("dv_compatibility") == "0")
}

// hasDanish reports whether a language list names Danish, by code or name
// ("da", "dan", "Danish", "Dansk").
func hasDanish(values []string) bool {
	for _, value := range values {
		for _, code := range strings.FieldsFunc(value, func(c rune) bool { return c == ',' || c == '/' || c == ';' || c == '|' }) {
			if isDanishCode(code) {
				return true
			}
		}
	}
	return false
}
