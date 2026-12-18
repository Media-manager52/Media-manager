package mediainfo

import (
	"sort"
	"strings"
)

func trackValues(tracks []Track, value func(Track) string) []string {
	items := make([]string, 0, len(tracks))
	for _, track := range tracks {
		items = append(items, value(track))
	}
	return normalizedList(items, 64, 64)
}

func normalizedList(values []string, maxItems, maxLength int) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = normalizedToken(value, maxLength)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
		if len(result) == maxItems {
			break
		}
	}
	sort.Strings(result)
	return result
}

func normalizedToken(value string, max int) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || len(value) > max {
		return ""
	}
	for _, character := range value {
		letter := character >= 'a' && character <= 'z'
		digit := character >= '0' && character <= '9'
		if !letter && !digit && !strings.ContainsRune("._-+", character) {
			return ""
		}
	}
	return value
}

func normalizedText(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) > max {
		value = value[:max]
	}
	return strings.Map(func(character rune) rune {
		if character < 0x20 && character != '\t' {
			return -1
		}
		return character
	}, value)
}

func explicitDisposition(value int) *bool {
	if value != 1 {
		return nil
	}
	result := true
	return &result
}
