package postgres

import (
	"regexp"
	"strings"
)

var slugToken = regexp.MustCompile(`[^a-z0-9]+`)

func releaseSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = slugToken.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-")
	if len(value) > 80 {
		value = value[:80]
	}
	if value == "" {
		return "release"
	}
	return value
}
