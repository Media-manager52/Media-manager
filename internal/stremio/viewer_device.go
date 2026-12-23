package stremio

import (
	"cmp"
	"context"
	"math"
	"path"
	"slices"
	"strings"
)

const (
	Device4K     = "4k"
	DeviceHD     = "hd"
	DeviceMobile = "mobile"
)

// ValidDevice accepts an empty preference for existing and shared links.
func ValidDevice(device string) bool {
	switch device {
	case "", Device4K, DeviceHD, DeviceMobile:
		return true
	}
	return false
}

func viewerCacheSuffix(ctx context.Context) string {
	suffix := dolbyVisionCacheSuffix(ctx) + languageCacheSuffix(ctx)
	if d := viewerFrom(ctx).Device; d != "" && ValidDevice(d) {
		suffix += "|device:" + d
	}
	return suffix
}

// Both fileStream and releaseStream derive the group from qualityFromFacts.
// In particular an old filename must never override a measured resolution.
func streamResolution(card map[string]any) string {
	hints, _ := card["behaviorHints"].(map[string]any)
	group, _ := hints["bingeGroup"].(string)
	if i := strings.LastIndexByte(group, '-'); i >= 0 && resolutionRank(group[i+1:]) > 0 {
		return group[i+1:]
	}
	name, _ := card["name"].(string)
	if r := qualityFromText(strings.ToLower(name)); r != "" {
		return r
	}
	file, _ := hints["filename"].(string)
	return qualityFromText(strings.ToLower(file))
}

func isHD(res string) bool { return res == "1080p" || res == "1080i" || res == "720p" }

func speechRank(card map[string]any) int {
	name, _ := card["name"].(string)
	title, _ := card["title"].(string)
	if strings.Contains(name, confirmedSpeech) {
		return 2
	}
	if strings.Contains(name, "Dansk tale") || strings.Contains(title, "Dansk tale") {
		return 1
	}
	return 0
}

type viewingPreference struct {
	speech  int
	picture int
	audio   int
	hdr     int
	size    int64
}

// A preference changes order only. Keep the original ranking for ties, and
// compare sizes only for individual files, never a season total to an episode.
func devicePreference(card map[string]any, device string, kids bool) viewingPreference {
	p := viewingPreference{size: math.MaxInt64}
	name, _ := card["name"].(string)
	title, _ := card["title"].(string)
	if kids {
		p.speech = speechRank(card)
	}
	hints, _ := card["behaviorHints"].(map[string]any)
	filename, _ := hints["filename"].(string)
	if strings.Contains(name, "Prelims") || cinemaCopy(strings.TrimSuffix(filename, path.Ext(filename))) || unwantedCard(title) {
		p.picture = -1
		return p
	}
	res := streamResolution(card)
	switch device {
	case Device4K:
		p.picture = resolutionRank(res)
		if strings.Contains(name, "HDR") || strings.Contains(name, "Dolby Vision") {
			p.hdr = 1
		}
		if strings.Contains(title, "Atmos") {
			p.audio = 1
		}
	case DeviceHD, DeviceMobile:
		if isHD(res) {
			p.picture = 2
			if device == DeviceHD && res == "1080p" {
				p.picture++
			}
			if strings.Contains(title, "AAC") || strings.Contains(title, "Dolby Digital") && !strings.Contains(title, "Dolby Digital+") || strings.Contains(title, "Stereo") {
				p.audio = 1
			}
			if device == DeviceMobile && !strings.Contains(title, "i én pakke") {
				size, _ := hints["videoSize"].(int64)
				if size > 0 {
					p.size = size
				}
			}
		} else if res == "480p" || res == "576p" {
			p.picture = 1
		}
	}
	return p
}

func orderForDevice(cards []map[string]any, device string, kids bool) {
	orderDeviceCandidates(cards, nil, nil, device, "", kids)
}

// orderForPreferences applies the viewer's own language, device and Dolby
// Vision-aware ordering. Kids keep their existing Danish-first default unless
// the person chose a language explicitly.
func orderForPreferences(cards []map[string]any, entries []streamEntry, roles []cardRole, device, language string, kids bool) {
	orderDeviceCandidates(cards, entries, roles, device, language, kids)
}

// When sorting before trimCards keep each card paired with its evidence and
// role. Otherwise similar-looking cards can discard the smaller mobile copy.
func orderDeviceCandidates(cards []map[string]any, entries []streamEntry, roles []cardRole, device, language string, kids bool) {
	if (device == "" && language == "") || len(cards) < 2 {
		return
	}
	type ranked struct {
		card     map[string]any
		pref     viewingPreference
		language int
		entry    streamEntry
		role     cardRole
	}
	rankedCards := make([]ranked, len(cards))
	for i, card := range cards {
		rankedCards[i] = ranked{card: card, pref: devicePreference(card, device, kids), language: languagePreferenceRank(card, language)}
		if entries != nil {
			rankedCards[i].entry, rankedCards[i].role = entries[i], roles[i]
		}
	}
	slices.SortStableFunc(rankedCards, func(a, b ranked) int {
		x, y := a.pref, b.pref
		// The person's explicit language choice comes first; unknown sizes
		// sort after known individual file sizes.
		return cmp.Or(cmp.Compare(b.language, a.language), cmp.Compare(y.speech, x.speech), cmp.Compare(y.picture, x.picture),
			cmp.Compare(x.size, y.size), cmp.Compare(y.hdr, x.hdr), cmp.Compare(y.audio, x.audio))
	})
	for i, r := range rankedCards {
		cards[i] = r.card
		if entries != nil {
			entries[i], roles[i] = r.entry, r.role
		}
	}
}
