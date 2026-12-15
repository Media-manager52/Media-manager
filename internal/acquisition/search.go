package acquisition

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
	"github.com/media-manager/media-manager/internal/workflows"
)

type SecretResolver func(string) (string, error)

type SearchService struct {
	Store              *postgres.Store
	Scheduler          *indexers.Scheduler
	ResolveSecret      SecretResolver
	OldBoysCredentials *oldboyscredentials.Service
	Transport          http.RoundTripper
}

type indexerConfig struct {
	BaseURL                         string                 `json:"base_url"`
	AllowHTTP                       bool                   `json:"allow_http"`
	MinimumIntervalMS               int64                  `json:"minimum_interval_ms"`
	Mode                            string                 `json:"mode"`
	ModeVerified                    bool                   `json:"mode_verified"`
	Categories                      []int                  `json:"categories"`
	MovieCategoryIDs                []int                  `json:"movie_category_ids"`
	SeriesCategoryIDs               []int                  `json:"series_category_ids"`
	CategorySelectionReviewRequired bool                   `json:"category_selection_review_required"`
	Extended                        bool                   `json:"extended"`
	SearchDialects                  newznab.SearchDialects `json:"search_dialects"`
	DefaultLimit                    int                    `json:"default_limit"`
	MaximumLimit                    int                    `json:"maximum_limit"`
	PageLimit                       int                    `json:"page_limit"`
	QueryLimit                      int                    `json:"query_limit"`
	GrabLimit                       int                    `json:"grab_limit"`
	BudgetWindow                    int64                  `json:"budget_window_seconds"`
}

const requiredSubtitleEvidenceWeight = 100_000

// A remembered eligible release is offered again for this long after a
// provider last returned it, and at most this many per search.
const (
	rememberedEligibleWindow = 14 * 24 * time.Hour
	rememberedEligibleLimit  = 100
)

type recoveryIndexersUnavailableError struct{ until time.Time }

func (err recoveryIndexersUnavailableError) Error() string {
	return "no enabled commissioned Newznab indexer is available for recovery discovery"
}
func (err recoveryIndexersUnavailableError) SafeCode() string   { return "recovery_indexers_unavailable" }
func (err recoveryIndexersUnavailableError) RetryAt() time.Time { return err.until.UTC() }

func (service *SearchService) Handle(ctx context.Context, event postgres.OutboxEvent) error {
	return service.handle(ctx, event, false)
}

func (service *SearchService) HandleDiscovery(ctx context.Context, event postgres.OutboxEvent) error {
	return service.handle(ctx, event, true)
}

func (service *SearchService) handle(ctx context.Context, event postgres.OutboxEvent, recovery bool) error {
	search, err := service.Store.LoadSearchContext(ctx, event.AggregateID)
	if err != nil {
		return err
	}
	if !recovery && partialRetryEvent(event) && search.Workflow.State == workflows.StateSearching && search.Workflow.Revision == event.AggregateRevision+1 {
		pending, err := service.Store.HasPendingOwnerSearch(ctx, search.Workflow.ID, search.Workflow.Revision, event.ID)
		if err != nil {
			return err
		}
		if pending {
			// The revision bump may be the owner's fresh-search transition, not
			// this continuation's own interrupted attempt. Let the owner event
			// run; reusing carried evidence here would skip providers explicitly
			// requested by the owner.
			return nil
		}
	}
	if recovery {
		if err := service.Store.ValidateRecoveryDiscovery(ctx, event.AggregateID, int64(event.AggregateRevision)); err != nil {
			if errors.Is(err, postgres.ErrConcurrentModification) {
				return nil
			}
			return err
		}
		// Recovery discovery used to narrow this attempt to pending_indexer_ids
		// from the previous generation. Durable partial completion now carries
		// the successful evidence forward and executes only the remaining
		// providers, so a full-indexer plan is safe: an invalid or expired chain
		// intentionally performs a complete evidence-only rescan instead of
		// inheriting stale progress.
	} else if search.Workflow.State == workflows.StateCandidateSelected || search.Workflow.State == workflows.StateQueued || search.Workflow.State == workflows.StateSubmitting {
		return nil
	}
	if !recovery {
		if search.OpenRound == nil {
			// A closed or cancelled round can still have an older leased search
			// event. It is a stale audited no-op, never a reason to create a round.
			return nil
		}
		if !search.RoundPolicyCurrent {
			// The profile's rules changed after this round opened. Park the
			// workflow for the owner to apply the current policy instead of
			// searching under the stale snapshot or retrying a failing search
			// forever. A rename or default change alone leaves the rules equal.
			err := service.Store.MarkQualityPolicyReviewRequired(ctx, search.Workflow.ID, search.Workflow.Revision, search.OpenRound.PolicyVersion, search.ProfilePolicyVersion, time.Now().UTC())
			if errors.Is(err, postgres.ErrConcurrentModification) {
				return nil
			}
			return err
		}
		if search.OpenRound.UpgradeBaseline != search.CurrentLinkVersions {
			return errors.New("acquisition round snapshot changed before candidate selection; owner review is required")
		}
	}
	if len(search.Indexers) == 0 {
		if recovery {
			return recoveryIndexersUnavailableError{until: time.Now().UTC().Add(24 * time.Hour)}
		}
		return errors.New("no enabled commissioned Newznab indexer is available for this search")
	}
	if !recovery && search.Media.Kind == catalog.KindSeries && search.Workflow.Revision == event.AggregateRevision {
		if scope, ok := workflows.ParseVariant(search.Variant); ok && scope.Kind == workflows.VariantSeason {
			dispatched, dispatchErr := service.Store.DispatchAiringSeason(ctx, search.Workflow.ID, time.Now().UTC(), search.Workflow.Revision)
			if dispatchErr != nil {
				return dispatchErr
			}
			if dispatched {
				// A currently airing or partially acquired season is coordinated as
				// individual released episodes. The season workflow does not search
				// for a complete pack until the season is complete and entirely
				// missing.
				return nil
			}
		}
	}
	if recovery {
		// Recovery discovery is an evidence-only sub-workflow. It never changes
		// the acquisition workflow to searching or selects a release.
	} else if search.Workflow.State == workflows.StateSearching {
		if search.Workflow.Revision != event.AggregateRevision && search.Workflow.Revision != event.AggregateRevision+1 {
			return nil
		}
	} else {
		if search.Workflow.State != workflows.StateMonitored && search.Workflow.State != workflows.StateWaiting && search.Workflow.State != workflows.StateHeld || search.Workflow.Revision != event.AggregateRevision {
			return nil
		}
		search.Workflow, err = service.Store.TransitionWorkflow(ctx, search.Workflow.ID, search.Workflow.Revision, workflows.StateSearching, "targeted search requested", "worker", time.Now().UTC())
		if err != nil {
			return err
		}
	}
	searchNow := time.Now().UTC()
	planned, err := service.planSearchIndexers(ctx, search, searchNow)
	if err != nil {
		return err
	}
	mode := "targeted"
	if recovery {
		mode = "recovery"
	}
	intentFingerprint, err := searchIntentFingerprint(search, mode, planned)
	if err != nil {
		return err
	}
	partialRetry, carriedObservations, reusedIndexers := postgres.SearchPartialRetry{}, []releases.Observation(nil), map[uuid.UUID]bool{}
	reusedDetail := "reused partial search evidence"
	if partialRetryEvent(event) {
		partialRetry, carriedObservations, reusedIndexers, err = service.loadPartialSearch(ctx, search, planned, mode, intentFingerprint, searchNow)
		if err != nil {
			return err
		}
	} else if !recovery && recentAnswerEvent(event) {
		partialRetry, carriedObservations, reusedIndexers, err = service.loadRecentAnswer(ctx, search, planned, intentFingerprint, searchNow)
		if err != nil {
			return err
		}
		reusedDetail = "reused recent search answer"
	}
	rules, err := parseRules(search.Policy)
	if err != nil {
		return err
	}
	subtitlePolicy, err := subtitles.ParsePolicy(search.Policy)
	if err != nil {
		return err
	}
	if search.Media.Metadata != nil {
		subtitlePolicy = subtitlePolicy.WithOriginalLanguage(search.Media.Metadata.OriginalLanguage)
	}
	rules = appendSubtitleRules(rules, subtitlePolicy)
	qualityRules := append([]releases.Rule{}, rules...)
	scopeRules, scopeErr := workflowScopeRules(search.Variant)
	if scopeErr != nil {
		return scopeErr
	}
	rules = append(scopeRules, rules...)
	var currentEvaluation *releases.Evaluation
	if search.CurrentRelease != nil {
		currentObservation, currentRules := *search.CurrentRelease, rules
		if currentObservation.ParseVersion == "oldboys-v1" {
			currentObservation, currentRules = oldBoysRangeScope(currentObservation, search, scopeRules, qualityRules)
		}
		evaluatedCurrent, evaluateErr := releases.Evaluate(currentObservation, currentRules)
		if evaluateErr != nil {
			return evaluateErr
		}
		currentEvaluation = &evaluatedCurrent
	}
	var evaluated []postgres.EvaluatedObservation
	indexerKinds := make(map[uuid.UUID]bool, len(search.Indexers))
	for _, integration := range search.Indexers {
		indexerKinds[integration.ID] = integration.Kind == "oldboys"
	}
	reusedObservationIDs := map[uuid.UUID]bool{}
	for _, observation := range carriedObservations {
		oldboys := indexerKinds[observation.IndexerID]
		evaluatedObservation, evaluation, evaluateErr := evaluateCandidateObservation(observation, search, rules, scopeRules, qualityRules, currentEvaluation, oldboys, searchNow)
		if evaluateErr != nil {
			return evaluateErr
		}
		evaluated = append(evaluated, postgres.EvaluatedObservation{Observation: evaluatedObservation, Evaluation: evaluation, Reused: true})
		reusedObservationIDs[observation.ID] = true
	}
	// Carried evidence is provider evidence from an earlier successful
	// attempt. It is not a fresh provider response and must not inflate
	// candidate freshness or observation counts.
	successfulIndexers := len(reusedIndexers)
	shareSeason, err := service.seasonShareApplies(ctx, search)
	if err != nil {
		return err
	}
	var earliestDeferral error
	pagingWait := searchPagingWait
	outcomes := make([]postgres.SearchIndexerOutcome, 0, len(search.Indexers))
	for _, plan := range planned {
		integration := plan.Integration
		if reusedIndexers[integration.ID] {
			outcomes = append(outcomes, postgres.SearchIndexerOutcome{IndexerInstanceID: integration.ID, State: "succeeded", Detail: reusedDetail})
			continue
		}
		outcome := postgres.SearchIndexerOutcome{IndexerInstanceID: integration.ID, State: "failed", Detail: "indexer_configuration_unavailable"}
		config := plan.Config
		if plan.PlanError != "" {
			outcome.Detail = plan.PlanError
			outcomes = append(outcomes, outcome)
			continue
		}
		budget := indexers.IndexerBudget(integration.Kind, config.MinimumIntervalMS, config.QueryLimit, config.GrabLimit, config.BudgetWindow)
		if err := service.Scheduler.Configure(integration.ID.String(), budget); err != nil {
			return err
		}
		var executeSearch func(newznab.SearchRequest) ([]releases.Observation, error)
		var searchPage func(newznab.SearchRequest) (newznab.SearchPage, error)
		recoveryGuard := func(guardCtx context.Context) error {
			if recovery {
				return service.Store.ValidateRecoveryDiscovery(guardCtx, event.AggregateID, int64(event.AggregateRevision))
			}
			return nil
		}
		if integration.Kind == "oldboys" {
			client, clientErr := newOldBoysClient(ctx, service.Store, service.Scheduler, service.OldBoysCredentials, integration, service.Transport)
			if clientErr != nil {
				outcome.Detail = "oldboys_client_unavailable"
				outcomes = append(outcomes, outcome)
				continue
			}
			nativeSearch := search
			nativeSearch.CompleteSearches = plan.OldBoysPhase
			executeSearch = func(newznab.SearchRequest) ([]releases.Observation, error) {
				workload := indexers.WorkloadInteractive
				if recovery {
					workload = indexers.WorkloadBackground
				}
				return client.Search(ctx, oldBoysSearchRequest(nativeSearch), workload, recoveryGuard)
			}
		} else {
			secret, secretErr := service.ResolveSecret(integration.SecretRef)
			if secretErr != nil {
				outcome.Detail = "indexer_secret_unavailable"
				outcomes = append(outcomes, outcome)
				continue
			}
			client, clientErr := newznab.New(newznab.Config{IndexerID: integration.ID.String(), BaseURL: config.BaseURL, APIKey: secret, AllowHTTP: config.AllowHTTP}, service.Scheduler, service.Transport)
			if clientErr != nil {
				outcome.Detail = "indexer_client_invalid"
				outcomes = append(outcomes, outcome)
				continue
			}
			searchPage = func(request newznab.SearchRequest) (newznab.SearchPage, error) {
				if recovery {
					return client.BackgroundSearchPageGuarded(ctx, request, recoveryGuard)
				}
				return client.SearchPage(ctx, request)
			}
			executeSearch = func(request newznab.SearchRequest) ([]releases.Observation, error) {
				first, err := searchPage(request)
				if err != nil {
					return first.Observations, err
				}
				return searchFollowUpPages(ctx, request, first, &pagingWait, searchPage), nil
			}
		}
		if recovery {
			if err := service.Store.ValidateRecoveryDiscovery(ctx, event.AggregateID, int64(event.AggregateRevision)); err != nil {
				if errors.Is(err, postgres.ErrConcurrentModification) {
					return nil
				}
				return err
			}
		}
		// The exact provider plan was frozen before the retry state was loaded,
		// so a capability/plan change cannot silently reuse incompatible evidence.
		request := plan.Request
		var observations []releases.Observation
		var seasonLocators []string
		seasonDetail, seasonShared := "", false
		err = nil
		if shareSeason && searchPage != nil {
			observations, seasonLocators, seasonDetail, seasonShared, err = service.seasonAnswer(ctx, integration.ID, search, request, searchNow, &pagingWait, searchPage)
		}
		if !seasonShared && err == nil {
			observations, err = executeSearch(request)
		}
		if err != nil {
			if recovery && errors.Is(err, postgres.ErrConcurrentModification) {
				return nil
			}
			var current interface{ RetryAt() time.Time }
			if errors.As(err, &current) {
				retryAt := current.RetryAt().UTC()
				outcome.State, outcome.RetryAt, outcome.Detail = "deferred", &retryAt, safeIndexerOutcomeCode(err)
				var earliest interface{ RetryAt() time.Time }
				if earliestDeferral == nil || errors.As(earliestDeferral, &earliest) && current.RetryAt().Before(earliest.RetryAt()) {
					earliestDeferral = err
				}
			} else {
				outcome.Detail = safeIndexerOutcomeCode(err)
			}
			outcomes = append(outcomes, outcome)
			continue
		}
		successfulIndexers++
		outcome.State, outcome.Detail = "succeeded", seasonDetail
		outcomes = append(outcomes, outcome)
		for index, observation := range observations {
			observation, evaluation, evaluateErr := evaluateCandidateObservation(observation, search, rules, scopeRules, qualityRules, currentEvaluation, integration.Kind == "oldboys", searchNow)
			if evaluateErr != nil {
				return evaluateErr
			}
			entry := postgres.EvaluatedObservation{Observation: observation, Evaluation: evaluation, ProviderResult: true}
			if seasonShared {
				// A season answer holds every episode; keep this episode's.
				if !episodeInScope(observation, scopeRules) {
					continue
				}
				entry.Stored, entry.LocatorRef = true, seasonLocators[index]
			}
			evaluated = append(evaluated, entry)
		}
	}
	if successfulIndexers == 0 && !recovery {
		if earliestDeferral != nil {
			return earliestDeferral
		}
		return fmt.Errorf("all %d configured indexers failed before returning a valid search response", len(search.Indexers))
	}
	// A new frozen episode mapping can make stored held candidates eligible.
	// Re-score their existing observations with the same policy and scope rules;
	// no provider call or new candidate row is needed. Without this, the first
	// search after a mapping change would keep showing the historical held
	// decision forever because indexers no longer return the old release.
	returned := map[string]bool{}
	for _, entry := range evaluated {
		returned[entry.Observation.IndexerID.String()+"\x00"+entry.Observation.NativeGUID] = true
	}
	if !recovery && search.Media.Kind == catalog.KindSeries && search.EpisodeNumbering.Year != 0 {
		held, heldErr := service.Store.HeldCandidateObservations(ctx, search.Workflow.ID)
		if heldErr != nil {
			return heldErr
		}
		for _, observation := range held {
			// A release the indexers returned again in this search was already
			// evaluated from that fresh answer.
			if reusedObservationIDs[observation.ID] || returned[observation.IndexerID.String()+"\x00"+observation.NativeGUID] {
				continue
			}
			oldboys, planned := indexerKinds[observation.IndexerID]
			if !planned {
				continue
			}
			observation, evaluation, evaluateErr := evaluateCandidateObservation(observation, search, rules, scopeRules, qualityRules, currentEvaluation, oldboys, searchNow)
			if evaluateErr != nil {
				return evaluateErr
			}
			evaluated = append(evaluated, postgres.EvaluatedObservation{Observation: observation, Evaluation: evaluation})
			returned[observation.IndexerID.String()+"\x00"+observation.NativeGUID] = true
		}
	}
	// Each scan searches one of the title's names, so the good releases found
	// under the English title are rarely returned by the next scan under an
	// alias. Re-evaluate recently seen eligible releases so the next slot of a
	// round can try the next one; exclusions, blocks and attempts still apply.
	if !recovery {
		remembered, rememberErr := service.Store.RememberedEligibleObservations(ctx, search.Workflow.ID, search.PolicyVersion, searchNow.Add(-rememberedEligibleWindow), rememberedEligibleLimit)
		if rememberErr != nil {
			return rememberErr
		}
		for _, observation := range remembered {
			if reusedObservationIDs[observation.ID] || returned[observation.IndexerID.String()+"\x00"+observation.NativeGUID] {
				continue
			}
			oldboys, planned := indexerKinds[observation.IndexerID]
			if !planned {
				continue
			}
			observation, evaluation, evaluateErr := evaluateCandidateObservation(observation, search, rules, scopeRules, qualityRules, currentEvaluation, oldboys, searchNow)
			if evaluateErr != nil {
				return evaluateErr
			}
			// Reused keeps the candidate's provider freshness, observation and
			// download locator exactly as the provider last returned them.
			evaluated = append(evaluated, postgres.EvaluatedObservation{Observation: observation, Evaluation: evaluation, Reused: true})
			returned[observation.IndexerID.String()+"\x00"+observation.NativeGUID] = true
		}
	}
	danishGroups, err := service.Store.DanishGroupRecords(ctx)
	if err != nil {
		return err
	}
	holdUnlikelyDanishGroups(evaluated, subtitlePolicy, danishGroups)
	var state *postgres.SearchPartialRetry
	if search.SearchRoundID != (uuid.UUID{}) {
		state = &postgres.SearchPartialRetry{
			WorkflowID:        search.Workflow.ID,
			RoundID:           search.SearchRoundID,
			Mode:              mode,
			IntentFingerprint: intentFingerprint,
			PlannedIndexerIDs: plannedIndexerIDs(planned),
			CompletedIndexers: partialRetry.CompletedIndexers,
		}
	}
	persisted, persistErr := service.Store.PersistSearch(ctx, search, intentFingerprint, evaluated, postgres.SearchPersistenceOptions{
		RecoveryRescan:   recovery,
		RescanGeneration: int64(event.AggregateRevision),
		IndexerOutcomes:  outcomes,
		PartialRetry:     state,
		ReusedIndexerIDs: reusedIndexers,
		// Recovery discovery has its own generation guard and does not advance
		// the workflow revision. A pending paced search event at the waiting
		// revision must not be mistaken for an owner supersede.
		Continuation: !recovery && partialRetryEvent(event),
	}, time.Now().UTC())
	err = persistErr
	if recovery && errors.Is(err, postgres.ErrConcurrentModification) {
		return nil
	}
	if err == nil && !recovery && search.Media.Kind == catalog.KindSeries && (persisted.State == workflows.StateWaiting || persisted.State == workflows.StateHeld) {
		if scope, ok := workflows.ParseVariant(search.Variant); ok && scope.Kind == workflows.VariantSeason {
			_, dispatchErr := service.Store.DispatchAiringSeason(ctx, persisted.ID, time.Now().UTC(), persisted.Revision)
			if dispatchErr != nil && !errors.Is(dispatchErr, postgres.ErrConcurrentModification) {
				return dispatchErr
			}
		}
	}
	return err
}
