package acquisition

import (
	"context"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/postgres"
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
