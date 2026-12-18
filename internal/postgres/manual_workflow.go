package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) insertManualWorkflow(ctx context.Context, transaction pgx.Tx, workflow workflows.Workflow, variant string, search bool) error {
	if _, err := transaction.Exec(ctx, `INSERT INTO workflows(id,media_id,state,root_id,quality_profile_id,download_client_id,variant,revision,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, workflow.ID.String(), workflow.MediaID.String(), workflow.State, workflow.RootID.String(), workflow.QualityProfileID.String(), workflow.DownloadClientID.String(), variant, int64(workflow.Revision), workflow.CreatedAt, workflow.UpdatedAt); err != nil {
		return err
	}
	if err := store.insertInitialAcquisitionRound(ctx, transaction, workflow.ID, workflow.MediaID, workflow.QualityProfileID, variant, workflow.CreatedAt); err != nil {
		return err
	}
	if search {
		payload, _ := json.Marshal(map[string]string{"workflow_id": workflow.ID.String(), "variant": variant})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,1,'workflow.search_requested',$3,$4,$4)`, uuid.NewV7().String(), workflow.ID.String(), string(payload), workflow.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func manualExpectationDigest(mediaID uuid.UUID, season ManualSeason) ([]byte, []ManualEpisode, error) {
	episodes := append([]ManualEpisode(nil), season.Episodes...)
	sort.Slice(episodes, func(i, j int) bool { return episodes[i].Number < episodes[j].Number })
	hash := sha256.New()
	fmt.Fprintf(hash, "manual-expectation-v2\x00%s\x00%d\x00", mediaID.String(), season.Number)
	var previous uint16
	for _, episode := range episodes {
		if episode.Number == 0 || episode.Number > 999 || episode.Number == previous {
			return nil, nil, errors.New("episode snapshot contains an invalid or duplicate episode")
		}
		previous = episode.Number
		airDate := strings.TrimSpace(episode.AirDate)
		if airDate != "" {
			if _, err := time.Parse("2006-01-02", airDate); err != nil {
				return nil, nil, errors.New("episode snapshot contains an invalid air date")
			}
		}
		fmt.Fprintf(hash, "%d\x00%s\x00%s\x00%s\x00", episode.Number, strings.TrimSpace(episode.ProviderID), strings.TrimSpace(episode.Title), airDate)
	}
	return hash.Sum(nil), episodes, nil
}

func seriesIdentity(item catalog.MediaItem) string {
	for _, namespace := range []string{"tvdb", "tmdb"} {
		for _, identity := range item.Identities {
			if identity.State == catalog.IdentityVerified && identity.Namespace == namespace {
				return namespace + ":" + identity.Value
			}
		}
	}
	return item.ID.String()
}
