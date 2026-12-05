package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

// CheckAltMountMount reports whether the read-only AltMount mount root is usable.
func CheckAltMountMount(root string) error {
	return altmount.CheckMount(root)
}

type AltMountReconcileService struct {
	Store          *postgres.Store
	ResolveSecret  SecretResolver
	Transport      http.RoundTripper
	MediaInfoProbe subtitles.Probe
	// CheckMount reports whether the read-only AltMount root is usable;
	// nil uses altmount.CheckMount.
	CheckMount func(root string) error
	// EpisodeRuntimes gives the exact episode's runtime for the fake/truncated
	// check; nil (or a failed lookup) uses the series runtime.
	EpisodeRuntimes EpisodeRuntimeSource
	runtimeCache    episodeRuntimeCache
}

const (
	altMountSubmissionVisibilityWindow = 30 * time.Minute
	altMountCompletedOutputGrace       = 5 * time.Minute
	altMountMountRetryInterval         = time.Minute
	altMountUnresponsiveRetryInterval  = 10 * time.Minute
	// 144 ten-minute deferrals is 24 hours. A file that never answers must
	// become visible attention instead of consuming the single worker forever.
	altMountUnresponsiveMaxAttempts = 144
)

// altMountMountUnavailableError defers an AltMount event while the shared
// read-only mount is down. The same event retries until the mount is back, so
// a mount outage never becomes per-workflow attention or a release exclusion.
type altMountMountUnavailableError struct {
	until time.Time
	cause error
	// code overrides the safe code, for example for one unresponsive file.
	code string
	// preserveAttempts keeps the durable outbox attempt count growing for
	// unresponsive-file deferrals, so they can eventually become attention.
	preserveAttempts bool
	// unresponsive marks a timeout that says nothing about the release.
	unresponsive bool
}

func (err altMountMountUnavailableError) Error() string { return err.cause.Error() }
func (err altMountMountUnavailableError) Unwrap() error { return err.cause }
func (err altMountMountUnavailableError) SafeCode() string {
	if err.code != "" {
		return err.code
	}
	return "altmount_mount_unavailable"
}
func (err altMountMountUnavailableError) RetryAt() time.Time { return err.until.UTC() }
func (err altMountMountUnavailableError) PreserveDeferralAttempts() bool {
	return err.preserveAttempts
}
func (err altMountMountUnavailableError) UnresponsiveTimeout() bool { return err.unresponsive }

// mountOutage returns a deferral when the read-only root itself cannot be
// read. Callers consult it before recording any output or inspection failure,
// because a dead mount makes every job's output look missing or unreadable.
func (service *AltMountReconcileService) mountOutage(root string) error {
	check := service.CheckMount
	if check == nil {
		check = altmount.CheckMount
	}
	if err := check(root); err != nil {
		return altMountMountUnavailableError{until: time.Now().Add(altMountMountRetryInterval), cause: err}
	}
	return nil
}

// inspectionDeferral returns a deferral when an output inspection failed for a
// reason that says nothing about the release: the mount is down, or a file did
// not answer reads in time (a FUSE read can block indefinitely). The same
// event retries later; nothing is excluded and no attention is raised.
func (service *AltMountReconcileService) inspectionDeferral(root string, inspectionErr error) error {
	if outage := service.mountOutage(root); outage != nil {
		return outage
	}
	if errors.Is(inspectionErr, mediainfo.ErrSourceUnresponsive) {
		return altMountMountUnavailableError{
			until:            time.Now().Add(altMountUnresponsiveRetryInterval),
			cause:            inspectionErr,
			code:             "altmount_output_unresponsive",
			preserveAttempts: true,
			unresponsive:     true,
		}
	}
	return nil
}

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

// releaseAttributableQueueFailure maps AltMount queue errors that identify a
// defective release payload to a release failure code. Those failures exclude
// the exact release and package and retry another candidate inside the open
// acquisition round instead of parking the workflow as infrastructure
// attention. Errors that do not match stay owner-visible infrastructure
// attention items.
func releaseAttributableQueueFailure(detail string) (string, bool) {
	normalized := strings.ToLower(detail)
	// A provider or filesystem failure is not evidence of a defective release,
	// even when its wrapper mentions archive iteration or missing parts.
	for _, infrastructure := range []string{
		"context deadline exceeded", "context canceled", "permission denied",
		"connection refused", "connection reset", "i/o timeout",
		"socket not connected", "fast-fail stat probe inconclusive",
	} {
		if strings.Contains(normalized, infrastructure) {
			return "", false
		}
	}
	switch {
	case strings.Contains(normalized, "compressed files are not supported"),
		strings.Contains(normalized, "compressed media files are not supported"),
		strings.Contains(normalized, "failed to iterate rar archive"),
		strings.Contains(normalized, "no valid files found in rar archive"),
		strings.Contains(normalized, "compressed or encrypted rars"),
		strings.Contains(normalized, "password protected"),
		strings.Contains(normalized, "password-protected 7zip"),
		strings.Contains(normalized, "failed to list files in 7zip archive"),
		strings.Contains(normalized, "no valid files found in 7zip archive after filtering"),
		strings.Contains(normalized, "rar2") && strings.Contains(normalized, "compression"):
		return releases.PackageFailureArchiveUnsupported, true
	case strings.Contains(normalized, "no files with allowed extensions"),
		// AltMount fell through to a leftover side file (.nfo/.sfv) after every
		// media file or volume failed its first-segment check (NNTP 430).
		strings.Contains(normalized, "does not match allowed extensions"):
		return releases.PackageFailureNoPlayableMedia, true
	case strings.Contains(normalized, "incomplete or missing parts"),
		strings.Contains(normalized, "nzb file contains only par2 files. this indicates that there are missing segments in your providers"),
		strings.Contains(normalized, "no valid first rar part found in archive"),
		strings.Contains(normalized, "no valid first 7zip part found in archive"),
		strings.Contains(normalized, "failed to convert iterator results to rarcontent: incomplete nzb data"),
		strings.Contains(normalized, "invalid nzb: total size is zero"),
		strings.Contains(normalized, "fast-fail segment check failed: no regular files were successfully processed (all files failed validation)"),
		// Every RAR/7z group was skipped for a missing volume.
		normalized == "no files were successfully processed (all files failed validation)",
		// Volume following stopped early or the analysed files are not backed by
		// segments. AltMount marks both non-retryable; a renamed first volume is
		// repaired inside AltMount before this check.
		strings.Contains(normalized, "is truncated: followed") && strings.Contains(normalized, "volume bytes"),
		strings.Contains(normalized, "is incomplete: segments cover only"):
		return releases.PackageFailureReleaseIncomplete, true
	}
	return "", false
}

func selectedMovieAssets(assets []packs.ObservedAsset) []subtitles.Asset {
	media := make([]packs.ObservedAsset, 0, len(assets))
	for _, asset := range assets {
		if playableOutputAsset(asset.RelativePath) && !packs.IsSample(asset.RelativePath) && !movieBonusDirectory(asset.RelativePath) {
			media = append(media, asset)
		}
	}
	sort.Slice(media, func(i, j int) bool { return media[i].Size > media[j].Size })
	if len(media) == 0 || len(media) > 1 && media[1].Size*5 >= media[0].Size {
		return nil
	}
	return []subtitles.Asset{{ID: media[0].ID, RelativePath: media[0].RelativePath, Size: media[0].Size}}
}

// movieWithoutPlayableMedia reports a movie output that has no playable media
// file at all (only subtitles, or Blu-ray/DVD disc streams). It is a release
// without media, not an ambiguous one: reporting it as ambiguous sent it
// through the retained-movie path and showed the owner the wrong reason.
func movieWithoutPlayableMedia(assets []packs.ObservedAsset) (string, string, bool) {
	disc := false
	for _, asset := range assets {
		if playableOutputAsset(asset.RelativePath) && !packs.IsSample(asset.RelativePath) {
			return "", "", false
		}
		if discOutputAsset(asset.RelativePath) {
			disc = true
		}
	}
	if disc {
		return releases.PackageFailureNoPlayableMedia, "movie release contains only Blu-ray or DVD disc streams, no playable media file", true
	}
	return releases.PackageFailureNoPlayableMedia, "movie release contains no playable media file", true
}

func discOutputAsset(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".m2ts", ".mts", ".vob", ".iso":
		return true
	}
	slashed := "/" + strings.ToLower(filepath.ToSlash(path))
	return strings.Contains(slashed, "/bdmv/") || strings.Contains(slashed, "/video_ts/")
}

// Only explicit directory components identify extras. A second feature in the
// main directory remains ambiguous; a film merely named "Bonus" is not hidden.
func movieBonusDirectory(path string) bool {
	for _, component := range strings.Split(filepath.ToSlash(filepath.Dir(path)), "/") {
		switch strings.ToLower(component) {
		case "extra", "extras", "bonus", "featurettes", "trailers", "samples":
			return true
		}
	}
	return false
}

func playableOutputAsset(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mp4", ".m4v", ".avi", ".ts":
		return true
	}
	return false
}

func selectedPackAssets(report packs.Report, assets []packs.ObservedAsset) []subtitles.Asset {
	byID := make(map[uuid.UUID]packs.ObservedAsset, len(assets))
	for _, asset := range assets {
		byID[asset.ID] = asset
	}
	seen := map[uuid.UUID]bool{}
	result := []subtitles.Asset{}
	for _, group := range report.Groups {
		for _, assetID := range group.AssetIDs {
			asset, exists := byID[assetID]
			if !exists || seen[assetID] {
				continue
			}
			seen[assetID] = true
			result = append(result, subtitles.Asset{ID: asset.ID, RelativePath: asset.RelativePath, Size: asset.Size})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].RelativePath < result[j].RelativePath })
	return result
}

func subtitleAssets(assets []packs.ObservedAsset) []subtitles.Asset {
	result := make([]subtitles.Asset, 0, len(assets))
	for _, asset := range assets {
		result = append(result, subtitles.Asset{ID: asset.ID, RelativePath: asset.RelativePath, Size: asset.Size})
	}
	return result
}

func authorizedOutputRoot(localReadOnlyRoot, localRelative string) (string, error) {
	root := filepath.Clean(localReadOnlyRoot)
	if !filepath.IsAbs(root) {
		return "", errors.New("AltMount read-only root is invalid")
	}
	if localRelative == "" || localRelative == "." {
		return root, nil
	}
	relative, err := library.ValidateRelative(filepath.Clean(localRelative))
	if err != nil || relative != localRelative {
		return "", errors.New("AltMount completed output root is unsafe")
	}
	return filepath.Join(root, relative), nil
}

// packFailureDetail says why a season pack was refused. A pack held for
// review usually misses nothing, so it names the first problem instead of
// claiming "0 expected episodes are missing".
func packFailureDetail(report packs.Report) string {
	detail := fmt.Sprintf("season pack is %s", report.Verdict)
	if len(report.Missing) > 0 {
		detail += fmt.Sprintf("; %d expected episodes are missing", len(report.Missing))
	}
	if report.Verdict == packs.VerdictIncomplete || len(report.Issues) == 0 {
		return detail
	}
	issue := report.Issues[0]
	where := issue.Path
	if where == "" && len(issue.Episodes) > 0 {
		where = fmt.Sprintf("S%02dE%02d", issue.Episodes[0].Season, issue.Episodes[0].Episode)
	}
	detail += "; first problem: " + issue.Code
	if where != "" {
		detail += " (" + where + ")"
	}
	if more := len(report.Issues) - 1; more > 0 {
		detail += fmt.Sprintf(" and %d more", more)
	}
	return detail
}

func toQueueObservation(item altmount.QueueItem) postgres.AltMountQueueObservation {
	payload, _ := json.Marshal(item)
	return postgres.AltMountQueueObservation{
		Status:     string(item.Status),
		Stage:      item.Stage,
		Percentage: item.Percentage,
		UpdatedAt:  item.UpdatedAt,
		Payload:    payload,
	}
}

func toInventoryInput(inventory altmount.Inventory) postgres.AltMountInventory {
	files := make([]postgres.AltMountOutputFile, 0, len(inventory.Files))
	for _, file := range inventory.Files {
		files = append(files, postgres.AltMountOutputFile{
			RelativePath: file.RelativePath,
			Size:         file.Size,
		})
	}
	return postgres.AltMountInventory{
		LocalRelative: inventory.LocalRelative,
		Digest:        inventory.Digest,
		Files:         files,
	}
}
