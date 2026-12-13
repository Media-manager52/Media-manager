package stremio

import (
	"maps"
	"strings"
)

const tvChoiceLimit = 4

// Keep real links only once, then choose the HD alternative before applying
// the four-card limit. A copy with unknown resolution never takes the HD slot.
func tvChoices(streams []map[string]any) []map[string]any {
	cards := make([]map[string]any, 0, len(streams))
	seen := make(map[string]bool, len(streams))
	for _, card := range streams {
		address, _ := card["url"].(string)
		if address == "" {
			address, _ = card["externalUrl"].(string)
		}
		if strings.TrimSpace(address) == "" || seen[address] {
			continue
		}
		seen[address] = true
		cards = append(cards, card)
	}
	if len(cards) > 1 {
		// If a library file has unknown quality, leave an already visible HD
		// choice in place. Otherwise save it from being cut off.
		hd, higher := pictureTiers(cards[:min(len(cards), tvChoiceLimit)])
		if higher && (!hd || aboveHD(streamResolution(cards[0]))) {
			promoteHD(cards)
		}
	}
	return labelChoices(cards[:min(len(cards), tvChoiceLimit)])
}

func labelChoices(cards []map[string]any) []map[string]any {
	for i, card := range cards {
		cards[i] = maps.Clone(card)
		name, _ := card["name"].(string)
		// The recommendation can move after library merge or device ordering.
		// Only the final first choice should light the recommendation badge.
		words := strings.Split(strings.TrimSpace(name), " · ")
		clean := words[:0]
		for _, word := range words {
			if word != playLabel && word != "▶ Førstevalg" {
				clean = append(clean, word)
			}
		}
		name = strings.Join(clean, " · ")
		if i == 0 {
			name = joinNonEmpty(" · ", "▶ Førstevalg", name)
		} else if name == "" {
			name = "Ukendt kvalitet"
		}
		cards[i]["name"] = name
	}
	return cards
}

func aboveHD(res string) bool { return res == "1440p" || res == "2160p" }

func pictureTiers(cards []map[string]any) (hd, higher bool) {
	for _, card := range cards {
		res := streamResolution(card)
		hd = hd || isHD(res)
		higher = higher || aboveHD(res)
	}
	return hd, higher
}

func promoteHD(cards []map[string]any) {
	// Preserve the Danish speech block, even when it fills every visible slot.
	best, score := 0, 0
	for i := 1; i < len(cards); i++ {
		card := cards[i]
		res := streamResolution(card)
		name, _ := card["name"].(string)
		title, _ := card["title"].(string)
		if !isHD(res) || strings.Contains(name, "Prelims") || strings.Contains(title, dolbyVisionOnlyLabel) || strings.Contains(title, "Filmet i biografen") {
			continue
		}
		// Keep a distinct lighter copy for the last slot when the HD
		// alternative can preserve the same Danish evidence.
		rank := 1 + speechRank(card)*8
		if strings.Contains(title, "Danske undertekster") {
			rank += 4
		}
		if res == "1080p" {
			rank += 2
		}
		if !isSmallerCard(card) {
			rank++
		}
		if rank > score {
			best, score = i, rank
		}
	}
	if best == 0 {
		return
	}
	at := 1
	for at < best && speechRank(cards[at]) > speechRank(cards[best]) {
		at++
	}
	if best >= tvChoiceLimit && speechRank(cards[tvChoiceLimit-1]) > speechRank(cards[best]) {
		return
	}
	pick := cards[best]
	copy(cards[at+1:best+1], cards[at:best])
	cards[at] = pick
	// Keep the high-quality choice third and a distinct lighter file
	// fourth. Never remove a ready or better dubbed choice for this.
	last := tvChoiceLimit - 1
	if at != 1 || len(cards) < tvChoiceLimit || isSmallerCard(pick) {
		return
	}
	for i, card := range cards[2:] {
		if !isSmallerCard(card) {
			continue
		}
		idx := i + 2
		if idx == last || speechRank(cards[last]) != speechRank(card) || anyStartsAtOnce(cards[last:last+1]) {
			return
		}
		cards[idx], cards[last] = cards[last], cards[idx]
		return
	}
}

func isSmallerCard(card map[string]any) bool {
	name, _ := card["name"].(string)
	return strings.Contains(name, smallerFile)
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
