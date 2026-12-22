package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"

	"github.com/media-manager/media-manager/internal/catalog"
)

type Integration = dbcore.Integration

type LibraryRoot struct {
	ID                uuid.UUID         `json:"id"`
	MediaKind         catalog.MediaKind `json:"media_kind"`
	Name              string            `json:"name"`
	DestinationRoot   string            `json:"destination_root"`
	PlexVisibleRoot   string            `json:"plex_visible_root"`
	SourceVisibleRoot string            `json:"source_visible_root"`
	PlexInstanceID    *uuid.UUID        `json:"plex_instance_id,omitempty"`
	PlexLibraryID     string            `json:"plex_library_id,omitempty"`
	Default           bool              `json:"is_default"`
	Enabled           bool              `json:"enabled"`
	// Edition is "standard" (every ordinary library) or "4k". A title can be
	// kept once per edition; a 4K root is only used for 4K requests, cannot be
	// a default and keeps its edition for life.
	Edition string `json:"edition,omitempty"`
}

// Library editions.
const (
	EditionStandard = "standard"
	Edition4K       = "4k"
)

// ValidEdition reports whether edition names a library edition.
func ValidEdition(edition string) bool {
	return edition == EditionStandard || edition == Edition4K
}

type QualityProfile struct {
	ID              uuid.UUID         `json:"id"`
	MediaKind       catalog.MediaKind `json:"media_kind"`
	Name            string            `json:"name"`
	PolicyVersion   uint64            `json:"policy_version"`
	Policy          json.RawMessage   `json:"policy"`
	UpgradesEnabled bool              `json:"upgrades_enabled"`
	Default         bool              `json:"is_default"`
	Enabled         bool              `json:"enabled"`
}

var ErrDuplicateIndexerURL = errors.New("Newznab endpoint already exists")

func (store *Store) CreateIntegration(ctx context.Context, integration Integration) (Integration, error) {
	if integration.ID == (uuid.UUID{}) {
		integration.ID = uuid.NewV7()
	}
	integration.Kind, integration.Name, integration.SecretRef = strings.ToLower(strings.TrimSpace(integration.Kind)), strings.TrimSpace(integration.Name), strings.TrimSpace(integration.SecretRef)
	var configObject map[string]any
	if integration.Name == "" || !allowedIntegration(integration.Kind) || json.Unmarshal(integration.Config, &configObject) != nil || configObject == nil {
		return Integration{}, errors.New("invalid integration")
	}
	// A sealed secret belongs to the integration it was saved for; it is set
	// only by PUT .../secret, never named by a new integration.
	if strings.HasPrefix(integration.SecretRef, "sealed:") {
		return Integration{}, errors.New("invalid integration: save the secret with PUT /api/v1/settings/integrations/{id}/secret")
	}
	if ServerOnlySecretReference(integration.SecretRef) {
		return Integration{}, errors.New(serverOnlySecretMessage)
	}
	if err := checkServiceURL(integration.Kind, configObject); err != nil {
		return Integration{}, err
	}
	var newznabURL string
	if integration.Kind == "newznab" {
		canonical, endpoint, err := canonicalNewznabConfig(integration.Config, false)
		if err != nil {
			return Integration{}, err
		}
		integration.Config, newznabURL = canonical, endpoint
		integration.Enabled, integration.Default = false, false
	}
	now := time.Now().UTC()
	integration.CreatedAt, integration.UpdatedAt = now, now
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return Integration{}, err
	}
	defer transaction.Rollback(ctx)
	if integration.Kind == "newznab" {
		if _, err := transaction.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "newznab:"+newznabURL); err != nil {
			return Integration{}, err
		}
		exists, err := transaction.Query(ctx, `SELECT COALESCE(config->>'base_url',''),COALESCE(config->'allow_http','false'::jsonb)='true'::jsonb FROM integration_instances WHERE kind='newznab'`)
		if err != nil {
			return Integration{}, err
		}
		duplicate := false
		for exists.Next() {
			var configuredEndpoint string
			var allowHTTP bool
			if err := exists.Scan(&configuredEndpoint, &allowHTTP); err != nil {
				exists.Close()
				return Integration{}, err
			}
			canonicalEndpoint, err := canonicalNewznabEndpoint(configuredEndpoint, allowHTTP)
			if err == nil && canonicalEndpoint == newznabURL {
				duplicate = true
			}
		}
		exists.Close()
		if err := exists.Err(); err != nil {
			return Integration{}, err
		}
		if duplicate {
			return Integration{}, ErrDuplicateIndexerURL
		}
	}
	if integration.Default {
		if _, err := transaction.Exec(ctx, `UPDATE integration_instances SET is_default=false WHERE kind=$1`, integration.Kind); err != nil {
			return Integration{}, err
		}
	}
	_, err = transaction.Exec(ctx, `INSERT INTO integration_instances(id,kind,name,enabled,is_default,config,secret_ref,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$8)`, integration.ID.String(), integration.Kind, integration.Name, integration.Enabled, integration.Default, string(integration.Config), integration.SecretRef, now)
	if err != nil {
		return Integration{}, err
	}
	return integration, transaction.Commit(ctx)
}
