package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

const maxReleaseRetrievalAttempts = 2

type RetrievalService struct {
	Store              *postgres.Store
	Scheduler          *indexers.Scheduler
	ResolveSecret      SecretResolver
	OldBoysCredentials *oldboyscredentials.Service
	Transport          http.RoundTripper
}

type altMountConfig struct {
	BaseURL           string `json:"base_url"`
	Authentication    string `json:"authentication"`
	AllowHTTP         bool   `json:"allow_http"`
	Category          string `json:"category"`
	RequestTimeoutMS  int64  `json:"request_timeout_ms"`
	ReportedRoot      string `json:"reported_root"`
	LocalReadOnlyRoot string `json:"local_read_only_root"`
	// Bundled marks the AltMount installed together with Media Manager.
	Bundled bool `json:"bundled"`
}
type altMountSecret struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func newAltMountClient(config altMountConfig, secretRef string, resolveSecret SecretResolver, transport http.RoundTripper) (*altmount.HTTPClient, error) {
	clientConfig := altmount.Config{BaseURL: config.BaseURL, AllowHTTP: config.AllowHTTP, RequestTimeout: time.Duration(config.RequestTimeoutMS) * time.Millisecond}
	switch strings.ToLower(strings.TrimSpace(config.Authentication)) {
	case "anonymous_admin":
		clientConfig.AllowAnonymousAdmin = true
	case "", "session":
		if resolveSecret == nil {
			return nil, errors.New("AltMount secret resolver is unavailable")
		}
		secretValue, err := resolveSecret(secretRef)
		if err != nil {
			return nil, err
		}
		var secret altMountSecret
		if err := json.Unmarshal([]byte(secretValue), &secret); err != nil {
			return nil, err
		}
		clientConfig.Username, clientConfig.Password = secret.Username, secret.Password
	default:
		return nil, errors.New("unsupported AltMount authentication mode")
	}
	return altmount.New(clientConfig, transport)
}

func (service *RetrievalService) Handle(ctx context.Context, event postgres.OutboxEvent) error {
	var payload struct {
		WorkflowID  string `json:"workflow_id"`
		CandidateID string `json:"candidate_id"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	workflowID, err := uuid.Parse(payload.WorkflowID)
	if err != nil {
		return err
	}
	candidateID, err := uuid.Parse(payload.CandidateID)
	if err != nil {
		return err
	}
	retrieval, err := service.Store.LoadRetrievalContext(ctx, workflowID, candidateID)
	if errors.Is(err, postgres.ErrNotFound) {
		// The candidate is no longer the workflow's selection (for example a
		// quality policy change cleared it for a fresh search). Like a revision
		// mismatch, this event is stale and must never retrieve or retry.
		return nil
	}
	if err != nil {
		return err
	}
	if retrieval.Workflow.State == workflows.StateSubmitting && retrieval.Workflow.GrabAttemptID != nil {
		return service.Store.MarkAltMountUnknown(ctx, workflowID, *retrieval.Workflow.GrabAttemptID, time.Now().UTC())
	}
	if event.AggregateRevision != retrieval.Workflow.Revision || retrieval.Workflow.State != workflows.StateCandidateSelected {
		return nil
	}
	allowed, err := service.Store.PrepareReleaseRetrieval(ctx, retrieval, time.Now().UTC())
	if err != nil || !allowed {
		return err
	}
	if retrieval.DownloadClient.Kind != "altmount" {
		return errors.New("selected download client adapter is not implemented")
	}
	// The last attempt fetched the NZB and then could not reach AltMount.
	// Every fetch spends one of the indexer's grabs, so this attempt reaches
	// AltMount first and, while it is still down, waits without fetching the
	// same NZB again.
	var altMountClient *altmount.HTTPClient
	var config altMountConfig
	if event.LastError == downloadClientUnavailableCode {
		if altMountClient, config, err = service.downloadClient(ctx, retrieval); err != nil {
			return err
		}
	}
	var indexerConfiguration indexerConfig
	if err := json.Unmarshal(retrieval.Indexer.Config, &indexerConfiguration); err != nil {
		return err
	}
	if (retrieval.Indexer.Kind != "newznab" && retrieval.Indexer.Kind != "oldboys") || !retrieval.Indexer.Enabled || !indexerConfiguration.ModeVerified {
		// The indexer was switched off (or lost its commission) after this
		// release was selected. Retrying can never succeed, so record it as a
		// retrieval failure: the workflow moves to a known alternative on an
		// enabled indexer, or to owner attention, instead of retrying forever.
		// No provider request is made.
		detail := "the selected release's indexer is switched off or not commissioned; another release is tried"
		return service.Store.RecordReleaseRetrievalFailure(ctx, retrieval, "indexer_not_commissioned", detail, time.Now().UTC())
	}
	budget := indexers.IndexerBudget(retrieval.Indexer.Kind, indexerConfiguration.MinimumIntervalMS, indexerConfiguration.QueryLimit, indexerConfiguration.GrabLimit, indexerConfiguration.BudgetWindow)
	if err := service.Scheduler.Configure(retrieval.Indexer.ID.String(), budget); err != nil {
		return err
	}
	guard := func(guardCtx context.Context) error {
		allowed, guardErr := service.Store.PrepareReleaseRetrieval(guardCtx, retrieval, time.Now().UTC())
		if guardErr != nil {
			return guardErr
		}
		if !allowed {
			return postgres.ErrConcurrentModification
		}
		return nil
	}
	var nzb newznab.NZBPackage
	if retrieval.Indexer.Kind == "oldboys" {
		client, clientErr := newOldBoysClient(ctx, service.Store, service.Scheduler, service.OldBoysCredentials, retrieval.Indexer, service.Transport)
		if clientErr != nil {
			return clientErr
		}
		if retrieval.DownloadLocatorRef != "native:"+retrieval.NativeID {
			return errors.New("native OldBoys release contains an unexpected download locator")
		}
		nzb, err = client.GetNZBPackageGuarded(ctx, retrieval.NativeID, guard)
	} else {
		apiKey, secretErr := service.ResolveSecret(retrieval.Indexer.SecretRef)
		if secretErr != nil {
			return secretErr
		}
		client, clientErr := newznab.New(newznab.Config{IndexerID: retrieval.Indexer.ID.String(), BaseURL: indexerConfiguration.BaseURL, APIKey: apiKey, AllowHTTP: indexerConfiguration.AllowHTTP}, service.Scheduler, service.Transport)
		if clientErr != nil {
			return clientErr
		}
		retrievalID, idErr := newznab.RetrievalID(retrieval.NativeID, indexerConfiguration.BaseURL)
		if idErr != nil {
			return service.retryOrRecordRetrievalFailure(ctx, event, retrieval, idErr)
		}
		if reason, rejected := service.checkSelectedNFO(ctx, retrieval, client); rejected {
			// Like an unsupported package: excluded before any grab, job or
			// round slot, and the next candidate is searched immediately.
			return service.Store.RecordPreSubmissionRejection(ctx, retrieval, nfoRejectionKind, reason, time.Now().UTC())
		}
		nzb, err = client.GetNZBPackageFromLocatorGuarded(ctx, retrievalID, retrieval.DownloadLocatorRef, guard)
	}
	if errors.Is(err, postgres.ErrConcurrentModification) {
		return nil
	}
	var budgetExhausted indexers.RequestBudgetError
	if errors.As(err, &budgetExhausted) {
		// The grab budget was checked before any provider request. Rather
		// than idle until this indexer's window resets, take the identical
		// release from an indexer that still has grab budget.
		switched, switchErr := service.Store.SelectCrossPostWithGrabBudget(ctx, retrieval, time.Now().UTC())
		if switchErr != nil {
			return switchErr
		}
		if switched {
			return nil
		}
	}
	if err != nil {
		return service.retryOrRecordRetrievalFailure(ctx, event, retrieval, err)
	}
	if files, filesErr := newznab.PackageFiles(nzb.Body); filesErr == nil {
		if classification := releases.ClassifyPackageFiles(files); classification.Kind == releases.PackageUnsupported {
			// Screen before the submission intent: a pre-upload rejection
			// must not create a job or spend one of the round's two attempt
			// slots. The exact release is excluded and the next candidate is
			// searched immediately.
			detail := "release package rejected before AltMount submission: " + classification.Reason
			return service.Store.RecordPreSubmissionRejection(ctx, retrieval, classification.Code, detail, time.Now().UTC())
		}
	}
	if altMountClient == nil {
		if altMountClient, config, err = service.downloadClient(ctx, retrieval); err != nil {
			return err
		}
	}
	intent, err := service.Store.BeginAltMountSubmission(ctx, retrieval, nzb.Identity, time.Now().UTC())
	if err != nil {
		return err
	}
	if !intent.ShouldSubmit {
		if intent.State == "submitting" {
			return service.Store.MarkAltMountUnknown(ctx, workflowID, intent.JobID, time.Now().UTC())
		}
		return nil
	}
	upload := altmount.UploadRequest{Filename: intent.Filename, Size: int64(len(nzb.Body)), Category: config.Category, Priority: altmount.PriorityNormal, Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(nzb.Body)), nil }}
	item, err := altMountClient.UploadNZB(ctx, upload)
	if err != nil {
		var ambiguous altmount.AmbiguousSubmissionError
		var apiError altmount.APIError
		if errors.As(err, &ambiguous) || errors.As(err, &apiError) && (apiError.StatusCode == http.StatusRequestTimeout || apiError.StatusCode == http.StatusTooManyRequests || apiError.StatusCode >= 500) {
			return service.Store.MarkAltMountUnknown(ctx, workflowID, intent.JobID, time.Now().UTC())
		}
		return service.Store.MarkAltMountFailed(ctx, workflowID, intent.JobID, time.Now().UTC())
	}
	return service.Store.MarkAltMountSubmitted(ctx, workflowID, intent.JobID, int64(item.ID), time.Now().UTC())
}

// downloadClientRetryInterval is how soon a retrieval that could not reach
// AltMount is tried again; the retry reaches AltMount before the indexer.
const downloadClientRetryInterval = 5 * time.Minute

// downloadClientUnavailableCode is the outbox error a retrieval records when
// it could not reach AltMount.
const downloadClientUnavailableCode = "altmount_unavailable"

// downloadClient reads the AltMount settings and logs in. Every failure is a
// downloadClientUnavailableError: the retrieval waits and tries again.
func (service *RetrievalService) downloadClient(ctx context.Context, retrieval postgres.RetrievalContext) (*altmount.HTTPClient, altMountConfig, error) {
	var config altMountConfig
	if err := json.Unmarshal(retrieval.DownloadClient.Config, &config); err != nil {
		return nil, config, downloadClientUnavailable(err)
	}
	client, err := newAltMountClient(config, retrieval.DownloadClient.SecretRef, service.ResolveSecret, service.Transport)
	if err != nil {
		return nil, config, downloadClientUnavailable(err)
	}
	if _, err := client.Login(ctx); err != nil {
		return nil, config, downloadClientUnavailable(err)
	}
	return client, config, nil
}

type downloadClientUnavailableError struct {
	until time.Time
	cause error
}

func (err downloadClientUnavailableError) Error() string {
	return "AltMount is not reachable: " + err.cause.Error()
}
func (err downloadClientUnavailableError) Unwrap() error      { return err.cause }
func (err downloadClientUnavailableError) RetryAt() time.Time { return err.until.UTC() }
func (err downloadClientUnavailableError) SafeCode() string {
	return downloadClientUnavailableCode
}

func downloadClientUnavailable(cause error) error {
	return downloadClientUnavailableError{until: time.Now().Add(downloadClientRetryInterval), cause: cause}
}

func (service *RetrievalService) retryOrRecordRetrievalFailure(ctx context.Context, event postgres.OutboxEvent, retrieval postgres.RetrievalContext, cause error) error {
	var deferred interface{ RetryAt() time.Time }
	if errors.As(cause, &deferred) {
		if terminalRetrievalAccessFailure(event.LastError) {
			detail := "selected release NZB access was rejected after one bounded request (" + event.LastError + ")"
			return service.Store.RecordReleaseRetrievalFailure(ctx, retrieval, event.LastError, detail, time.Now().UTC())
		}
		return cause
	}
	code := "release_retrieval_failed"
	var coded interface{ SafeCode() string }
	if errors.As(cause, &coded) {
		code = coded.SafeCode()
	}
	if terminalRetrievalAccessFailure(code) {
		detail := "selected provider rejected NZB access (" + code + "); avoid this provider for the remainder of this round"
		return service.Store.RecordReleaseRetrievalFailure(ctx, retrieval, code, detail, time.Now().UTC())
	}
	if event.Attempts < maxReleaseRetrievalAttempts {
		return cause
	}
	detail := "selected release NZB could not be retrieved after two bounded requests (" + code + ")"
	if err := service.Store.RecordReleaseRetrievalFailure(ctx, retrieval, code, detail, time.Now().UTC()); err != nil {
		return errors.Join(cause, err)
	}
	return nil
}

func terminalRetrievalAccessFailure(safeCode string) bool {
	return safeCode == "newznab_http_401" || safeCode == "newznab_http_403" || safeCode == "oldboys_http_401" || safeCode == "oldboys_http_403"
}
