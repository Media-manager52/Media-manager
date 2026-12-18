package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/workflows"
)

// AudioUpgradeWindow is how long an audio upgrade searches before it is closed
// as not found; AudioUpgradeRetry is how long a closed upgrade waits before the
// file is tried again (new dubs appear over time).
const (
	AudioUpgradeWindow = 7 * 24 * time.Hour
	AudioUpgradeRetry  = 60 * 24 * time.Hour
)

// OpenAudioUpgrades counts the audio upgrades that are acquiring now.
func (store *Store) OpenAudioUpgrades(ctx context.Context) (int, error) {
	var count int
	err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM altmount_repairs WHERE reason='missing_required_audio' AND state='open'`).Scan(&count)
	return count, err
}

// RequiredAudioByRoot returns, per library root, the audio languages the
// quality profile its enabled Seerr route assigns requires (for example
// Danish for the kids libraries). Roots without such a profile are absent.
func (store *Store) RequiredAudioByRoot(ctx context.Context) (map[uuid.UUID]AudioUpgradeRoot, error) {
	rows, err := store.Pool.Query(ctx, `SELECT DISTINCT ON (route.library_root_id) route.library_root_id::text,profile.id::text,profile.policy
		FROM seerr_library_routes route JOIN quality_profiles profile ON profile.id=route.quality_profile_id AND profile.enabled
		JOIN library_roots root ON root.id=route.library_root_id AND root.enabled AND root.media_kind=route.media_kind
		WHERE route.enabled AND jsonb_array_length(COALESCE(profile.policy->'required_audio_languages','[]'::jsonb))>0
		ORDER BY route.library_root_id,route.root_folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[uuid.UUID]AudioUpgradeRoot{}
	for rows.Next() {
		var rootText, profileText string
		var policy json.RawMessage
		if err := rows.Scan(&rootText, &profileText, &policy); err != nil {
			return nil, err
		}
		var document struct {
			Languages []string `json:"required_audio_languages"`
		}
		if json.Unmarshal(policy, &document) != nil {
			continue
		}
		root, rootErr := uuid.Parse(rootText)
		profile, profileErr := uuid.Parse(profileText)
		if rootErr != nil || profileErr != nil {
			continue
		}
		for _, value := range document.Languages {
			if language, reliable := languages.Canonical(value); reliable {
				result[root] = AudioUpgradeRoot{Language: language, ProfileID: profile}
				break
			}
		}
	}
	return result, rows.Err()
}

// AudioUpgradeRoot is the audio language a library root requires and the
// profile its upgrades acquire under.
type AudioUpgradeRoot struct {
	Language  string
	ProfileID uuid.UUID
}

// ExpireAudioUpgrades closes the audio upgrades that found nothing within
// AudioUpgradeWindow, so other files get their turn. A workflow the upgrade
// created is cancelled when it is only waiting; one already retrieving or
// publishing keeps its upgrade open. The old file stays in place and the
// file is tried again after AudioUpgradeRetry.
func (store *Store) ExpireAudioUpgrades(ctx context.Context, now time.Time) (int, error) {
	rows, err := store.Pool.Query(ctx, `SELECT repair.id::text,repair.created_workflow,workflow.id::text,workflow.state,workflow.revision,workflow.terminal_at IS NOT NULL
		FROM altmount_repairs repair JOIN workflows workflow ON workflow.id=repair.repair_workflow_id
		WHERE repair.reason='missing_required_audio' AND repair.state='open' AND repair.created_at<$1`, now.UTC().Add(-AudioUpgradeWindow))
	if err != nil {
		return 0, err
	}
	type expiring struct {
		repair, workflow, state string
		created, terminal       bool
		revision                int64
	}
	var items []expiring
	for rows.Next() {
		var item expiring
		if err := rows.Scan(&item.repair, &item.created, &item.workflow, &item.state, &item.revision, &item.terminal); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	closed := 0
	for _, item := range items {
		if !item.terminal {
			switch workflows.State(item.state) {
			case workflows.StateMonitored, workflows.StateWaiting, workflows.StateHeld, workflows.StateBlocked:
			default:
				// Retrieving, verifying or publishing: let it finish.
				continue
			}
			if item.created {
				workflowID, _ := uuid.Parse(item.workflow)
				_, err := store.TransitionWorkflow(ctx, workflowID, uint64(item.revision), workflows.StateCancelled, "no dubbed release found within the audio upgrade window; retried later", "worker", now)
				if errors.Is(err, ErrConcurrentModification) {
					continue
				}
				if err != nil {
					return closed, err
				}
			}
		}
		command, err := store.Pool.Exec(ctx, `UPDATE altmount_repairs SET state='not_found',resolved_at=$2,retry_after=$3,detail='no dubbed release was found; the current file stays and is tried again later' WHERE id=$1 AND state='open'`, item.repair, now.UTC(), now.UTC().Add(AudioUpgradeRetry))
		if err != nil {
			return closed, err
		}
		closed += int(command.RowsAffected())
	}
	return closed, nil
}
