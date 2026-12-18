package postgres

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"uuid"
)

func nullString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func nullableYear(value *uint16) any {
	if value == nil {
		return nil
	}
	return int16(*value)
}

func packExpectationDigest(mediaID uuid.UUID, season SeerrSeason) []byte {
	hash := sha256.New()
	fmt.Fprintf(hash, "expectation-v1\x00%s\x00%d\x00", mediaID.String(), season.Number)
	sort.Slice(season.Episodes, func(i, j int) bool { return season.Episodes[i].Number < season.Episodes[j].Number })
	for _, episode := range season.Episodes {
		fmt.Fprintf(hash, "%d\x00%s\x00%s\x00", episode.Number, episode.ProviderID, episode.Title)
	}
	return hash.Sum(nil)
}
