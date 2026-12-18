package postgres

import (
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/workflows"
)

type WorkflowSummary struct {
	ID        uuid.UUID         `json:"id"`
	MediaID   uuid.UUID         `json:"media_id"`
	MediaKind catalog.MediaKind `json:"media_kind"`
	Title     string            `json:"title"`
	Year      *uint16           `json:"year,omitempty"`
	Variant   string            `json:"variant"`
	// Edition is "standard" or "4k"; a title can have one workflow of each.
	Edition               string          `json:"edition"`
	State                 workflows.State `json:"state"`
	Revision              uint64          `json:"revision"`
	AttentionCode         string          `json:"attention_code,omitempty"`
	AttentionDetail       string          `json:"attention_detail,omitempty"`
	AcquisitionAttempts   int             `json:"acquisition_attempts"`
	RoundOrdinal          int             `json:"round_ordinal"`
	RoundState            string          `json:"round_state,omitempty"`
	RoundSlotsUsed        int             `json:"round_slots_used"`
	RoundAttemptLimit     int             `json:"round_attempt_limit"`
	RetryDiscoveryState   string          `json:"retry_discovery_state,omitempty"`
	NextRescanAt          *time.Time      `json:"next_rescan_at,omitempty"`
	LastDiscoveryAt       *time.Time      `json:"last_discovery_at,omitempty"`
	LastDiscoveryComplete *bool           `json:"last_discovery_complete,omitempty"`
	CompleteNoNewScans    int             `json:"complete_no_new_scans"`
	NewReleaseReady       bool            `json:"new_release_ready"`
	ReadyCandidateID      *uuid.UUID      `json:"ready_candidate_id,omitempty"`
	ReadyReleaseTitle     string          `json:"ready_release_title,omitempty"`
	ReadyIndexerName      string          `json:"ready_indexer_name,omitempty"`
	ReadyFirstObservedAt  *time.Time      `json:"ready_first_observed_at,omitempty"`
	OpenNextRoundAllowed  bool            `json:"open_next_round_allowed"`
	// CoveredByEpisodes marks a waiting season workflow whose every expected
	// episode is in Plex as its own episode workflow: the season is complete
	// and is not active work.
	CoveredByEpisodes    bool   `json:"covered_by_episodes"`
	RetainedOutputLimit  int    `json:"retained_output_limit"`
	RetainedOutputCount  int    `json:"retained_output_count"`
	RetainedOutputBytes  int64  `json:"retained_output_bytes"`
	ExcludedReleaseCount int    `json:"excluded_release_count"`
	SearchAllowed        bool   `json:"search_allowed"`
	SearchBlockedReason  string `json:"search_blocked_reason,omitempty"`

	// Exact eligible access rejection the owner can retry after repairing provider access.
	AccessRejectedCandidateID  *uuid.UUID `json:"access_rejected_candidate_id,omitempty"`
	AccessRejectedReleaseTitle string     `json:"access_rejected_release_title,omitempty"`
	AccessRejectedIndexerName  string     `json:"access_rejected_indexer_name,omitempty"`

	// Download progress exactly as AltMount last reported it for the current
	// grab attempt, only while that attempt is in flight. Absent means AltMount
	// reported nothing; the UI never fills the gap with an estimate.
	DownloadPercent    *int       `json:"download_percent,omitempty"`
	DownloadStage      string     `json:"download_stage,omitempty"`
	DownloadObservedAt *time.Time `json:"download_observed_at,omitempty"`
	// QualityProfile is the name of the profile this workflow acquires under,
	// so an owner sees it before any file exists.
	QualityProfile string `json:"quality_profile,omitempty"`
	// PosterURL and BackdropURL are the title's stored artwork, so lists of
	// work can show the title's picture; empty when no metadata is stored.
	PosterURL   string `json:"poster_url,omitempty"`
	BackdropURL string `json:"backdrop_url,omitempty"`
	// OwnerActionRequired is the single owner-facing "needs attention"
	// predicate. It is true only when the workflow cannot advance without the
	// owner: an unresolved failure state, or a waiting workflow whose paced
	// discovery found a new eligible release that the owner must approve.
	// Self-recovering states (held, searching, normal waiting) are false.
	OwnerActionRequired bool `json:"owner_action_required"`
	// ActiveAltMountJob is true while an AltMount job is submitting, queued or
	// processing; most owner recovery actions wait for it to settle.
	ActiveAltMountJob                      bool       `json:"active_altmount_job"`
	AdoptedReplacementConfirmationRequired bool       `json:"adopted_replacement_confirmation_required"`
	TerminalAt                             *time.Time `json:"terminal_at,omitempty"`
	CreatedAt                              time.Time  `json:"created_at"`
	UpdatedAt                              time.Time  `json:"updated_at"`
	// RootID and QualityProfileID are the workflow's library root and
	// profile, so the title page can move a title and add work to its own
	// library and profile instead of the defaults.
	RootID           string `json:"root_id"`
	QualityProfileID string `json:"quality_profile_id"`

	// Owner recovery eligibility is computed with the summary from the same
	// durable facts the recovery write paths check. Only the workflow action
	// list exposes the outcome; these fields stay out of the API payload.
	ReverifyRetainedJobID       *uuid.UUID `json:"-"`
	ReinspectRetainedMovieJobID *uuid.UUID `json:"-"`
	RevivableArchiveRejections  int        `json:"-"`
	RelocateLinksAllowed        bool       `json:"-"`
	RelocateLinksReason         string     `json:"-"`
}
