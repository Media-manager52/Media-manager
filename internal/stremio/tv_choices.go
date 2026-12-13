package stremio

import (
	"maps"
	"strings"
)

const tvChoiceLimit = 4

// Keep distinct ranked choices and their original language evidence.
func tvChoices(streams []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, tvChoiceLimit)
	seen := make(map[string]bool, tvChoiceLimit)
	for _, card := range streams {
		if len(out) == tvChoiceLimit {
			break
		}
		address, _ := card["url"].(string)
		if address == "" {
			address, _ = card["externalUrl"].(string)
		}
		if strings.TrimSpace(address) == "" || seen[address] {
			continue
		}
		seen[address] = true
		card = maps.Clone(card)
		name, _ := card["name"].(string)
		if len(out) == 0 {
			trimmed := strings.TrimSpace(name)
			switch {
			case trimmed == playLabel:
				card["name"] = "▶ Førstevalg"
			case strings.HasPrefix(trimmed, playLabel+" · "):
				card["name"] = "▶ Førstevalg · " + strings.TrimPrefix(trimmed, playLabel+" · ")
			default:
				card["name"] = "▶ Førstevalg · " + trimmed
			}
		}
		out = append(out, card)
	}
	return out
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
