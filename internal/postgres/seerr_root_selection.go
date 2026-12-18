package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/servarr"
)

// autoRouteRootName returns the themed library root name for a category. An
// empty name means the kind's default root.
func autoRouteRootName(kind catalog.MediaKind, category string) string {
	if kind == catalog.KindSeries {
		switch category {
		case autoRouteKids:
			return "Børn Serier"
		case autoRouteDocumentary:
			return "Dokumentar Serie"
		case autoRouteHoliday:
			return "Julekalender"
		case autoRouteDanish:
			return "Dansk Tv-Serier"
		}
		return ""
	}
	switch category {
	case autoRouteKids:
		return "Børn Film"
	case autoRouteDocumentary:
		return "Dokumentar"
	case autoRouteHoliday:
		return "Julefilm"
	case autoRouteDanish:
		return "Danske Film"
	}
	return ""
}

// selectAutoRouteRoot resolves a themed root by name and falls back to the
// kind's default root when the themed root is missing or unavailable.
func selectAutoRouteRoot(ctx context.Context, transaction pgx.Tx, kind catalog.MediaKind, name string) (string, error) {
	var rootText string
	if strings.TrimSpace(name) != "" {
		err := transaction.QueryRow(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.name=$2 AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.id LIMIT 1`, kind, name).Scan(&rootText)
		if err == nil {
			return rootText, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	err := transaction.QueryRow(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.is_default AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.id LIMIT 1`, kind).Scan(&rootText)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSeerrRouteTargetUnavailable
	}
	return rootText, err
}

// selectNoRequiredSubtitleProfile returns the enabled profile for a kind that
// does not require any subtitle language, preferring one that requires Danish
// audio (the kids profile), then one routed for Danish originals. It returns
// an empty string when no such profile exists.
func selectNoRequiredSubtitleProfile(ctx context.Context, transaction pgx.Tx, kind catalog.MediaKind) (string, error) {
	rows, err := transaction.Query(ctx, `SELECT id::text,policy FROM quality_profiles WHERE media_kind=$1 AND enabled ORDER BY is_default DESC,name,id`, kind)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	fallback, danishOriginal := "", ""
	for rows.Next() {
		var idText string
		var policy json.RawMessage
		if err := rows.Scan(&idText, &policy); err != nil {
			return "", err
		}
		var routing struct {
			Required      []string `json:"required_subtitle_languages"`
			Languages     []string `json:"original_language_routing"`
			RequiredAudio []string `json:"required_audio_languages"`
		}
		if err := json.Unmarshal(policy, &routing); err != nil {
			return "", errors.New("quality profile policy is invalid")
		}
		if len(routing.Required) != 0 {
			continue
		}
		// A profile requiring Danish audio (a dub) is the kids profile.
		for _, value := range routing.RequiredAudio {
			if canonical, reliable := languages.Canonical(value); reliable && canonical == "da" {
				return idText, nil
			}
		}
		for _, value := range routing.Languages {
			if canonical, reliable := languages.Canonical(value); reliable && canonical == "da" && danishOriginal == "" {
				danishOriginal = idText
			}
		}
		if fallback == "" {
			fallback = idText
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if danishOriginal != "" {
		return danishOriginal, nil
	}
	return fallback, nil
}

// selectSeerrProfileBySyntheticID resolves the quality-profile id Seerr got
// from Media Manager's servarr API back to the Media Manager profile. Old
// Seerr server rows keep small *arr profile ids, which never match; intake then
// falls back to original-language routing.
func selectSeerrProfileBySyntheticID(ctx context.Context, transaction pgx.Tx, kind catalog.MediaKind, profileID int) (string, error) {
	if profileID <= 0 {
		return "", nil
	}
	rows, err := transaction.Query(ctx, `SELECT id::text FROM quality_profiles WHERE media_kind=$1 AND enabled ORDER BY is_default DESC,name,id`, kind)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var idText string
		if err := rows.Scan(&idText); err != nil {
			return "", err
		}
		parsed, err := uuid.Parse(idText)
		if err != nil {
			return "", err
		}
		if servarr.SyntheticID("profile", parsed.String()) == profileID {
			return idText, nil
		}
	}
	return "", rows.Err()
}
