package stremio

import "strings"

// Stream cards say in plain Danish what the viewer gets: one bold line with
// the picture ("▶ Afspil · 4K Dolby Vision") and one line of text
// ("Engelsk tale · Danske undertekster · Dolby Atmos 7.1 · Blu-ray i fuld
// kvalitet"). Nuvio shows `name` and `title`; Kodi shows both too.
//
// The same words are what the owner's Nuvio badge rules look for
// (assets/badges.json), so keep them stable: "Danske undertekster" (capital
// D) only for reported or measured Danish subtitles, "Dansk tale", "Atmos",
// "Dolby Vision", "Blu-ray i fuld kvalitet", "Starter med det samme" and
// "Ligger klar".

type cardRole int

const (
	cardPlain cardRole = iota
	// The first card: the best file, Danish text preferred.
	cardRecommended
	// A prepared file that starts at once.
	cardReady
	// A lighter 1080p copy for a slow connection.
	cardSmaller
)

type streamCard struct {
	inherited bool // language evidence from another episode
	compact   bool // ready-first TV list with one final recommendation
	release   usenetRelease
	role      cardRole
	ready     bool
	kids      bool
	size      int64
	// pack replaces the season-pack words, e.g. for a saved pack.
	pack string
	// place replaces the first words, e.g. "I dit bibliotek".
	place string
}

const (
	// playLabel marks the one obvious choice at the top of the list.
	playLabel      = "▶ Afspil"
	readyNow       = "Starter med det samme"
	readyShort     = "⚡ Klar"
	readyOnServer  = "Ligger klar"
	smallerFile    = "Mindre fil"
	slowConnection = "God hvis nettet driller"
)

func measuredDanishAudio(r usenetRelease) bool {
	return isMeasured(r) && hasDanish(r.values("audio_languages")) && (r.value("program_audio") == "" || r.value("program_audio") == "danish")
}

func (c streamCard) name() string {
	r := c.release
	picture := joinNonEmpty(" ", displayQuality(qualityFromFacts(r)), friendlyRange(r))
	if picture == "" && c.role == cardPlain {
		picture = "Ukendt kvalitet"
	}
	if c.kids && hasDanishAudio(r) {
		// Kids' lists put Danish speech first; orderProfileStreams reads it here.
		badge := danishAudioBadge
		if !c.inherited && r.value("pack_languages") == "" && measuredDanishAudio(r) {
			badge = confirmedSpeech
		}
		picture = joinNonEmpty(" · ", badge, picture)
	}
	switch c.role {
	case cardRecommended:
		picture = joinNonEmpty(" · ", playLabel, picture)
	case cardReady:
		label := "⚡ " + readyNow
		if c.compact {
			label = readyShort
		}
		picture = joinNonEmpty(" · ", label, picture)
	case cardSmaller:
		picture = joinNonEmpty(" · ", picture, smallerFile)
	}
	return joinNonEmpty(" · ", fightPartLabel(r.Title), picture)
}

func (c streamCard) text() string {
	r := c.release
	lead := c.place
	switch {
	case lead != "":
	case c.compact && c.role == cardReady: // already marked in the heading
	case c.ready && c.role == cardReady:
		lead = readyOnServer
	case c.ready:
		lead = readyNow
	case !c.compact && c.role == cardSmaller:
		lead = slowConnection
	}
	speech := speechLabel(r)
	if r.lastResort == lastResortForeign && speech != "" {
		speech = onlyForeignSpeech + strings.ToLower(speech)
	}
	switch {
	case c.kids && hasDanishAudio(r):
		speech = "" // the name says it
	case c.kids && speech == "":
		// Children (and parents) should never have to guess.
		speech = unknownSpeech
	}
	if r.lastResort == lastResortStereo {
		speech = joinNonEmpty(" · ", stereoOnlyLabel, speech)
	}
	pack := c.pack
	if pack == "" {
		pack = friendlyPack(r)
	}
	if !c.inherited && r.value("pack_languages") == "inherited" {
		pack = joinNonEmpty(" · ", pack, "Sprog fra sæsonpakken")
	}
	subtitles := friendlySubtitles(r)
	if hasDanishAudio(r) && subtitles != "Danske undertekster" {
		// DANiSH or "Dansk" in a dubbed release's name is about the speech.
		subtitles = ""
	}
	if c.compact && c.role == cardSmaller && subtitles == "" && !hasDanishAudio(r) {
		subtitles = "Dansk tekst ikke bekræftet"
	}
	dolbyVision := ""
	if needsDolbyVision(r) {
		dolbyVision = dolbyVisionOnlyLabel
	}
	line1 := joinNonEmpty(" · ", lead, speech, subtitles, dolbyVision)
	line2 := joinNonEmpty(" · ", friendlySound(r), friendlySource(r), pack, friendlySize(c.size))
	return joinNonEmpty("\n", line1, line2)
}
