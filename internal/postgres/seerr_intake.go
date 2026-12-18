package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

type SeerrEpisode struct {
	Number     int16  `json:"number"`
	ProviderID string `json:"provider_id"`
	Title      string `json:"title"`
	AirDate    string `json:"air_date"`
}
type SeerrSeason struct {
	Number       int16          `json:"number"`
	Availability int            `json:"availability"`
	Episodes     []SeerrEpisode `json:"episodes"`
}
type SeerrIntake struct {
	InstanceID   string
	RequestID    string
	UpdatedAt    time.Time
	RequestedAt  time.Time
	RequestState string
	Kind         catalog.MediaKind
	Title        string
	Year         *uint16
	Requester    string
	PosterURL    string
	Identities   []catalog.ExternalIdentity
	Metadata     *catalog.MediaMetadata
	Seasons      []SeerrSeason
	PayloadHash  []byte
	DeliveryID   uuid.UUID
	// Routing chosen in Seerr for this request (service, profile, root folder).
	ServerID   int
	ProfileID  int
	RootFolder string
	Is4K       bool
}

type IntakeResult struct {
	MediaID          uuid.UUID   `json:"media_id"`
	WorkflowIDs      []uuid.UUID `json:"workflow_ids"`
	Created          bool        `json:"created"`
	AlreadyAvailable bool        `json:"already_available"`
}

var (
	ErrDefaultsMissing            = errors.New("default root or quality profile is missing")
	ErrIdentityNeedsAttention     = errors.New("external identities resolve to different media")
	ErrMediaRecycled              = errors.New("matching media is in the recycle bin")
	ErrSeerrSnapshotDrift         = errors.New("Seerr episode snapshot changed while its workflow was active")
	ErrSeerrSnapshotConflict      = errors.New("Seerr snapshot changed without a newer update cursor")
	ErrAdoptionMonitoringReserved = errors.New("reviewed adoption monitoring owns this scope until Plex verification finishes")
	ErrProfileRoutingAmbiguous    = errors.New("multiple quality profiles match the original language")
)

func (store *Store) UpsertSeerrSnapshot(ctx context.Context, intake SeerrIntake) (bool, error) {
	if intake.UpdatedAt.IsZero() {
		return false, ErrSeerrSnapshotConflict
	}
	identities, _ := json.Marshal(intake.Identities)
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	var revision int64
	err = transaction.QueryRow(ctx, `INSERT INTO seerr_request_snapshots(seerr_instance_id,request_id,external_updated_at,state,identities,payload_sha256,last_delivery_id,revision,reconciled_at,title,year,media_kind,poster_url,requested_at,requester,seerr_server_id,seerr_profile_id,seerr_root_folder,seerr_is_4k) VALUES($1,$2,$3,$4,$5,$6,$7,1,now(),$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		ON CONFLICT(seerr_instance_id,request_id) DO UPDATE SET external_updated_at=EXCLUDED.external_updated_at,state=EXCLUDED.state,identities=EXCLUDED.identities,payload_sha256=EXCLUDED.payload_sha256,last_delivery_id=EXCLUDED.last_delivery_id,title=EXCLUDED.title,year=EXCLUDED.year,media_kind=EXCLUDED.media_kind,poster_url=EXCLUDED.poster_url,requested_at=EXCLUDED.requested_at,requester=EXCLUDED.requester,seerr_server_id=EXCLUDED.seerr_server_id,seerr_profile_id=EXCLUDED.seerr_profile_id,seerr_root_folder=EXCLUDED.seerr_root_folder,seerr_is_4k=EXCLUDED.seerr_is_4k,revision=seerr_request_snapshots.revision+1,reconciled_at=now()
		WHERE seerr_request_snapshots.external_updated_at IS NULL OR (EXCLUDED.external_updated_at IS NOT NULL AND (EXCLUDED.external_updated_at > seerr_request_snapshots.external_updated_at OR (EXCLUDED.external_updated_at = seerr_request_snapshots.external_updated_at AND EXCLUDED.payload_sha256 <> seerr_request_snapshots.payload_sha256)))
		RETURNING revision`, intake.InstanceID, intake.RequestID, nullableTime(intake.UpdatedAt), intake.RequestState, string(identities), intake.PayloadHash, intake.DeliveryID.String(), nullString(intake.Title), nullableYear(intake.Year), nullString(string(intake.Kind)), nullString(intake.PosterURL), nullableTime(intake.RequestedAt), nullString(intake.Requester), intake.ServerID, intake.ProfileID, nullString(intake.RootFolder), intake.Is4K).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		var existingUpdated *time.Time
		var existingHash []byte
		if loadErr := transaction.QueryRow(ctx, `SELECT external_updated_at,payload_sha256 FROM seerr_request_snapshots WHERE seerr_instance_id=$1 AND request_id=$2`, intake.InstanceID, intake.RequestID).Scan(&existingUpdated, &existingHash); loadErr != nil {
			return false, loadErr
		}
		// Equal cursor with a changed payload is handled by the upsert above.
		// Reaching here with a changed payload means neither branch matched,
		// which is a defensive-only path; the stored snapshot is kept.
		if existingUpdated != nil && existingUpdated.Equal(intake.UpdatedAt.UTC()) && !bytes.Equal(existingHash, intake.PayloadHash) {
			return false, ErrSeerrSnapshotConflict
		}
		// Refresh the routing provenance even when the request itself is
		// unchanged, for example after this schema was added. A delivery the
		// owner requeued (outcome='requeued') is accepted so intake re-evaluates
		// it with the current routes instead of being marked stale.
		if _, refreshErr := transaction.Exec(ctx, `UPDATE seerr_request_snapshots SET seerr_server_id=$3,seerr_profile_id=$4,seerr_root_folder=$5,seerr_is_4k=$6 WHERE seerr_instance_id=$1 AND request_id=$2`, intake.InstanceID, intake.RequestID, intake.ServerID, intake.ProfileID, nullString(intake.RootFolder), intake.Is4K); refreshErr != nil {
			return false, refreshErr
		}
		var requeued bool
		if requeueErr := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM seerr_deliveries WHERE id=$1 AND seerr_instance_id=$2 AND outcome='requeued' AND processed_at IS NULL)`, intake.DeliveryID.String(), intake.InstanceID).Scan(&requeued); requeueErr != nil {
			return false, requeueErr
		}
		if commitErr := transaction.Commit(ctx); commitErr != nil {
			return false, commitErr
		}
		return requeued, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := transaction.Exec(ctx, `DELETE FROM seerr_request_seasons WHERE seerr_instance_id=$1 AND request_id=$2`, intake.InstanceID, intake.RequestID); err != nil {
		return false, err
	}
	for _, season := range intake.Seasons {
		if _, err := transaction.Exec(ctx, `INSERT INTO seerr_request_seasons(seerr_instance_id,request_id,season_number,availability_status,requested) VALUES($1,$2,$3,$4,true)`, intake.InstanceID, intake.RequestID, season.Number, season.Availability); err != nil {
			return false, err
		}
	}
	if err := transaction.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// SeerrRequestHasAnyWorkflow reports whether any workflow, terminal or not,
// was ever created from a Seerr request.
func (store *Store) SeerrRequestHasAnyWorkflow(ctx context.Context, instanceID, requestID string) (bool, error) {
	var exists bool
	err := store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM seerr_request_workflows WHERE seerr_instance_id=$1 AND request_id=$2)`, instanceID, requestID).Scan(&exists)
	return exists, err
}

// SeerrSnapshotCursor returns the stored update cursor and payload hash for a
// Seerr request snapshot.
func (store *Store) SeerrSnapshotCursor(ctx context.Context, instanceID, requestID string) (time.Time, []byte, error) {
	var updated *time.Time
	var hash []byte
	if err := store.Pool.QueryRow(ctx, `SELECT external_updated_at,payload_sha256 FROM seerr_request_snapshots WHERE seerr_instance_id=$1 AND request_id=$2`, instanceID, requestID).Scan(&updated, &hash); err != nil {
		return time.Time{}, nil, err
	}
	if updated == nil {
		return time.Time{}, hash, nil
	}
	return *updated, hash, nil
}
