package stremio

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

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
	return isMeasured(r) && hasDanish(r.values("audio_languages"))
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
		if !c.inherited && measuredDanishAudio(r) {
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
	switch {
	case c.kids && hasDanishAudio(r):
		speech = "" // the name says it
	case c.kids && speech == "":
		// Children (and parents) should never have to guess.
		speech = unknownSpeech
	}
	pack := c.pack
	if pack == "" {
		pack = friendlyPack(r)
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

// friendlySize formats a file size in plain Danish style ("850 MB", "4,2 GB"
// below 10 GB, or "14 GB"). Tiny or unknown sizes are left out.
func friendlySize(bytes int64) string {
	const (
		mb = 1 << 20
		gb = 1 << 30
	)
	if bytes < mb {
		return ""
	}
	if bytes < gb {
		roundedMB := math.Round(float64(bytes) / float64(mb))
		if roundedMB >= 1024 {
			return "1,0 GB"
		}
		return fmt.Sprintf("%.0f MB", roundedMB)
	}
	val := float64(bytes) / float64(gb)
	if math.Round(val*10) < 100 {
		return strings.Replace(fmt.Sprintf("%.1f GB", val), ".", ",", 1)
	}
	return fmt.Sprintf("%.0f GB", math.Round(val))
}

// friendlyRange spells the picture format out; Dolby Vision releases nearly
// always carry an HDR10 base layer, so only the best one is named.
func friendlyRange(r usenetRelease) string {
	if label := dynamicRangeLabel(r); label == "DV" {
		return "Dolby Vision"
	} else {
		return label
	}
}

// speechLabel is "Engelsk tale", "Engelsk og tysk tale", "Tysk tale +
// originalsprog" or "Engelsk tale (+2 sprog)". Danish speech always comes first.
func speechLabel(r usenetRelease) string {
	if hasDanishAudio(r) {
		return "Dansk tale"
	}
	values := r.values("audio_languages")
	if len(values) == 0 {
		values = r.values("language")
	}
	if len(values) == 0 && mayHaveDanishSpeech(r) {
		return maybeDanishSpeech
	}
	titleValues, multi, dual, original := titleAudioCodes(r.Title)
	if isMeasured(r) {
		// The file was read: the name's language tags no longer count.
		titleValues, multi, dual, original = nil, false, false, false
	}
	if len(values) == 0 {
		values = titleValues
	}
	names := []string{}
	if list := languageNames(values); list != "" {
		for _, name := range strings.Split(list, ", ") {
			if da := danishLanguageNames[name]; da != "" && name != "None" {
				names = append(names, da)
			}
		}
	}
	switch {
	case len(names) == 0 && multi:
		return "Flere sprog"
	case len(names) == 0 && dual:
		return "To sprog"
	case len(names) == 0:
		return ""
	case len(names) == 1 && multi:
		return capitalize(names[0]) + " tale (+ flere sprog)"
	case len(names) == 1 && original:
		return capitalize(names[0]) + " tale + originalsprog"
	case len(names) == 1:
		return capitalize(names[0]) + " tale"
	case len(names) == 2:
		return capitalize(names[0]) + " og " + names[1] + " tale"
	}
	return fmt.Sprintf("%s tale (+%d sprog)", capitalize(names[0]), len(names)-1)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// titleAudioCodes reads audio languages from scene tags after the title.
//
// "GERMAN.DL" (German scene "Dual Language") is the named language plus the
// original language, and "GERMAN.ML" is several; "WEB-DL" is not, because
// "DL" only counts right after a language word.
func titleAudioCodes(title string) (codes []string, multi, dual, original bool) {
	rest := title
	if loc := releaseTagStart.FindStringIndex(title); loc != nil {
		rest = title[loc[0]:]
	}
	previousWasLanguage := false
	for _, token := range releaseTokenSep.Split(strings.ToLower(rest), -1) {
		switch token {
		case "multi":
			multi = true
		case "dual":
			dual = true
		case "dl":
			original = original || previousWasLanguage
		case "ml":
			multi = multi || previousWasLanguage
		}
		code := titleLanguages[token]
		if code != "" {
			codes = append(codes, code)
		}
		previousWasLanguage = code != ""
	}
	return codes, multi, dual, original
}

// friendlySubtitles only speaks about Danish subtitles, and only when there
// is something to say. Unknown is the normal case and is left out.
func friendlySubtitles(r usenetRelease) string {
	label := r.subtitleLabel()
	switch {
	case strings.Contains(label, "Conflicting"):
		return "Måske danske undertekster"
	case strings.Contains(label, "Release tag"):
		return "Sandsynligvis danske undertekster"
	case strings.HasPrefix(label, "🇩🇰"):
		return "Danske undertekster"
	}
	return ""
}

// friendlySound is "Dolby Atmos 7.1", "DTS-HD 5.1" or "AAC stereo".
// Only the first (main) track is described.
func friendlySound(r usenetRelease) string {
	codec := firstPart(releaseDetail("audio_codec", r.value("audio_codec")))
	if codec == "" {
		codec = titleAudioLabel(r.Title)
	}
	if atmosTag.MatchString(r.Title) && !strings.Contains(codec, "Atmos") {
		codec = joinNonEmpty(" ", codec, "Atmos")
	}
	channels := firstPart(releaseDetail("audio_channels", r.value("audio_channels")))
	if channels == "" {
		channels = titleChannelsLabel(r.Title)
	}
	if strings.Contains(codec, "Atmos") {
		// "DTS-HD MA Atmos" is a name listing two tracks; Atmos is the one
		// the viewer cares about.
		codec = "Atmos"
	}
	codec = soundNames.Replace(codec)
	switch {
	case channels == "2.0" && codec == "":
		return "Stereo"
	case channels == "2.0":
		return codec + " stereo"
	case codec == "" && channels != "":
		return channels + " lyd"
	}
	return joinNonEmpty(" ", codec, channels)
}

func firstPart(value string) string {
	first, _, _ := strings.Cut(value, " / ")
	return strings.TrimSpace(first)
}

var soundNames = strings.NewReplacer(
	"TrueHD Atmos", "Dolby Atmos", "EAC3 Atmos", "Dolby Atmos", "TrueHD", "Dolby TrueHD",
	"DTS-HD MA", "DTS-HD", "EAC3", "Dolby Digital+", "AC3", "Dolby Digital", "Atmos", "Dolby Atmos",
)

// friendlySource says where the picture comes from.
func friendlySource(r usenetRelease) string {
	switch max(sourceRankFromValue(r.value("source")), titleSourceRank(r.Title)) {
	case 6:
		return "Blu-ray i fuld kvalitet"
	case 5:
		return "Blu-ray"
	case 4:
		return "Streamingtjeneste"
	case 3:
		return "Optaget fra streaming"
	case 2:
		return "Optaget fra tv"
	}
	if camTag.MatchString(r.Title) {
		return "Filmet i biografen"
	}
	return ""
}

func friendlyPack(r usenetRelease) string {
	switch {
	case multiSeasonTag.MatchString(r.Title):
		return "Flere sæsoner i én pakke"
	case r.value("release_scope") == "season_pack" || isSeasonPack(r.Title):
		return "Hele sæsonen i én pakke"
	}
	return ""
}

// releaseBingeGroup lets Nuvio pick the same kind of file for the next
// episode: library files and indexer releases share the resolution groups.
func releaseBingeGroup(r usenetRelease) string {
	return bingeGroup(qualityFromFacts(r))
}

func bingeGroup(quality string) string {
	if quality != "" {
		return "media-manager-" + quality
	}
	return ""
}

// danishScore: 2 for Danish speech or reported Danish subtitles, 1 for a
// Danish release tag, 0 otherwise.
func danishScore(r usenetRelease) int {
	if hasDanishAudio(r) {
		return 2
	}
	switch subtitleEvidenceRank(r.subtitleLabel()) {
	case 3:
		return 2
	case 2:
		return 1
	}
	return 0
}

const (
	maxReadyHighlights = 2
	// A "Mindre fil" is at most this share of the recommended file's size.
	smallerShare = 0.6
)

// highlight puts the best few files at the top of a quality-sorted list and
// says what each one is for:
//
//   - ▶ Afspil: prefers Danish speech or Danish subtitles, then the best
//     resolution.
//   - ⚡ Starter med det samme: up to two prepared files. With readyFirst
//     (PLAYBACK_READY_FIRST) they come before the recommended file.
//   - Mindre fil: the smallest 1080p copy, for a slow connection.
//
// The rest keep their order. Kids lists keep their own order (Danish speech
// first) and only get the names.
func highlight(entries []streamEntry, kids, readyFirst bool, kind string) ([]streamEntry, []cardRole) {
	roles := make([]cardRole, len(entries))
	if len(entries) == 0 {
		return entries, roles
	}
	if kids {
		roles[0] = cardRecommended
		for i := 1; i < len(entries); i++ {
			if entries[i].ready {
				roles[i] = cardReady
			}
		}
		return entries, roles
	}
	pick := recommendedKind(entries, kind == "series")
	taken := map[int]cardRole{pick: cardRecommended}
	ready := []int{}
	for i, entry := range entries {
		if len(ready) == maxReadyHighlights {
			break
		}
		if i != pick && entry.ready {
			taken[i] = cardReady
			ready = append(ready, i)
		}
	}
	order := append([]int{pick}, ready...)
	if readyFirst {
		order = append(ready, pick)
	}
	if small, ok := smallerCopy(entries, taken, pick, kind); ok {
		taken[small] = cardSmaller
		order = append(order, small)
	}
	out := make([]streamEntry, 0, len(entries))
	outRoles := make([]cardRole, 0, len(entries))
	for _, i := range order {
		out = append(out, entries[i])
		outRoles = append(outRoles, taken[i])
	}
	for i, entry := range entries {
		if _, ok := taken[i]; !ok {
			out = append(out, entry)
			outRoles = append(outRoles, cardPlain)
		}
	}
	return out, outRoles
}

// entryLessKind orders search results: in kids mode Danish speech leads; next
// come ready copies (when readyFirst is set), single episodes/season packs
// before complete-series packs, main fight cards before prelims, then by
// resolution. Within the same resolution, releases with Danish speech or
// subtitle evidence come before releases without (and releases observed
// without Danish rank below unknown), ahead of source/REMUX and other quality
// tiers.
//
// In a series list Danish
// evidence comes before the season pack and the pack before resolution: a
// pack covers the season with one grab, but never at the cost of Danish
// subtitles (adults) or speech (kids, already first).
func entryLessKind(a, b streamEntry, kids, readyFirst, series bool) bool {
	if kids {
		if da, db := measuredDanishAudio(a.release), measuredDanishAudio(b.release); da != db {
			return da
		}
		da, db := hasDanishAudio(a.release), hasDanishAudio(b.release)
		if da != db {
			return da
		}
	}
	if readyFirst && a.ready != b.ready {
		return a.ready
	}
	// A complete-series collection is valid, but an episode stream should
	// prefer a season pack or single episode. Keep complete collections
	// available at the bottom so they can still be tried.
	if a.completeSeries != b.completeSeries {
		return !a.completeSeries
	}
	// A fight night's main card before its prelims and early prelims.
	if pa, pb := fightPart(a.release.Title), fightPart(b.release.Title); pa != pb {
		return pa < pb
	}
	if series {
		if da, db := danishScore(a.release), danishScore(b.release); da != db {
			return da > db
		}
		if ra, rb := subtitleEvidenceRank(a.release.subtitleLabel()), subtitleEvidenceRank(b.release.subtitleLabel()); ra != rb {
			return ra > rb
		}
		// A season pack before single episodes: one grab covers the season.
		if pa, pb := preferredPack(a), preferredPack(b); pa != pb {
			return pa
		}
	}
	qa, qb := qualityOrder(a.release), qualityOrder(b.release)
	if qa.resolution != qb.resolution {
		return qa.resolution > qb.resolution
	}
	// Within the same resolution, Danish speech or subtitle evidence comes
	// ahead of source/REMUX, and releases observed without Danish rank below
	// unknown.
	if da, db := danishScore(a.release), danishScore(b.release); da != db {
		return da > db
	}
	ra := subtitleEvidenceRank(a.release.subtitleLabel())
	rb := subtitleEvidenceRank(b.release.subtitleLabel())
	if (ra < 0) != (rb < 0) {
		return ra >= 0
	}
	// A file every TV shows correctly before Dolby Vision without an
	// HDR10 fallback, which only Dolby Vision players show right.
	if na, nb := needsDolbyVision(a.release), needsDolbyVision(b.release); na != nb {
		return nb
	}
	// Quality next: source, HDR and audio. Exact bitrate/size ties are
	// decided later so measured group reliability can break them.
	if cmp := compareQualityCore(qa, qb); cmp != 0 {
		return cmp > 0
	}
	// A release group with a reliable measured record across titles wins a
	// tie, and a group with many unreadable uploads is demoted below neutral
	// groups. Hard language, device and quality rules above are unchanged.
	if a.groupRank != b.groupRank {
		return a.groupRank > b.groupRank
	}
	if cmp := compareQuality(qa, qb); cmp != 0 {
		return cmp > 0
	}
	// For equal quality, prefer a prepared/verified copy, then subtitle
	// evidence, then the larger file.
	if a.ready != b.ready {
		return a.ready
	}
	if a.verified != b.verified {
		return a.verified
	}
	if ra != rb {
		return ra > rb
	}
	return a.size > b.size
}

// recommendedMinResolution keeps the Danish-first pick from choosing a
// low-quality copy: Danish evidence only outranks resolution among files of
// at least 720p (qualityOrder resolution 3), unless there are none.
const recommendedMinResolution = 3

// recommendedKind is the best eligible file: highest Danish speech/subtitle
// evidence first, then highest resolution, then the existing list order.
// Complete series packs and a fight night's prelims only count when nothing
// else is there.
//
// In a series list a season pack wins at equal Danish evidence (score and
// subtitle evidence).
func recommendedKind(entries []streamEntry, series bool) int {
	hasGood := false
	for _, entry := range entries {
		if !entry.completeSeries && fightPart(entry.release.Title) == 0 && qualityOrder(entry.release).resolution >= recommendedMinResolution {
			hasGood = true
			break
		}
	}
	eligible := func(e streamEntry) bool {
		return !e.completeSeries && fightPart(e.release.Title) == 0 && (!hasGood || qualityOrder(e.release).resolution >= recommendedMinResolution)
	}
	pick, pickScore, pickSub, pickRes, pickPack := -1, -1, 0, -1, false
	for i, entry := range entries {
		if !eligible(entry) {
			continue
		}
		score := danishScore(entry.release)
		res := qualityOrder(entry.release).resolution
		sub, pack := 0, false
		if series {
			sub, pack = subtitleEvidenceRank(entry.release.subtitleLabel()), preferredPack(entry)
		}
		// Danish evidence first; in a series list then a season pack (one
		// grab covers the season); then resolution; then a file every TV
		// shows right beats Dolby Vision without an HDR10 fallback.
		better := pick < 0 || score > pickScore || score == pickScore && sub > pickSub ||
			score == pickScore && sub == pickSub && pack && !pickPack ||
			score == pickScore && sub == pickSub && pack == pickPack && (res > pickRes ||
				res == pickRes && needsDolbyVision(entries[pick].release) && !needsDolbyVision(entry.release))
		if better {
			pick, pickScore, pickSub, pickRes, pickPack = i, score, sub, res, pack
		}
	}
	if pick < 0 {
		return 0
	}
	return pick
}

// smallerCopy finds the smallest WEB or Blu-ray 1080p file that is clearly
// lighter than the recommended one. It prefers a copy with the same Danish
// evidence as the recommended file, and when the recommended file is 4K it
// falls back to the best lighter 1080p copy so devices that cannot play 4K
// still get a playable option.
func smallerCopy(entries []streamEntry, taken map[int]cardRole, pick int, kind string) (int, bool) {
	rec := entries[pick]
	recIs4K := qualityOrder(rec.release).resolution >= 6
	// A season pack's size is the whole season's: no single file compares.
	if rec.size <= 0 || isSeasonPackEntry(rec) || (!recIs4K && len(entries) < 4) || len(entries) < 2 {
		return 0, false
	}
	floor := int64(2 << 30)
	if kind == "series" {
		floor = 400 << 20
	}
	want := danishScore(rec.release)
	pickWithMinDanish := func(minDanish int) (int, bool) {
		found, bestScore, bestSize := -1, -1, int64(0)
		for i, entry := range entries {
			if _, ok := taken[i]; ok || entry.completeSeries || isSeasonPackEntry(entry) || entry.size < floor || float64(entry.size) > smallerShare*float64(rec.size) {
				continue
			}
			q := qualityOrder(entry.release)
			score := danishScore(entry.release)
			if q.resolution != 4 || q.source < 3 || score < minDanish || fightPart(entry.release.Title) != 0 || needsDolbyVision(entry.release) {
				continue
			}
			if found < 0 || score > bestScore || score == bestScore && entry.size < bestSize {
				found, bestScore, bestSize = i, score, entry.size
			}
		}
		return found, found >= 0
	}
	if idx, ok := pickWithMinDanish(want); ok {
		return idx, true
	}
	if recIs4K && want > 0 {
		return pickWithMinDanish(0)
	}
	return 0, false
}

// Card limits per resolution, after the highlighted cards. The list is kept
// short for the family (▶ Afspil and a few alternatives, maxUsenetStreams in
// all); a 4K-heavy list still offers 1080p files, and files that would look
// the same on screen are shown once. Every other release stays registered as
// an automatic fallback behind the shown cards (rememberRanks).
const (
	max4KCards    = 4
	max1080pCards = 4
	maxOtherCards = 2
	maxLookAlikes = 1
)

func trimCards(streams []map[string]any, entries []streamEntry, roles []cardRole, limit int) []map[string]any {
	out := []map[string]any{}
	perTier := map[int]int{}
	looks := map[string]int{}
	// A fight night's prelims and early prelims are separate broadcasts: the
	// first card of each part is always kept, even past the limit.
	parts := map[int]bool{}
	for i, stream := range streams {
		part := fightPart(entries[i].release.Title)
		first := !parts[part]
		if len(out) >= limit {
			if first {
				parts[part] = true
				out = append(out, stream)
			}
			continue
		}
		look := fmt.Sprint(stream["name"], "|", sizeSuffix.ReplaceAllString(fmt.Sprint(stream["title"]), ""))
		if roles[i] != cardPlain {
			looks[look]++
			parts[part] = true
			out = append(out, stream)
			continue
		}
		tier, cap := 0, maxOtherCards
		switch qualityOrder(entries[i].release).resolution {
		case 6:
			tier, cap = 6, max4KCards
		case 4:
			tier, cap = 4, max1080pCards
		case 3:
			tier = 3 // 1440p files cannot exhaust the 720p alternatives.
		}
		if !first && (perTier[tier] >= cap || looks[look] >= maxLookAlikes) {
			continue
		}
		perTier[tier]++
		looks[look]++
		parts[part] = true
		out = append(out, stream)
	}
	return out
}

// sizeSuffix is the file size at the end of a card's text; two cards that
// differ only in it look alike.
var sizeSuffix = regexp.MustCompile(` · [0-9]+(,[0-9])? (MB|GB)$`)

// sameFileShare: two uploads of the same resolution whose sizes differ by at
// most this share are the same file posted twice ("-Aisha" and
// "-Aisha@RFX", or a name without the group). Only the indexer's NZB
// overhead differs.
const sameFileShare = 0.001

// mergeSameFiles keeps one card per file when the names differ. The kept
// card is a prepared one, else the one with the best Danish evidence.
func mergeSameFiles(entries []streamEntry) []streamEntry {
	out := make([]streamEntry, 0, len(entries))
	for _, entry := range entries {
		dup := -1
		for i, kept := range out {
			if entry.size > 0 && kept.size > 0 && qualityFromFacts(entry.release) == qualityFromFacts(kept.release) &&
				entry.completeSeries == kept.completeSeries &&
				math.Abs(float64(entry.size-kept.size)) <= sameFileShare*float64(max(entry.size, kept.size)) {
				dup = i
				break
			}
		}
		if dup < 0 {
			out = append(out, entry)
			continue
		}
		kept := out[dup]
		measured, keptMeasured := isMeasured(entry.release), isMeasured(kept.release)
		better := entry.ready && !kept.ready ||
			entry.ready == kept.ready && (measured && !keptMeasured ||
				measured == keptMeasured && danishScore(entry.release) > danishScore(kept.release))
		if better {
			out[dup] = entry
		}
	}
	return out
}

// wholeSeriesTag marks a whole-series collection named without a season
// range (Show.Complete.Series).
var wholeSeriesTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])complete[.\s_-]+series(?:[.\s_-]|$)`)

// preferredPack is a season pack of at least 720p that every TV shows right.
// One grab covers the whole season and every next episode is then already
// prepared, so it comes before single episodes of the same Danish evidence.
// Not a whole-series pack, and never a few episodes (S01E01-E02), even when
// Media Manager guessed it to be a season pack.
func preferredPack(e streamEntry) bool {
	r := e.release
	scoped := r.value("release_scope") == "season_pack"
	if e.completeSeries || multiSeasonTag.MatchString(r.Title) || wholeSeriesTag.MatchString(r.Title) ||
		episodeRangeTag.MatchString(r.Title) || needsDolbyVision(r) {
		return false
	}
	return (scoped || isSeasonPack(r.Title)) && qualityOrder(r).resolution >= recommendedMinResolution
}
