package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/adapters/plex"
	"github.com/media-manager/media-manager/internal/adapters/seerr"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/postgres"
)

// AltMountRepairService turns AltMount's corrupted-file reports into repairs.
// AltMount's own repair asks Radarr/Sonarr to replace a broken file; Media
// Manager is the acquisition system here, so it acquires the replacement
// itself (see Store.PlanAltMountRepair). AltMount content is never modified.
type AltMountRepairService struct {
	Store         *postgres.Store
	ResolveSecret SecretResolver
	Transport     http.RoundTripper
	// ListCorrupted overrides the AltMount client in tests.
	ListCorrupted func(ctx context.Context, integration postgres.Integration) ([]altmount.HealthItem, error)
	// Older content (library symlinks Media Manager did not publish) is
	// identified through Plex and, when the title is not catalogued yet,
	// TMDB through Seerr. Without these, only Media Manager publications are
	// repaired.
	PlexClientFor func(postgres.Integration) (*plex.Client, error)
	Seerr         SeerrMetadata
	Metadata      *metadataservice.Service
	// CheckMount, StatFile, ListPublications and PlanMissing override the
	// mount and store calls of the missing-file sweep in tests.
	CheckMount       func(root string) error
	StatFile         func(path string) error
	ListPublications func(ctx context.Context, altMountID uuid.UUID) ([]string, error)
	PlanMissing      func(ctx context.Context, altMountID uuid.UUID, filePath string, now time.Time) (string, error)

	missingMu sync.Mutex
	// missingSeen holds, per AltMount client, the publications whose file was
	// missing on the previous sweep.
	missingSeen map[uuid.UUID]map[string]bool
}

// SeerrMetadata is the Seerr lookup unmanaged repairs need.
type SeerrMetadata interface {
	Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error)
	SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error)
}

// HandleSweep plans a repair for every corrupted file AltMount reports for
// one AltMount client. Files outside Media Manager's AltMount category are
// not Media Manager publications and are skipped.
func (service *AltMountRepairService) HandleSweep(ctx context.Context, event postgres.OutboxEvent) error {
	var payload struct {
		IntegrationID string `json:"integration_id"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	integrationID, err := uuid.Parse(payload.IntegrationID)
	if err != nil {
		return errors.New("AltMount repair sweep has no valid integration")
	}
	integration, err := service.Store.Integration(ctx, integrationID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if integration.Kind != "altmount" || !integration.Enabled {
		return nil
	}
	var config altMountConfig
	if err := json.Unmarshal(integration.Config, &config); err != nil {
		return err
	}
	list := service.ListCorrupted
	if list == nil {
		list = service.listCorrupted
	}
	items, err := list(ctx, integration)
	if err != nil {
		return err
	}
	prefix := strings.Trim(strings.TrimSpace(config.Category), "/")
	counts := map[string]int{}
	var links map[string][]unmanagedLink
	for _, item := range items {
		path := strings.Trim(strings.TrimSpace(item.FilePath), "/")
		if prefix != "" && !strings.HasPrefix(path, prefix+"/") {
			if service.PlexClientFor == nil {
				counts["unmanaged_skipped"]++
				continue
			}
			if links == nil {
				if links, err = service.unmanagedLinkIndex(ctx); err != nil {
					return err
				}
			}
			for _, link := range links[path] {
				outcome, planErr := service.planUnmanaged(ctx, integration.ID, item.ID, path, link, nil)
				if planErr != nil {
					// One title's Plex or metadata lookup failing must not stop
					// the sweep; it is retried next sweep.
					slog.Warn("AltMount repair of an unmanaged file failed", "file", path, "error", planErr)
					counts["unmanaged_retry"]++
					continue
				}
				counts["unmanaged_"+outcome]++
			}
			if len(links[path]) == 0 {
				counts["unmanaged_unlinked"]++
			}
			continue
		}
		outcome, planErr := service.Store.PlanAltMountRepair(ctx, integration.ID, item.ID, path, time.Now().UTC())
		if errors.Is(planErr, postgres.ErrConcurrentModification) {
			counts["retry_next_sweep"]++
			continue
		}
		if planErr != nil {
			return planErr
		}
		counts[outcome]++
	}
	slog.Info("AltMount repair sweep", "integration", integration.Name, "corrupted", len(items), "outcomes", counts)
	if missing, err := service.missingFileSweep(ctx, integration.ID, config.LocalReadOnlyRoot); err != nil {
		return err
	} else if len(missing) > 0 {
		slog.Info("AltMount missing-file sweep", "integration", integration.Name, "outcomes", missing)
	}
	if integration.Default {
		upgrades, err := service.audioUpgradeSweep(ctx, integration.ID)
		if err != nil {
			return err
		}
		if len(upgrades) > 0 {
			slog.Info("Audio upgrade sweep", "outcomes", upgrades)
		}
	}
	return nil
}
