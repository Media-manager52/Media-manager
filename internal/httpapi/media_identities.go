package httpapi

import (
	"regexp"
	"strconv"
	"strings"
)

// maxIdentityLookup bounds one batch identity lookup so a single request can
// never turn into an unbounded database scan. A request may carry up to this
// many TMDB IDs and this many IMDb IDs.
const maxIdentityLookup = 50

var imdbProviderID = regexp.MustCompile(`^tt[0-9]{7,12}$`)

// parseTMDBIDs canonicalizes a comma-separated list of positive numeric TMDB
// IDs and removes duplicates. It returns nil for an empty parameter and a
// message describing the first invalid value.
func parseTMDBIDs(raw string) ([]string, string) {
	if strings.TrimSpace(raw) == "" {
		return nil, ""
	}
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, "tmdb_ids must be a comma-separated list of positive numeric TMDB IDs"
		}
		canonical := strconv.FormatInt(parsed, 10)
		if _, ok := seen[canonical]; !ok {
			seen[canonical] = struct{}{}
			ids = append(ids, canonical)
		}
	}
	if len(ids) == 0 || len(ids) > maxIdentityLookup {
		return nil, "provide between 1 and 50 TMDB IDs"
	}
	return ids, ""
}

// parseIMDbIDs canonicalizes a comma-separated list of IMDb IDs (tt followed
// by 7 to 12 digits) and removes duplicates. It returns nil for an empty
// parameter.
func parseIMDbIDs(raw string) ([]string, string) {
	if strings.TrimSpace(raw) == "" {
		return nil, ""
	}
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		value := strings.ToLower(strings.TrimSpace(part))
		if value == "" {
			continue
		}
		if !imdbProviderID.MatchString(value) {
			return nil, "imdb_ids must be a comma-separated list of IMDb IDs (tt followed by 7 to 12 digits)"
		}
		if _, ok := seen[value]; !ok {
			seen[value] = struct{}{}
			ids = append(ids, value)
		}
	}
	if len(ids) == 0 || len(ids) > maxIdentityLookup {
		return nil, "provide between 1 and 50 IMDb IDs"
	}
	return ids, ""
}
