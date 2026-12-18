package postgres

import (
	"github.com/media-manager/media-manager/internal/workflows"
)

// workflowRelocateReadiness mirrors the safety gates RelocateWorkflowLinks
// enforces before touching a symlink: no acquiring or publishing work, no
// link Plex has not confirmed yet, another enabled root of the same kind and
// edition, and something current to move when the workflow is finished.
func workflowRelocateReadiness(item WorkflowSummary, hasRelocateRoot, linksAwaitingPlex, hasCurrentLinks bool) (bool, string) {
	switch {
	case inFlightStates[string(item.State)]:
		return false, "Workflow has an in-flight acquisition or publication; relocate after it settles."
	case linksAwaitingPlex:
		return false, "A link of this workflow is awaiting Plex confirmation; relocate after Plex confirms it."
	case !hasRelocateRoot:
		return false, "No other enabled library folder of the same media kind and edition exists."
	case item.TerminalAt != nil && !hasCurrentLinks:
		return false, "Only open workflows, or finished workflows with published links, can be relocated."
	default:
		return true, ""
	}
}

// workflowOwnerActionRequired is the read-model definition of "needs
// attention": the owner must act before the workflow can advance. A waiting
// workflow only counts once paced discovery has produced a ready candidate the
// owner must approve; while discovery is still waiting, the system is still
// working. Held is a recoverable, paced no-selection state and never requires
// owner action on its own.
func workflowOwnerActionRequired(item WorkflowSummary) bool {
	switch item.State {
	case workflows.StateNeedsAttention, workflows.StateBlocked, workflows.StateQuarantined, workflows.StateTransportUnknown:
		return true
	case workflows.StateWaiting:
		return item.RetryDiscoveryState == "ready"
	default:
		return false
	}
}

func workflowSearchReadiness(item WorkflowSummary, publicationStarted, currentJobNeedsAttention bool) (bool, string) {
	if item.RetryDiscoveryState == "waiting" && item.RoundState != "open" {
		return false, "The round is exhausted; scheduled discovery is waiting for a newly observed eligible release."
	}
	if item.RetryDiscoveryState == "ready" && item.RoundState != "open" {
		return false, "A new eligible release is ready; the owner must start the next acquisition round."
	}
	if item.RoundState == "exhausted" {
		return false, "The acquisition round is exhausted."
	}
	if item.State == workflows.StateMonitored || item.State == workflows.StateWaiting || item.State == workflows.StateHeld {
		return true, ""
	}
	if item.State != workflows.StateNeedsAttention {
		return false, "Workflow is already in progress or terminal."
	}
	if item.AttentionCode == "altmount_submission_rejected" {
		return false, "Resolve the rejected AltMount submission; a different release is not permitted."
	}
	if infrastructureAttentionCode(item.AttentionCode) {
		return false, "Recover the current AltMount job instead of searching for another release."
	}
	switch item.AttentionCode {
	case "plex_timeout", "publication_failed", "seerr_snapshot_changed", "seerr_request_revoked":
		return false, "Owner recovery is required before another search can start."
	}
	if publicationStarted {
		return false, "Publication has started; recover or verify the existing links instead of searching again."
	}
	if currentJobNeedsAttention && item.RoundAttemptLimit > 0 && item.RoundSlotsUsed >= item.RoundAttemptLimit {
		return false, "This acquisition round used all available slots; failed output remains retained for owner review."
	}
	return true, ""
}
