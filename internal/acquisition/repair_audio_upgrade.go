package acquisition

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

// Audio upgrades are paced: at most maxOpenAudioUpgrades search at a time,
// each sweep opens at most maxNewAudioUpgrades and identifies at most
// maxAudioUpgradeLookups older files through Plex and TMDB. Every open
// workflow searches every indexer, and many titles have no dub at all.
const (
	maxOpenAudioUpgrades   = 40
	maxNewAudioUpgrades    = 10
	maxAudioUpgradeLookups = 100
)

// plexAudioLanguage maps a canonical language to the ISO 639-2 code Plex
// filters audio tracks by.
var plexAudioLanguage = map[string]string{"da": "dan", "sv": "swe", "no": "nor", "nb": "nob", "en": "eng", "de": "ger", "fi": "fin"}

// audioUpgradeSweep opens upgrades for published files in library roots whose
// profile requires an audio language (the kids libraries require Danish) but
// that Plex reports without a track in that language. Movies go first. Only
// library symlinks into AltMount are upgraded; the old file plays until Plex
// confirms the replacement. Upgrades that found nothing are closed first so
// other files get their turn.
func (service *AltMountRepairService) audioUpgradeSweep(ctx context.Context, altMountID uuid.UUID) (map[string]int, error) {
	counts := map[string]int{}
	if service.PlexClientFor == nil {
		return counts, nil
	}
	now := time.Now().UTC()
	closed, err := service.Store.ExpireAudioUpgrades(ctx, now)
	if err != nil {
		return counts, err
	}
	if closed > 0 {
		counts["closed_not_found"] = closed
	}
	required, err := service.Store.RequiredAudioByRoot(ctx)
	if err != nil || len(required) == 0 {
		return counts, err
	}
	open, err := service.Store.OpenAudioUpgrades(ctx)
	if err != nil {
		return counts, err
	}
	budget := min(maxNewAudioUpgrades, maxOpenAudioUpgrades-open)
	if budget <= 0 {
		counts["at_capacity"] = open
		return counts, nil
	}
	lookups := maxAudioUpgradeLookups
	roots, err := service.Store.ListLibraryRoots(ctx)
	if err != nil {
		return counts, err
	}
	pairs := rootPathPairs(roots)
	sort.SliceStable(roots, func(i, j int) bool {
		return roots[i].MediaKind == catalog.KindMovie && roots[j].MediaKind != catalog.KindMovie
	})
	for _, root := range roots {
		target, ok := required[root.ID]
		code := plexAudioLanguage[target.Language]
		if !ok || code == "" || !root.Enabled || root.PlexLibraryID == "" || root.PlexInstanceID == nil || !filepath.IsAbs(root.SourceVisibleRoot) {
			continue
		}
		integration, err := service.Store.Integration(ctx, *root.PlexInstanceID)
		if err != nil {
			return counts, err
		}
		client, err := service.PlexClientFor(integration)
		if err != nil {
			return counts, err
		}
		locations, err := sectionLocations(ctx, client, root, pairs)
		if err != nil {
			return counts, err
		}
		items, err := client.ItemsWithoutAudioLanguage(ctx, root.PlexLibraryID, root.MediaKind == catalog.KindSeries, code)
		if err != nil {
			return counts, err
		}
		upgrade := postgres.AudioUpgrade(target)
		sourcePrefix := filepath.Clean(root.SourceVisibleRoot) + string(filepath.Separator)
		for _, item := range items {
			for _, media := range item.Media {
				for _, part := range media.Parts {
					if budget <= 0 {
						return counts, nil
					}
					link, ok := locateLibraryFile(locations, root, part.File)
					if !ok {
						counts["outside_library_folders"]++
						continue
					}
					if otherRootOwns(roots, root, filepath.Join(link.Location, link.Relative)) {
						// The other version of a merged Plex item (for example
						// the 4K file next to this root's 1080p file).
						counts["other_root_folder"]++
						continue
					}
					linkTarget, readErr := os.Readlink(filepath.Join(link.Location, link.Relative))
					if readErr != nil || !strings.HasPrefix(linkTarget, sourcePrefix) {
						// Only AltMount symlinks are replaced; a real file is never removed.
						counts["not_altmount_symlink"]++
						continue
					}
					link.Target = linkTarget
					path := strings.TrimPrefix(linkTarget, sourcePrefix)
					outcome, planErr := service.Store.PlanAudioUpgrade(ctx, altMountID, path, upgrade, now)
					if errors.Is(planErr, postgres.ErrConcurrentModification) {
						counts["retry_next_sweep"]++
						continue
					}
					if planErr != nil {
						return counts, planErr
					}
					if outcome == postgres.RepairUnmanaged {
						tracked, trackErr := service.Store.UnmanagedRepairTracked(ctx, link.Location, link.Relative, true, now)
						if trackErr != nil {
							return counts, trackErr
						}
						if tracked {
							counts["unmanaged_"+postgres.RepairAlreadyOpen]++
							continue
						}
						if lookups <= 0 {
							counts["unmanaged_next_sweep"]++
							continue
						}
						lookups--
						itemCopy := item
						outcome, planErr = service.planUnmanagedWithPlex(ctx, altMountID, 0, path, link, &target, client, &itemCopy)
						if planErr != nil {
							slog.Warn("Audio upgrade of an unmanaged file failed", "file", path, "error", planErr)
							counts["unmanaged_retry"]++
							continue
						}
						outcome = "unmanaged_" + outcome
					}
					counts[outcome]++
					if strings.HasSuffix(outcome, postgres.RepairOpened) || strings.HasSuffix(outcome, postgres.RepairAttached) {
						budget--
					}
				}
			}
		}
	}
	return counts, nil
}
