package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

func evaluateJobPack(job postgres.AltMountJobContext, seriesID string, season uint16, expected []packs.ExpectedEpisode, assets []packs.ObservedAsset, numbering packs.EpisodeNumbering) packs.Report {
	if declared, nativeRange := oldBoysSeasonRange(job.ReleaseObservation, job.Media); nativeRange {
		return packs.EvaluateSeasonRange(seriesID, season, expected, assets, numbering, declared)
	}
	return packs.EvaluateNumbered(seriesID, season, expected, assets, numbering)
}

func (service *AltMountReconcileService) HandleRetainedOutputReverification(ctx context.Context, event postgres.OutboxEvent) error {
	var payload struct {
		WorkflowID string `json:"workflow_id"`
		JobID      string `json:"job_id"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	workflowID, err := uuid.Parse(payload.WorkflowID)
	if err != nil || workflowID != event.AggregateID {
		return errors.New("retained-output reverification has no valid workflow")
	}
	jobID, err := uuid.Parse(payload.JobID)
	if err != nil {
		return errors.New("retained-output reverification has no valid AltMount job")
	}
	job, err := service.Store.LoadAltMountJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job.Workflow.ID != workflowID || job.Workflow.Revision != event.AggregateRevision || job.Workflow.State != workflows.StateVerifying || job.CurrentAttemptID == nil || *job.CurrentAttemptID != jobID || job.CandidateID == (uuid.UUID{}) {
		return nil
	}
	retained, err := service.Store.LoadRetainedSubtitleOutput(ctx, workflowID, jobID)
	if errors.Is(err, postgres.ErrConcurrentModification) {
		return nil
	}
	if err != nil {
		return err
	}
	selected := retained.Selected
	if retained.MediaKind == catalog.KindMovie {
		selected = selectedMovieAssets(retained.Assets)
	}
	allAssets := subtitleAssets(retained.Assets)
	var config altMountConfig
	if err := json.Unmarshal(job.Client.Config, &config); err != nil {
		return err
	}
	authorizedRoot, rootErr := authorizedOutputRoot(config.LocalReadOnlyRoot, retained.RootRelative)
	verification, inspectionErr := inspectSubtitleRequirements(ctx, authorizedRoot, selected, allAssets, retained.Policy, service.MediaInfoProbe, rootErr)
	if inspectionErr != nil {
		if deferral := service.inspectionDeferral(config.LocalReadOnlyRoot, inspectionErr); deferral != nil {
			if unresponsiveDeferral(deferral) && event.Attempts >= altMountUnresponsiveMaxAttempts {
				return service.Store.CompleteImportWithCode(ctx, job, false, "output_inspection_failed", "output inspection timed out for 24 hours; the file is still unreadable and needs owner review", time.Now().UTC())
			}
			return deferral
		}
		// The file cannot be inspected now and will not be on a later try
		// either (no video track, invalid or zero-filled output, unsafe
		// root): stop instead of retrying forever, as after 24 hours of
		// unresponsive reads.
		return service.Store.CompleteImportWithCode(ctx, job, false, "output_inspection_failed", "the retained output could not be inspected again: "+inspectionErr.Error(), time.Now().UTC())
	}
	return service.Store.CompleteRetainedSubtitleReverification(ctx, job, event.AggregateRevision, retained.InventoryID, verification, time.Now().UTC())
}

func inspectSubtitleRequirements(ctx context.Context, authorizedRoot string, selected, inventory []subtitles.Asset, policy subtitles.Policy, probe subtitles.Probe, inspectionErr error) (subtitles.Verification, error) {
	if inspectionErr == nil {
		verification, err := subtitles.Verify(ctx, authorizedRoot, selected, inventory, policy, probe)
		if err == nil {
			return verification, nil
		}
		inspectionErr = err
	}
	if inspectionErr != nil {
		return subtitles.Verification{}, inspectionErr
	}
	return subtitles.Verification{}, errors.New("completed AltMount output could not be inspected safely")
}

func unresponsiveDeferral(err error) bool {
	var deferral interface{ UnresponsiveTimeout() bool }
	return errors.As(err, &deferral) && deferral.UnresponsiveTimeout()
}

func terminalAltMountJob(state string) bool {
	switch state {
	case "import_complete", "failed", "cancelled", "removed", "needs_attention":
		return true
	default:
		return false
	}
}
