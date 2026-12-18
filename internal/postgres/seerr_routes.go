package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

// A Seerr request carries the service root folder and profile the requester
// chose. Media Manager only knows its own library roots, so an owner-created
// route connects the two. When a request carries a folder without an enabled
// route, intake pauses instead of publishing into the wrong library.
var (
	ErrSeerrRouteUnmapped          = errors.New("Seerr request root folder has no Media Manager library route")
	ErrSeerrRouteTargetUnavailable = errors.New("the library root or quality profile mapped to this Seerr folder is unavailable")
	// ErrSeerrEditionMismatch: a 4K request's folder maps to a standard
	// library root, or a standard request's folder to a 4K root.
	ErrSeerrEditionMismatch = errors.New("the Seerr request and its library root are different editions (4K or standard)")
	// ErrSeerr4KRootMissing: a 4K request arrived but no enabled 4K library
	// root exists for its media kind.
	ErrSeerr4KRootMissing = errors.New("a 4K request needs an enabled 4K library root for its media kind")
)

type SeerrLibraryRoute struct {
	ID               uuid.UUID         `json:"id"`
	SeerrInstanceID  uuid.UUID         `json:"seerr_instance_id"`
	MediaKind        catalog.MediaKind `json:"media_kind"`
	RootFolder       string            `json:"root_folder"`
	LibraryRootID    uuid.UUID         `json:"library_root_id"`
	QualityProfileID *uuid.UUID        `json:"quality_profile_id,omitempty"`
	Enabled          bool              `json:"enabled"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// SeerrObservedFolder reports a root folder seen on a persisted Seerr request
// together with its current route, so the owner UI can prompt for the folders
// that still need mapping.
type SeerrObservedFolder struct {
	MediaKind        catalog.MediaKind `json:"media_kind"`
	RootFolder       string            `json:"root_folder"`
	RequestCount     int64             `json:"request_count"`
	LatestAt         time.Time         `json:"latest_at"`
	RouteID          *uuid.UUID        `json:"route_id,omitempty"`
	LibraryRootID    *uuid.UUID        `json:"library_root_id,omitempty"`
	QualityProfileID *uuid.UUID        `json:"quality_profile_id,omitempty"`
	Routed           bool              `json:"routed"`
}

func (store *Store) ListSeerrLibraryRoutes(ctx context.Context, instanceID uuid.UUID) ([]SeerrLibraryRoute, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text,seerr_instance_id::text,media_kind,root_folder,library_root_id::text,COALESCE(quality_profile_id::text,''),enabled,created_at,updated_at FROM seerr_library_routes WHERE seerr_instance_id=$1 ORDER BY media_kind,root_folder`, instanceID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var routes []SeerrLibraryRoute
	for rows.Next() {
		var route SeerrLibraryRoute
		var idText, instanceText, rootText, profileText string
		if err := rows.Scan(&idText, &instanceText, &route.MediaKind, &route.RootFolder, &rootText, &profileText, &route.Enabled, &route.CreatedAt, &route.UpdatedAt); err != nil {
			return nil, err
		}
		parsed, err := uuid.Parse(idText)
		if err != nil {
			return nil, err
		}
		route.ID = parsed
		if route.SeerrInstanceID, err = uuid.Parse(instanceText); err != nil {
			return nil, err
		}
		if route.LibraryRootID, err = uuid.Parse(rootText); err != nil {
			return nil, err
		}
		if profileText != "" {
			profile, err := uuid.Parse(profileText)
			if err != nil {
				return nil, err
			}
			route.QualityProfileID = &profile
		}
		routes = append(routes, route)
	}
	return routes, rows.Err()
}

func (store *Store) ListSeerrObservedFolders(ctx context.Context, instanceID uuid.UUID) ([]SeerrObservedFolder, error) {
	rows, err := store.Pool.Query(ctx, `SELECT snapshot.media_kind,snapshot.seerr_root_folder,count(*),max(snapshot.reconciled_at),route.id::text,route.library_root_id::text,COALESCE(route.quality_profile_id::text,''),route.enabled
		FROM seerr_request_snapshots snapshot
		LEFT JOIN seerr_library_routes route ON route.seerr_instance_id=snapshot.seerr_instance_id AND route.media_kind=snapshot.media_kind AND route.root_folder=snapshot.seerr_root_folder
		WHERE snapshot.seerr_instance_id=$1 AND snapshot.seerr_root_folder IS NOT NULL AND snapshot.seerr_root_folder <> ''
		GROUP BY snapshot.media_kind,snapshot.seerr_root_folder,route.id,route.library_root_id,route.quality_profile_id,route.enabled
		ORDER BY snapshot.media_kind,snapshot.seerr_root_folder`, instanceID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var folders []SeerrObservedFolder
	for rows.Next() {
		var folder SeerrObservedFolder
		var idText, rootText, profileText *string
		var routed *bool
		if err := rows.Scan(&folder.MediaKind, &folder.RootFolder, &folder.RequestCount, &folder.LatestAt, &idText, &rootText, &profileText, &routed); err != nil {
			return nil, err
		}
		if routed != nil {
			folder.Routed = *routed
		}
		if idText != nil {
			parsed, err := uuid.Parse(*idText)
			if err != nil {
				return nil, err
			}
			folder.RouteID = &parsed
		}
		if rootText != nil {
			parsed, err := uuid.Parse(*rootText)
			if err != nil {
				return nil, err
			}
			folder.LibraryRootID = &parsed
		}
		if profileText != nil && *profileText != "" {
			parsed, err := uuid.Parse(*profileText)
			if err != nil {
				return nil, err
			}
			folder.QualityProfileID = &parsed
		}
		folders = append(folders, folder)
	}
	return folders, rows.Err()
}

// UpsertSeerrLibraryRoute creates or updates the mapping for one Seerr root
// folder. The unique key is (instance, media kind, root folder), so saving the
// same folder again replaces its target and re-enables the route.
func (store *Store) UpsertSeerrLibraryRoute(ctx context.Context, route SeerrLibraryRoute, actor string) (SeerrLibraryRoute, error) {
	if route.MediaKind != catalog.KindMovie && route.MediaKind != catalog.KindSeries {
		return SeerrLibraryRoute{}, errors.New("Seerr route requires a movie or series media kind")
	}
	route.RootFolder = strings.TrimSpace(route.RootFolder)
	if route.RootFolder == "" || len(route.RootFolder) > 512 || strings.ContainsAny(route.RootFolder, "\x00\n\r") {
		return SeerrLibraryRoute{}, errors.New("Seerr root folder is invalid")
	}
	if route.LibraryRootID == (uuid.UUID{}) {
		return SeerrLibraryRoute{}, errors.New("Seerr route requires a library root")
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return SeerrLibraryRoute{}, err
	}
	defer transaction.Rollback(ctx)
	var kind string
	if err := transaction.QueryRow(ctx, `SELECT kind FROM integration_instances WHERE id=$1`, route.SeerrInstanceID.String()).Scan(&kind); errors.Is(err, pgx.ErrNoRows) {
		return SeerrLibraryRoute{}, ErrNotFound
	} else if err != nil {
		return SeerrLibraryRoute{}, err
	}
	if kind != "seerr" {
		return SeerrLibraryRoute{}, errors.New("integration is not a Seerr instance")
	}
	var rootKind catalog.MediaKind
	if err := transaction.QueryRow(ctx, `SELECT media_kind FROM library_roots WHERE id=$1`, route.LibraryRootID.String()).Scan(&rootKind); errors.Is(err, pgx.ErrNoRows) {
		return SeerrLibraryRoute{}, ErrNotFound
	} else if err != nil {
		return SeerrLibraryRoute{}, err
	}
	if rootKind != route.MediaKind {
		return SeerrLibraryRoute{}, errors.New("library root media kind does not match the route")
	}
	var profileValue any
	if route.QualityProfileID != nil {
		var profileKind catalog.MediaKind
		if err := transaction.QueryRow(ctx, `SELECT media_kind FROM quality_profiles WHERE id=$1`, route.QualityProfileID.String()).Scan(&profileKind); errors.Is(err, pgx.ErrNoRows) {
			return SeerrLibraryRoute{}, ErrNotFound
		} else if err != nil {
			return SeerrLibraryRoute{}, err
		}
		if profileKind != route.MediaKind {
			return SeerrLibraryRoute{}, errors.New("quality profile media kind does not match the route")
		}
		profileValue = route.QualityProfileID.String()
	}
	now := time.Now().UTC()
	if route.ID == (uuid.UUID{}) {
		route.ID = uuid.NewV7()
	}
	var idText string
	if err := transaction.QueryRow(ctx, `INSERT INTO seerr_library_routes(id,seerr_instance_id,media_kind,root_folder,library_root_id,quality_profile_id,enabled,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,true,$7,$7)
		ON CONFLICT (seerr_instance_id,media_kind,root_folder) DO UPDATE SET library_root_id=EXCLUDED.library_root_id,quality_profile_id=EXCLUDED.quality_profile_id,enabled=true,updated_at=EXCLUDED.updated_at
		RETURNING id::text,created_at`, route.ID.String(), route.SeerrInstanceID.String(), route.MediaKind, route.RootFolder, route.LibraryRootID.String(), profileValue, now).Scan(&idText, &route.CreatedAt); err != nil {
		return SeerrLibraryRoute{}, err
	}
	parsed, err := uuid.Parse(idText)
	if err != nil {
		return SeerrLibraryRoute{}, err
	}
	route.ID = parsed
	route.Enabled = true
	route.UpdatedAt = now
	detail, _ := json.Marshal(map[string]string{"media_kind": string(route.MediaKind), "root_folder": route.RootFolder, "library_root_id": route.LibraryRootID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'seerr.route_saved','seerr_library_route',$3,$4,$5)`, uuid.NewV7().String(), actor, route.ID.String(), string(detail), now); err != nil {
		return SeerrLibraryRoute{}, err
	}
	return route, transaction.Commit(ctx)
}

func (store *Store) DeleteSeerrLibraryRoute(ctx context.Context, instanceID, routeID uuid.UUID, actor string) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	command, err := transaction.Exec(ctx, `DELETE FROM seerr_library_routes WHERE id=$1 AND seerr_instance_id=$2`, routeID.String(), instanceID.String())
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	detail, _ := json.Marshal(map[string]string{"route_id": routeID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'seerr.route_removed','seerr_library_route',$3,$4,$5)`, uuid.NewV7().String(), actor, routeID.String(), string(detail), time.Now().UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
