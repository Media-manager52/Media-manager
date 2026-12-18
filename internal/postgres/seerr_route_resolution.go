package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/servarr"
)

// resolveSeerrLibraryRoute returns the library root and optional quality
// profile mapped to the Seerr root folder carried by the request. An empty
// profile means the caller keeps the existing original-language routing.
func resolveSeerrLibraryRoute(ctx context.Context, transaction pgx.Tx, intake SeerrIntake) (string, string, error) {
	if servarr.IsAutoRootPath(intake.RootFolder) {
		return resolveSeerrAutoRoute(ctx, transaction, intake)
	}
	var routeRoot, routeProfile string
	err := transaction.QueryRow(ctx, `SELECT library_root_id::text,COALESCE(quality_profile_id::text,'') FROM seerr_library_routes WHERE seerr_instance_id=$1 AND media_kind=$2 AND root_folder=$3 AND enabled`, intake.InstanceID, intake.Kind, intake.RootFolder).Scan(&routeRoot, &routeProfile)
	if errors.Is(err, pgx.ErrNoRows) {
		// Media Manager can itself be the Radarr/Sonarr server Seerr talks to
		// (see internal/servarr). In that mode Seerr sends the library root's
		// destination path as rootFolderPath, so match it directly.
		err = transaction.QueryRow(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.destination_root=$2 AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.id LIMIT 1`, intake.Kind, intake.RootFolder).Scan(&routeRoot)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", ErrSeerrRouteUnmapped
		}
		if err != nil {
			return "", "", err
		}
		routeProfile = ""
	} else if err != nil {
		return "", "", err
	}
	var rootReady bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.id=$1 AND root.media_kind=$2 AND root.enabled AND root.plex_library_id IS NOT NULL)`, routeRoot, intake.Kind).Scan(&rootReady); err != nil {
		return "", "", err
	}
	if !rootReady {
		return "", "", ErrSeerrRouteTargetUnavailable
	}
	if routeProfile != "" {
		var profileReady bool
		if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM quality_profiles WHERE id=$1 AND media_kind=$2 AND enabled)`, routeProfile, intake.Kind).Scan(&profileReady); err != nil {
			return "", "", err
		}
		if !profileReady {
			return "", "", ErrSeerrRouteTargetUnavailable
		}
	}
	return routeRoot, routeProfile, nil
}

const (
	autoRouteKids        = "kids"
	autoRouteDocumentary = "documentary"
	autoRouteHoliday     = "holiday"
	autoRouteDanish      = "danish"
	autoRouteDefault     = "default"
)

// classifySeerrAutoRoute maps metadata to the Auto routing category. The
// order is deliberate: kids content wins over holiday and original language.
func classifySeerrAutoRoute(metadata *catalog.MediaMetadata) string {
	if metadata == nil {
		return autoRouteDefault
	}
	for _, genre := range metadata.Genres {
		switch strings.ToLower(strings.TrimSpace(genre)) {
		case "family", "kids":
			return autoRouteKids
		}
	}
	for _, genre := range metadata.Genres {
		if strings.EqualFold(strings.TrimSpace(genre), "documentary") {
			return autoRouteDocumentary
		}
	}
	for _, keyword := range metadata.Keywords {
		normalized := strings.ToLower(strings.TrimSpace(keyword))
		if strings.Contains(normalized, "christmas") || normalized == "holiday" {
			return autoRouteHoliday
		}
	}
	if language, reliable := languages.Canonical(metadata.OriginalLanguage); reliable && language == "da" {
		return autoRouteDanish
	}
	return autoRouteDefault
}

// resolveSeerrAutoRoute maps the single Auto root to a themed library root
// and, for kids content, to the profile that does not require Danish subtitles.
func resolveSeerrAutoRoute(ctx context.Context, transaction pgx.Tx, intake SeerrIntake) (string, string, error) {
	category := classifySeerrAutoRoute(intake.Metadata)
	rootText, err := selectAutoRouteRoot(ctx, transaction, intake.Kind, autoRouteRootName(intake.Kind, category))
	if err != nil {
		return "", "", err
	}
	if category != autoRouteKids {
		return rootText, "", nil
	}
	profileText, err := selectNoRequiredSubtitleProfile(ctx, transaction, intake.Kind)
	if err != nil {
		return "", "", err
	}
	return rootText, profileText, nil
}
