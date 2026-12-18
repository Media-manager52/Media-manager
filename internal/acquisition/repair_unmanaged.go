package acquisition

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/plex"
	"github.com/media-manager/media-manager/internal/adapters/seerr"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

// planUnmanaged identifies one broken unmanaged symlink through Plex and opens
// a repair for it, or records why it cannot be repaired automatically. With
// audio set, the file is not broken but lacks the audio language its library
// requires, and the repair is an upgrade to a dubbed release.
func (service *AltMountRepairService) planUnmanaged(ctx context.Context, altMountID uuid.UUID, healthID int64, path string, link unmanagedLink, audio *postgres.AudioUpgradeRoot) (string, error) {
	return service.planUnmanagedWithPlex(ctx, altMountID, healthID, path, link, audio, nil, nil)
}

func (service *AltMountRepairService) planUnmanagedWithPlex(ctx context.Context, altMountID uuid.UUID, healthID int64, path string, link unmanagedLink, audio *postgres.AudioUpgradeRoot, client *plex.Client, knownItem *plex.Item) (string, error) {
	tracked, err := service.Store.UnmanagedRepairTracked(ctx, link.Location, link.Relative, audio != nil, time.Now().UTC())
	if err != nil {
		return "", err
	}
	if tracked {
		return postgres.RepairAlreadyOpen, nil
	}
	repair := postgres.UnmanagedRepair{AltMountID: altMountID, HealthID: healthID, FilePath: path, RootID: link.Root.ID, Location: link.Location, PlexLocation: link.PlexLocation, Relative: link.Relative, Target: link.Target, Kind: link.Root.MediaKind, ReleaseTitle: releaseTitleFromPath(path)}
	if audio != nil {
		repair.AudioLanguage = audio.Language
	}
	attention := func(detail string) (string, error) {
		if err := service.Store.RecordUnmanagedRepairAttention(ctx, repair, detail, time.Now().UTC()); err != nil {
			return "", err
		}
		return postgres.RepairNeedsAttention, nil
	}
	if client == nil {
		if link.Root.PlexInstanceID == nil {
			return attention("the library root has no Plex server to identify the title")
		}
		integration, err := service.Store.Integration(ctx, *link.Root.PlexInstanceID)
		if err != nil {
			return "", err
		}
		client, err = service.PlexClientFor(integration)
		if err != nil {
			return "", err
		}
	}
	var item plex.Item
	if knownItem != nil {
		item = *knownItem
	} else {
		plexPath := filepath.Join(link.PlexLocation, link.Relative)
		item, err = client.ItemAtPath(ctx, link.Root.PlexLibraryID, plexPath)
		if errors.Is(err, plex.ErrNotConfirmed) {
			return attention("Plex has no single item at " + plexPath)
		}
		if err != nil {
			return "", err
		}
	}
	identityItem := item
	if repair.Kind == catalog.KindSeries {
		season, seasonErr := strconv.Atoi(item.Season)
		episode, episodeErr := strconv.Atoi(item.Episode)
		if seasonErr != nil || episodeErr != nil || season < 0 || season > 999 || episode <= 0 || episode > 999 {
			return attention("Plex reports no season and episode number for the file")
		}
		repair.Season, repair.Episode = uint16(season), uint16(episode)
		if identityItem, err = client.Metadata(ctx, item.GrandparentRatingKey); err != nil {
			return "", err
		}
	} else if identityItem, err = client.Metadata(ctx, item.RatingKey); err != nil {
		return "", err
	}
	identities, tmdbID := plexIdentities(identityItem)
	if len(identities) == 0 {
		return attention("Plex has no TMDB, TVDB or IMDb identity for the title")
	}
	mediaID, found, archived, err := service.Store.MediaIDByIdentities(ctx, repair.Kind, identities)
	if err != nil {
		return "", err
	}
	if archived {
		repair.MediaID = mediaID
		return attention("the title is archived in Media Manager")
	}
	var language string
	if found {
		media, mediaErr := service.Store.GetMedia(ctx, mediaID)
		if mediaErr != nil {
			return "", mediaErr
		}
		if media.Metadata != nil {
			language = media.Metadata.OriginalLanguage
		}
		for _, identity := range media.Identities {
			if identity.Namespace == "tmdb" && identity.State == catalog.IdentityVerified {
				if parsed, parseErr := strconv.ParseInt(identity.Value, 10, 64); parseErr == nil {
					tmdbID = parsed
				}
			}
		}
	}
	if !found || repair.Kind == catalog.KindSeries {
		if service.Seerr == nil || tmdbID <= 0 {
			return attention("the title has no TMDB identity to look up its metadata")
		}
	}
	if repair.Kind == catalog.KindSeries {
		// The file follows Plex's episode numbering; Media Manager acquires by
		// TMDB numbering. Only repair when both agree on the air date.
		season, seasonErr := service.Seerr.SeasonMetadata(ctx, tmdbID, int16(repair.Season))
		if seasonErr != nil {
			return attention(fmt.Sprintf("TMDB has no season %d for the title", repair.Season))
		}
		var snapshot *seerr.EpisodeMetadata
		for index := range season.Episodes {
			if season.Episodes[index].EpisodeNumber == int16(repair.Episode) {
				snapshot = &season.Episodes[index]
			}
		}
		aired := strings.TrimSpace(item.AiredAt)
		if snapshot == nil || aired == "" || strings.TrimSpace(snapshot.AirDate) != aired {
			return attention(fmt.Sprintf("season %d episode %d could not be verified: Plex and TMDB disagree on the episode (numbering differs)", repair.Season, repair.Episode))
		}
		repair.Snapshot = postgres.ManualEpisode{Number: repair.Episode, ProviderID: "tmdb:" + strconv.FormatInt(snapshot.ID, 10), Title: snapshot.Name, AirDate: snapshot.AirDate}
	}
	if !found {
		mediaType := "movie"
		if repair.Kind == catalog.KindSeries {
			mediaType = "tv"
		}
		discovered, discoverErr := service.Metadata.Discover(ctx, service.Seerr, mediaType, tmdbID, time.Now().UTC())
		if discoverErr != nil {
			return "", discoverErr
		}
		if discovered.Year == nil {
			return attention("TMDB has no release year for the title")
		}
		item, itemErr := catalog.New(repair.Kind, discovered.Title, discovered.Year, discovered.Identities, time.Now().UTC())
		if itemErr != nil {
			return attention("the TMDB title could not be catalogued: " + itemErr.Error())
		}
		if discovered.Result.Metadata != nil {
			if item.Metadata, itemErr = catalog.NormalizeMetadata(discovered.Result.Metadata, time.Now().UTC()); itemErr != nil {
				return attention("the TMDB metadata could not be normalized")
			}
			language = item.Metadata.OriginalLanguage
		}
		// Catalogued together with the repair workflow in one transaction.
		repair.NewMedia = &item
	} else {
		repair.MediaID = mediaID
	}
	if audio != nil {
		if canonical, _ := languages.Canonical(language); canonical == audio.Language {
			// A title made in the required language: its own audio is that
			// language even when the track is untagged.
			if err := service.Store.RecordUnmanagedRepairSkipped(ctx, repair, "the title's original language is "+audio.Language+"; its own audio needs no upgrade", time.Now().UTC()); err != nil {
				return "", err
			}
			return postgres.RepairNotNeeded, nil
		}
		repair.ProfileID = audio.ProfileID
		return service.Store.PlanUnmanagedRepair(ctx, repair, time.Now().UTC())
	}
	if repair.ProfileID, err = service.Store.ResolveRepairProfile(ctx, repair.Kind, link.Root.ID, language); err != nil {
		return "", err
	}
	return service.Store.PlanUnmanagedRepair(ctx, repair, time.Now().UTC())
}

// plexIdentities converts Plex provider GUIDs to verified catalogue
// identities and returns the TMDB id when present.
func plexIdentities(item plex.Item) ([]catalog.ExternalIdentity, int64) {
	identities := []catalog.ExternalIdentity{}
	var tmdbID int64
	for _, guid := range item.GUIDs {
		namespace, value, ok := strings.Cut(guid.ID, "://")
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		switch namespace {
		case "tmdb", "tvdb", "imdb":
			identities = append(identities, catalog.ExternalIdentity{Namespace: namespace, Value: value, State: catalog.IdentityVerified, Source: "plex"})
			if namespace == "tmdb" {
				tmdbID, _ = strconv.ParseInt(value, 10, 64)
			}
		}
	}
	return identities, tmdbID
}

// HandleUnmanagedRemoval removes a broken unmanaged symlink after Plex
// confirmed its replacement, and asks Plex to rescan the folder. A link that
// no longer points at the corrupted file is left alone.
func (service *AltMountRepairService) HandleUnmanagedRemoval(ctx context.Context, event postgres.OutboxEvent) error {
	removal, err := service.Store.LoadUnmanagedRemoval(ctx, event.AggregateID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := library.RemoveSymlink(removal.DestinationRoot, removal.Relative, removal.Target); err != nil && !errors.Is(err, library.ErrCollision) {
		return err
	}
	if service.PlexClientFor != nil && removal.PlexLibraryID != "" {
		if integration, integrationErr := service.Store.Integration(ctx, removal.PlexInstanceID); integrationErr == nil {
			if client, clientErr := service.PlexClientFor(integration); clientErr == nil {
				_ = client.Refresh(ctx, removal.PlexLibraryID, filepath.Dir(filepath.Join(removal.PlexVisibleRoot, removal.Relative)))
			}
		}
	}
	return service.Store.CompleteUnmanagedRemoval(ctx, removal.RepairID, time.Now().UTC())
}
