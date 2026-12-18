package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (service *AltMountReconcileService) Handle(ctx context.Context, event postgres.OutboxEvent) error {
	job, err := service.Store.LoadAltMountJob(ctx, event.AggregateID)
	if err != nil {
		return err
	}
	if event.AggregateRevision != job.JobRevision || job.CurrentAttemptID == nil || *job.CurrentAttemptID != job.JobID || terminalAltMountJob(job.JobState) || job.Workflow.State == workflows.StateNeedsAttention || job.Workflow.State == workflows.StateCancelled {
		return nil
	}
	var config altMountConfig
	if err := json.Unmarshal(job.Client.Config, &config); err != nil {
		return err
	}
	client, err := newAltMountClient(config, job.Client.SecretRef, service.ResolveSecret, service.Transport)
	if err != nil {
		return err
	}
	if _, err := client.Login(ctx); err != nil {
		return err
	}
	if job.ExternalQueueID == nil {
		page, listErr := client.ListQueue(ctx, altmount.QueueQuery{Search: job.UploadName, Limit: 100, SortBy: "updated_at", SortOrder: "desc"})
		if listErr != nil {
			return listErr
		}
		matches := []altmount.QueueItem{}
		for _, item := range page.Items {
			if item.NZBDisplayName == job.UploadName || filepath.Base(item.NZBPath) == job.UploadName {
				matches = append(matches, item)
			}
		}
		if len(matches) == 0 {
			now := time.Now().UTC()
			if now.Before(job.SubmissionStartedAt.Add(altMountSubmissionVisibilityWindow)) {
				return service.Store.ScheduleAltMountReconcile(ctx, job, now.Add(10*time.Second))
			}
			return service.Store.CompleteImportWithCode(ctx, job, false, "altmount_identity_unresolved", "AltMount did not expose the stable upload name within 30 minutes. Do not start another search until the owner confirms the original upload was not accepted.", now)
		}
		if len(matches) > 1 {
			return service.Store.CompleteImportWithCode(ctx, job, false, "altmount_identity_ambiguous", "Multiple AltMount jobs match the stable upload name. Reconcile the original submission before another acquisition.", time.Now().UTC())
		}
		queueID := int64(matches[0].ID)
		if err := service.Store.AttachRecoveredQueue(ctx, job, queueID, time.Now().UTC()); err != nil {
			return err
		}
		// Queue attachment advances the job revision and durably schedules a
		// matching reconciliation event. Finish this older event so any later
		// error cannot be swallowed as a stale retry.
		return nil
	}
	item, err := client.Queue(ctx, altmount.QueueID(*job.ExternalQueueID))
	if err != nil {
		var apiError altmount.APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			// AltMount no longer has the queue item: it pruned a failed item,
			// or someone deleted it. The persisted failure detail, if any, is
			// the only durable evidence. Route it exactly like a live failure
			// instead of retrying the reconcile forever.
			detail := strings.TrimSpace(job.ErrorDetail)
			if detail == "" {
				detail = "AltMount no longer has this download in its queue (deleted or pruned before Media Manager saw it finish)"
			}
			if failureCode, releaseAttributable := releaseAttributableQueueFailure(detail); releaseAttributable {
				return service.Store.CompleteReleaseFailure(ctx, job, failureCode, detail, time.Now().UTC())
			}
			// The item is gone, so AltMount cannot retry it: move on to the
			// next release instead of waiting for the owner.
			return service.Store.GiveUpAltMountImport(ctx, job, giveUpDetail(job.AutoRetryCount, detail), time.Now().UTC())
		}
		return err
	}
	output := altmount.OutputObservation{}
	var inventory altmount.Inventory
	if item.StoragePath != nil && strings.TrimSpace(*item.StoragePath) != "" {
		inventory, err = altmount.Enumerate(altmount.OutputMapping{ReportedRoot: config.ReportedRoot, LocalReadOnlyRoot: config.LocalReadOnlyRoot}, *item.StoragePath)
		if err == nil {
			output = altmount.OutputObservation{Mapped: true, Exists: true, Readable: true, InventoryComplete: true}
		}
	}
	if item.Status == altmount.StatusCompleted && err != nil {
		if errors.Is(err, altmount.ErrOutputEncoding) {
			return service.Store.CompleteReleaseFailure(ctx, job, postgres.InspectionFailedCode, "AltMount output contains filenames that are not valid UTF-8; exact paths cannot be recorded safely. Output is retained unchanged.", time.Now().UTC())
		}
		completedAt := item.UpdatedAt
		if item.CompletedAt != nil && !item.CompletedAt.IsZero() {
			completedAt = *item.CompletedAt
		}
		now := time.Now().UTC()
		if completedAt.IsZero() || now.Before(completedAt.Add(altMountCompletedOutputGrace)) {
			return service.Store.ScheduleAltMountReconcile(ctx, job, now.Add(15*time.Second))
		}
		if outage := service.mountOutage(config.LocalReadOnlyRoot); outage != nil {
			return outage
		}
		return service.Store.CompleteImportWithCode(ctx, job, false, "altmount_output_unavailable", "AltMount reported completion, but its read-only output was still unavailable after five minutes. Verify the shared-folder mount before retrying.", now)
	}
	phase := altmount.Reconcile(altmount.ReconcileInput{Queue: &item, Output: output})
	switch phase {
	case altmount.PhaseQueued, altmount.PhasePaused, altmount.PhaseProcessing, altmount.PhaseStreamingReady:
		return service.Store.ObserveAltMountAndReschedule(ctx, job, toQueueObservation(item), postgres.AltMountPhase(phase), time.Now().Add(10*time.Second))
	case altmount.PhaseFailed, altmount.PhaseNeedsAttention, altmount.PhaseUnknown:
		if output.InventoryComplete {
			if _, _, persistErr := service.Store.PersistAltMountInventory(ctx, job, toInventoryInput(inventory), time.Now().UTC()); persistErr != nil {
				return persistErr
			}
		}
		detail := "AltMount job needs attention"
		if item.ErrorMessage != nil {
			detail = *item.ErrorMessage
		}
		if failureCode, releaseAttributable := releaseAttributableQueueFailure(detail); releaseAttributable {
			return service.Store.CompleteReleaseFailure(ctx, job, failureCode, detail, time.Now().UTC())
		}
		return service.retryOrMoveOn(ctx, client, job, altmount.QueueID(*job.ExternalQueueID), detail)
	case altmount.PhaseImportComplete:
		inventoryID, assets, persistErr := service.Store.PersistAltMountInventory(ctx, job, toInventoryInput(inventory), time.Now().UTC())
		if persistErr != nil {
			return persistErr
		}
		if len(inventory.Files) == 0 {
			return service.Store.CompleteReleaseFailure(ctx, job, "output_empty", "AltMount completed this release without a readable media inventory", time.Now().UTC())
		}
		var selected []subtitles.Asset
		detail := "movie inventory verified"
		if job.Media.Kind == catalog.KindSeries {
			expectationID, seriesID, season, expected, expectationErr := service.Store.PackExpectation(ctx, job.Workflow.ID)
			if expectationErr != nil {
				return service.Store.CompleteImportWithCode(ctx, job, false, "season_expectation_missing", "The immutable season-pack expectation is missing; owner recovery is required.", time.Now().UTC())
			}
			numbering, numberingErr := service.Store.WorkflowEpisodeNumbering(ctx, job.Workflow.ID)
			if numberingErr != nil {
				return numberingErr
			}
			report := evaluateJobPack(job, seriesID, season, expected, assets, numbering)
			if err := service.Store.PersistPackEvaluation(ctx, expectationID, inventoryID, report, time.Now().UTC()); err != nil {
				return err
			}
			if !report.Publishable() {
				return service.Store.CompleteReleaseFailure(ctx, job, "season_pack_incomplete", packFailureDetail(report), time.Now().UTC())
			}
			selected = selectedPackAssets(report, assets)
			detail = "season pack inventory and subtitle requirements verified"
		} else {
			if code, detail, ok := movieWithoutPlayableMedia(assets); ok {
				return service.Store.CompleteReleaseFailure(ctx, job, code, detail, time.Now().UTC())
			}
			selected = selectedMovieAssets(assets)
			if len(selected) != 1 {
				return service.Store.CompleteReleaseFailure(ctx, job, "movie_primary_ambiguous", "movie release does not have one unambiguous primary media file", time.Now().UTC())
			}
			detail = "movie inventory and subtitle requirements verified"
		}
		policy, policyErr := service.Store.SubtitlePolicyForJob(ctx, job.JobID)
		if policyErr != nil {
			return policyErr
		}
		allAssets := subtitleAssets(assets)
		authorizedRoot, rootErr := authorizedOutputRoot(config.LocalReadOnlyRoot, inventory.LocalRelative)
		verification, inspectionErr := inspectSubtitleRequirements(ctx, authorizedRoot, selected, allAssets, policy, service.MediaInfoProbe, rootErr)
		if inspectionErr != nil {
			if deferral := service.inspectionDeferral(config.LocalReadOnlyRoot, inspectionErr); deferral != nil {
				if unresponsiveDeferral(deferral) && event.Attempts >= altMountUnresponsiveMaxAttempts {
					return service.Store.CompleteReleaseFailure(ctx, job, postgres.InspectionFailedCode, "output inspection timed out for 24 hours; the file is still unreadable", time.Now().UTC())
				}
				return deferral
			}
			if errors.Is(inspectionErr, mediainfo.ErrNoVideoTrack) || errors.Is(inspectionErr, mediainfo.ErrEncryptedVideo) || errors.Is(inspectionErr, mediainfo.ErrInvalidContainer) {
				return service.Store.CompleteReleaseFailure(ctx, job, releases.PackageFailureNoPlayableMedia, inspectionErr.Error(), time.Now().UTC())
			}
			if errors.Is(inspectionErr, mediainfo.ErrZeroFilledOutput) {
				return service.Store.CompleteReleaseFailure(ctx, job, releases.PackageFailureReleaseIncomplete, inspectionErr.Error(), time.Now().UTC())
			}
			// The file cannot be inspected, so it can never be verified:
			// try the next release instead of waiting for the owner.
			return service.Store.CompleteReleaseFailure(ctx, job, postgres.InspectionFailedCode, inspectionErr.Error(), time.Now().UTC())
		}
		if detail, tooShort := outputTooShortDetail(job, verification, service.expectedEpisodeRuntime(ctx, job)); tooShort {
			return service.Store.CompleteReleaseFailure(ctx, job, releases.PackageFailureReleaseIncomplete, detail, time.Now().UTC())
		}
		if detail, mismatch := editionResolutionMismatch(job, verification); mismatch {
			return service.Store.CompleteReleaseFailure(ctx, job, releases.PackageFailureResolutionMismatch, detail, time.Now().UTC())
		}
		requiredResolutions, resolutionErr := service.Store.RequiredResolutionsForJob(ctx, job.JobID)
		if resolutionErr != nil {
			return resolutionErr
		}
		if detail, mismatch := requiredResolutionMismatch(requiredResolutions, verification); mismatch {
			return service.Store.CompleteReleaseFailure(ctx, job, releases.PackageFailureResolutionMismatch, detail, time.Now().UTC())
		}
		recorded, recordErr := service.Store.RecordSubtitleVerification(ctx, job, inventoryID, verification, time.Now().UTC())
		if recordErr != nil {
			return recordErr
		}
		if recorded.Status != "verified" {
			return nil
		}
		return service.Store.CompleteImport(ctx, job, true, detail, time.Now().UTC())
	}
	return errors.New("unhandled AltMount phase")
}
