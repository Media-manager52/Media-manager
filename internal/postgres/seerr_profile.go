package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
)

func selectSeerrQualityProfile(ctx context.Context, transaction pgx.Tx, kind catalog.MediaKind, metadata *catalog.MediaMetadata) (string, error) {
	originalLanguage := ""
	if metadata != nil {
		originalLanguage, _ = languages.Canonical(metadata.OriginalLanguage)
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,is_default,policy FROM quality_profiles WHERE media_kind=$1 AND enabled ORDER BY is_default DESC,name,id`, kind)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	defaultProfile := ""
	matches := make([]string, 0, 1)
	for rows.Next() {
		var id string
		var isDefault bool
		var policy json.RawMessage
		if err := rows.Scan(&id, &isDefault, &policy); err != nil {
			return "", err
		}
		if isDefault {
			defaultProfile = id
		}
		if originalLanguage == "" {
			continue
		}
		var routing struct {
			Languages []string `json:"original_language_routing"`
		}
		if err := json.Unmarshal(policy, &routing); err != nil {
			return "", errors.New("quality profile policy is invalid")
		}
		for _, value := range routing.Languages {
			canonical, reliable := languages.Canonical(value)
			if reliable && canonical == originalLanguage {
				matches = append(matches, id)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(matches) > 1 {
		return "", ErrProfileRoutingAmbiguous
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if defaultProfile == "" {
		return "", ErrDefaultsMissing
	}
	return defaultProfile, nil
}

func seerrPreRetrievalState(state string) bool {
	switch state {
	case "monitored", "waiting", "searching", "candidate_selected", "held", "blocked":
		return true
	default:
		return false
	}
}

func seerrSeasonByNumber(seasons []SeerrSeason, number int16) *SeerrSeason {
	for index := range seasons {
		if seasons[index].Number == number {
			return &seasons[index]
		}
	}
	return nil
}
