package stremio

import (
	"maps"
	"strings"
)

const tvChoiceLimit = 4

// Keep distinct ranked choices and their original language evidence. When every
// top choice is 4K, reserve the last visible slot for the best non-4K (1080p or
// 720p) alternative so devices that cannot decode 4K always have a playable
// copy right in the list.
func tvChoices(streams []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, tvChoiceLimit)
	seen := make(map[string]bool, tvChoiceLimit)
	var remaining []map[string]any
	for _, card := range streams {
		address, _ := card["url"].(string)
		if address == "" {
			address, _ = card["externalUrl"].(string)
		}
		if strings.TrimSpace(address) == "" || seen[address] {
			continue
		}
		seen[address] = true
		if len(out) < tvChoiceLimit {
			out = append(out, maps.Clone(card))
		} else {
			remaining = append(remaining, card)
		}
	}
	if len(out) == tvChoiceLimit && len(remaining) > 0 && allStreams4K(out) {
		lastNeedsDanishSpeech := streamHasDanishSpeech(out[tvChoiceLimit-1])
		if fallback, ok := bestNon4KChoice(remaining, lastNeedsDanishSpeech); ok {
			out[tvChoiceLimit-1] = maps.Clone(fallback)
		}
	}
	if len(out) > 0 {
		name, _ := out[0]["name"].(string)
		trimmed := strings.TrimSpace(name)
		switch {
		case trimmed == playLabel:
			out[0]["name"] = "▶ Førstevalg"
		case strings.HasPrefix(trimmed, playLabel+" · "):
			out[0]["name"] = "▶ Førstevalg · " + strings.TrimPrefix(trimmed, playLabel+" · ")
		default:
			out[0]["name"] = "▶ Førstevalg · " + trimmed
		}
	}
	return out
}

func allStreams4K(cards []map[string]any) bool {
	for _, card := range cards {
		if !streamIs4K(card) {
			return false
		}
	}
	return len(cards) > 0
}

func streamIs4K(card map[string]any) bool {
	if hints, ok := card["behaviorHints"].(map[string]any); ok {
		if group, _ := hints["bingeGroup"].(string); strings.HasSuffix(group, "-2160p") {
			return true
		}
		if filename, _ := hints["filename"].(string); strings.Contains(strings.ToLower(filename), "2160p") {
			return true
		}
	}
	name, _ := card["name"].(string)
	return strings.Contains(name, "4K") || strings.Contains(strings.ToLower(name), "2160p")
}

func streamHasDanishSpeech(card map[string]any) bool {
	name, _ := card["name"].(string)
	title, _ := card["title"].(string)
	return strings.Contains(name, "Dansk tale") || strings.Contains(title, "Dansk tale")
}

func non4KPreference(card map[string]any) int {
	if streamIs4K(card) {
		return 0
	}
	if hints, ok := card["behaviorHints"].(map[string]any); ok {
		if group, _ := hints["bingeGroup"].(string); strings.HasSuffix(group, "-1080p") {
			return 3
		} else if strings.HasSuffix(group, "-720p") {
			return 2
		}
	}
	name, _ := card["name"].(string)
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "1080p"):
		return 3
	case strings.Contains(lower, "720p"):
		return 2
	default:
		return 1
	}
}

func bestNon4KChoice(cards []map[string]any, requireDanishSpeech bool) (map[string]any, bool) {
	bestIdx, bestRank := -1, 0
	for i, card := range cards {
		rank := non4KPreference(card)
		if rank == 0 {
			continue
		}
		if requireDanishSpeech && !streamHasDanishSpeech(card) {
			continue
		}
		if rank > bestRank {
			bestIdx, bestRank = i, rank
		}
	}
	if bestIdx < 0 {
		return nil, false
	}
	return cards[bestIdx], true
}

// Final order depends on library files, profile ordering and TV capabilities.
// Preserve the other candidates as last resorts after visible cards.
func (a *addon) tvChoices(streams []map[string]any) []map[string]any {
	cards := tvChoices(streams)
	u := a.usenet
	if u == nil {
		return cards
	}
	prefix := a.baseURL() + "/usenet/"
	u.mu.Lock()
	defer u.mu.Unlock()
	searchListID := ""
	for _, card := range streams {
		address, _ := card["url"].(string)
		id, ok := strings.CutPrefix(address, prefix)
		if !ok {
			continue
		}
		if info, ok := u.choices[id]; ok && info.listID != "" {
			searchListID = info.listID
			break
		}
	}
	for i, card := range cards {
		address, _ := card["url"].(string)
		id, ok := strings.CutPrefix(address, prefix)
		if !ok {
			continue
		}
		info, ok := u.choices[id]
		if !ok {
			continue
		}
		if info.listID == "" {
			if searchListID == "" {
				continue
			}
			info.listID = searchListID
		}
		info.rank = i + 1
		u.choices[id] = info
	}
	return cards
}
