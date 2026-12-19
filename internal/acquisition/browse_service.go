package acquisition

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"golang.org/x/sync/singleflight"
)

type BrowseRelease struct {
	cachedHash [32]byte
	UploadKey  string          `json:"upload_key,omitempty"`
	Cached     bool            `json:"nzb_cached,omitempty"`
	Unreadable bool            `json:"recently_unreadable,omitempty"`
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Indexer    string          `json:"indexer"`
	Facts      []releases.Fact `json:"facts"`
	ObservedAt time.Time       `json:"observed_at"`
}
type BrowseProvider struct {
	Name  string `json:"name"`
	State string `json:"state"`
}
type BrowseResult struct {
	Releases  []BrowseRelease  `json:"releases"`
	Providers []BrowseProvider `json:"providers"`
	ExpiresAt time.Time        `json:"expires_at"`
}
type browseChoice struct {
	input       BrowseInput
	integration postgres.Integration
	observation releases.Observation
	// locator is the sanitized download locator reference; it is what a
	// stored choice keeps instead of the provider's raw download URL.
	locator string
	expires time.Time
}
type browseCache struct {
	result BrowseResult
	until  time.Time
}
type BrowseService struct {
	Search   *SearchService
	NZBCache *NZBCache
	mu       sync.Mutex
	choices  map[string]browseChoice
	cache    map[BrowseInput]browseCache
	// OldBoys rows are shared by query, before per-episode filtering.
	oldBoysCache  map[string]oldBoysBrowseCache
	seasonCache   map[string]seasonBrowseCache
	detailCache   map[string]detailBrowseCache
	nfoFlights    map[string]chan struct{}
	answers       map[string]providerAnswer
	EnrichDetails bool
	flights       singleflight.Group
	active        int
	slotWait      chan struct{}
}

type detailBrowseCache struct {
	observation releases.Observation
	until       time.Time
}

type seasonBrowseCache struct {
	observations []releases.Observation
	until        time.Time
}

type oldBoysBrowseCache struct {
	observations []releases.Observation
	until        time.Time
	// A full page may omit results. Movie searches load the rest in the
	// background. Series searches can narrow the query instead.
	partial bool
}

func (s *BrowseService) Browse(ctx context.Context, in BrowseInput) (BrowseResult, error) {
	if !in.Valid() {
		return BrowseResult{}, ErrBrowseInput
	}
	in.Title = strings.TrimSpace(in.Title)
	background := in.Background
	audioPriority := background && in.AudioPriority
	in.Background, in.AudioPriority = false, false
	allowances, err := s.Search.Store.StreamingGrabAllowances(ctx, time.Now().UTC())
	if err != nil {
		return BrowseResult{}, err
	}
	s.mu.Lock()
	cached, ok := s.cache[in]
	s.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return s.streamEvidence(ctx, filterBrowseGrabBudgets(cached.result, allowances, s.grabFree), audioPriority), nil
	}
	key, _ := json.Marshal(in)
	result := s.flights.DoChan(string(key), func() (any, error) {
		// A single disconnected viewer must not cancel a shared bounded search.
		work, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		return s.search(work, in, allowances, background, audioPriority)
	})
	select {
	case <-ctx.Done():
		return BrowseResult{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return BrowseResult{}, r.Err
		}
		return s.streamEvidence(ctx, filterBrowseGrabBudgets(r.Val.(BrowseResult), allowances, s.grabFree), audioPriority), nil
	}
}
