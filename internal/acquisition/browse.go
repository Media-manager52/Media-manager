package acquisition

// Interactive browsing shares the production Newznab adapter and durable budget
// scheduler, but never creates an acquisition workflow or selects a release.
import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/adapters/oldboys"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
	"golang.org/x/sync/singleflight"
)

var ErrBrowseExpired = errors.New("release choice expired; refresh the stream list")
var ErrBrowseInput = errors.New("invalid streaming search")
var browseIMDb = regexp.MustCompile(`^tt[0-9]{1,10}$`)

const (
	// Every provider gets its own goroutine so a slow pacing wait on one
	// indexer cannot serialize the remaining providers. The shared scheduler
	// still enforces the real global and per-indexer request limits.
	browseProviderConcurrency = indexers.BrowseConcurrency
	// Optional details/NFO lookups enrich a release only when the provider
	// search omitted the fields. Keep that work off the critical path when a
	// provider is slow.
	browseEnrichmentTimeout = 5 * time.Second
	// Bounded retention for interactive choices and search results. Evict the
	// oldest entries instead of failing every new search once a heavy viewer
	// has opened enough titles.
	maxBrowseChoices = 10000
	maxBrowseCache   = 128
	// providerAnswerTTL keeps each provider's last answer for a title as long
	// as a complete stream list is cached, so a list rebuilt after a slow
	// provider answered late does not ask the fast providers again.
	providerAnswerTTL = 5 * time.Minute
	// seasonCacheTTL keeps a season search for a binge. A missing episode in a
	// cached season still triggers the exact episode search.
	seasonCacheTTL = 2 * time.Hour
)

// A viewer waits for the stream list. After browseSoftDeadline the list is
// answered with the providers that have replied, unless no release with
// Danish subtitles or audio has arrived yet or OldBoys (Danish dubs) is still
// on its first page; then up to browseDanishDeadline. Slower providers finish
// in the background: their answer is kept and the cached list dropped, so the
// next open (the addon keeps a deferred list for 30 seconds) includes them.
var (
	browseSoftDeadline   = 2500 * time.Millisecond
	browseDanishDeadline = 4500 * time.Millisecond
)

type browseCandidate struct {
	choice  browseChoice
	release BrowseRelease
}

type providerAnswer struct {
	provider   BrowseProvider
	candidates []browseCandidate
	until      time.Time
}

type BrowseInput struct {
	Kind catalog.MediaKind `json:"kind"`
	IMDb string            `json:"imdb_id,omitempty"`
	// TMDB identifies titles that have no IMDb id, such as many new Danish
	// series; it is used only when imdb_id is empty.
	TMDB    uint32 `json:"tmdb_id,omitempty"`
	Title   string `json:"title"`
	Year    uint16 `json:"year"`
	Season  uint16 `json:"season"`
	Episode uint16 `json:"episode"`
	// AiredAt is the episode's broadcast time (RFC 3339) from the viewer's
	// metadata. Wrestling shows are uploaded by air date, not by episode.
	AiredAt string `json:"aired_at,omitempty"`
	// Event identifies a sports event that has neither an IMDb nor a TMDB
	// title (most new UFC Fight Nights), such as "ufc:2026-11-21". It is used
	// only for a sports event movie, which is searched by its title (a fight
	// card by its number or fighters), never by an identity.
	Event string `json:"event_id,omitempty"`
}

var browseEvent = regexp.MustCompile(`^[a-z]{2,12}:[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func (in BrowseInput) Valid() bool {
	identified := browseIMDb.MatchString(in.IMDb) || (in.IMDb == "" && in.TMDB > 0 && in.TMDB <= 1_000_000_000)
	if in.Event != "" {
		_, boxing := parseBoxingCard(in)
		identified = in.IMDb == "" && in.TMDB == 0 && browseEvent.MatchString(in.Event) && in.Kind == catalog.KindMovie &&
			(sportsEventTitle.MatchString(strings.TrimSpace(in.Title)) || boxing)
	}
	return identified && len(strings.TrimSpace(in.Title)) > 0 && len(in.Title) <= 250 && in.Year >= 1880 && in.Year <= 2200 &&
		((in.Kind == catalog.KindMovie && in.Season == 0 && in.Episode == 0) || (in.Kind == catalog.KindSeries && in.Season > 0 && in.Season <= 999 && in.Episode > 0 && in.Episode <= 9999)) &&
		(in.AiredAt == "" || (in.Kind == catalog.KindSeries && len(in.AiredAt) <= 40 && len(in.airDates()) > 0))
}

// airDates are the calendar dates an episode can be named by: the US Eastern
// date first (WWE, AEW and UFC are American broadcasts; SmackDown on Friday
// night is 04:00 UTC on Saturday), then the UTC date.
func (in BrowseInput) airDates() []string {
	aired, err := time.Parse(time.RFC3339, strings.TrimSpace(in.AiredAt))
	if err != nil || aired.Year() < 1900 || aired.Year() > 2200 {
		return nil
	}
	dates := []string{aired.UTC().Format("2006-01-02")}
	if eastern, err := time.LoadLocation("America/New_York"); err == nil {
		if local := aired.In(eastern).Format("2006-01-02"); local != dates[0] {
			dates = []string{local, dates[0]}
		}
	}
	return dates
}

// identities returns the external identity the viewer supplied: the IMDb id
// when present, otherwise the TMDB id.
func (in BrowseInput) identities() []catalog.ExternalIdentity {
	if in.Event != "" {
		return nil
	}
	if in.IMDb != "" {
		return []catalog.ExternalIdentity{{Namespace: "imdb", Value: in.IMDb, State: catalog.IdentityVerified, Source: "addon"}}
	}
	return []catalog.ExternalIdentity{{Namespace: "tmdb", Value: strconv.FormatUint(uint64(in.TMDB), 10), State: catalog.IdentityVerified, Source: "addon"}}
}

func (in BrowseInput) identityKey() string {
	if in.Event != "" {
		return "event:" + in.Event
	}
	if in.IMDb != "" {
		return in.IMDb
	}
	return "tmdb:" + strconv.FormatUint(uint64(in.TMDB), 10)
}

type BrowseRelease struct {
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
	// OldBoys is queried by title only, so its rows are shared by every
	// episode in that season/title. Cache them separately from the exact
	// Newznab episode searches.
	oldBoysCache  map[string]oldBoysBrowseCache
	seasonCache   map[string]seasonBrowseCache
	detailCache   map[string]detailBrowseCache
	answers       map[string]providerAnswer
	EnrichDetails bool
	flights       singleflight.Group
	active        int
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
	// partial marks page one while the remaining pages are still being
	// fetched in the background.
	partial bool
}

func (s *BrowseService) Browse(ctx context.Context, in BrowseInput) (BrowseResult, error) {
	if !in.Valid() {
		return BrowseResult{}, ErrBrowseInput
	}
	in.Title = strings.TrimSpace(in.Title)
	allowances, err := s.Search.Store.StreamingGrabAllowances(ctx, time.Now().UTC())
	if err != nil {
		return BrowseResult{}, err
	}
	s.mu.Lock()
	cached, ok := s.cache[in]
	s.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return filterBrowseGrabBudgets(cached.result, allowances), nil
	}
	key, _ := json.Marshal(in)
	result := s.flights.DoChan(string(key), func() (any, error) {
		// A single disconnected viewer must not cancel a shared bounded search.
		work, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		return s.search(work, in, allowances)
	})
	select {
	case <-ctx.Done():
		return BrowseResult{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return BrowseResult{}, r.Err
		}
		return filterBrowseGrabBudgets(r.Val.(BrowseResult), allowances), nil
	}
}
func (s *BrowseService) search(ctx context.Context, in BrowseInput, allowances map[string]postgres.IndexerAllowance) (BrowseResult, error) {
	s.mu.Lock()
	if s.active >= 4 {
		s.mu.Unlock()
		return BrowseResult{}, errors.New("streaming search capacity reached")
	}
	s.active++
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.active--; s.mu.Unlock() }()
	all, err := s.Search.Store.ListIntegrations(ctx)
	if err != nil {
		return BrowseResult{}, err
	}
	media, err := s.browseMedia(ctx, in)
	if err != nil {
		return BrowseResult{}, err
	}
	search := postgres.SearchContext{Media: media, Variant: "default"}
	if in.Kind == catalog.KindSeries {
		search.Variant = fmt.Sprintf("season:%02d:episode:%02d", in.Season, in.Episode)
	}
	result := BrowseResult{Releases: []BrowseRelease{}, Providers: []BrowseProvider{}, ExpiresAt: time.Now().UTC().Add(6 * time.Hour)}
	choices := map[string]browseChoice{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	lanes := make(chan struct{}, browseProviderConcurrency)
	var candidates []browseCandidate
	started := time.Now()
	var timings []browseTiming
	// Providers outlive this call when they miss the soft deadline, so they
	// do not use the caller's context, which ends when the list is answered.
	providerCtx, cancelProviders := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	pending := map[string]string{} // provider name -> kind, until it answers
	closed := false
	finish := func(i postgres.Integration, provider BrowseProvider, local []browseCandidate, elapsed time.Duration) {
		if provider.State == "complete" {
			s.storeProviderAnswer(i.ID.String(), in, provider, local)
		}
		mu.Lock()
		delete(pending, i.Name)
		if closed {
			mu.Unlock()
			if provider.State == "complete" && len(local) > 0 {
				s.dropBrowseLists(in)
			}
			return
		}
		defer mu.Unlock()
		result.Providers = append(result.Providers, provider)
		timings = append(timings, browseTiming{name: i.Name, state: provider.State, elapsed: elapsed})
		candidates = append(candidates, local...)
	}
	for _, integration := range all {
		var cfg indexerConfig
		if !integration.Enabled || json.Unmarshal(integration.Config, &cfg) != nil {
			continue
		}
		if integration.Kind != "newznab" && integration.Kind != "oldboys" {
			continue
		}
		if integration.Kind == "newznab" && !cfg.ModeVerified {
			continue
		}
		if allowance, ok := allowances[integration.Name]; ok && allowance.Blocked {
			mu.Lock()
			result.Providers = append(result.Providers, BrowseProvider{Name: integration.Name, State: "budget_exhausted"})
			mu.Unlock()
			continue
		}
		if answer, ok := s.providerAnswer(integration.ID.String(), in, result.ExpiresAt); ok {
			finish(integration, answer.provider, answer.candidates, 0)
			continue
		}
		mu.Lock()
		pending[integration.Name] = integration.Kind
		mu.Unlock()
		wg.Add(1)
		go func(i postgres.Integration, c indexerConfig) {
			defer wg.Done()
			ctx := providerCtx
			providerStarted := time.Now()
			select {
			case lanes <- struct{}{}:
				defer func() { <-lanes }()
			case <-ctx.Done():
				finish(i, BrowseProvider{Name: i.Name, State: "unavailable"}, nil, time.Since(providerStarted))
				return
			}
			provider := BrowseProvider{Name: i.Name, State: "unavailable"}
			var observations []releases.Observation
			var client *newznab.Client
			var e error
			oldBoysPartial := false
			if i.Kind == "oldboys" {
				if budgetErr := s.Search.Scheduler.Configure(i.ID.String(), indexers.NewznabBudget(c.MinimumIntervalMS, c.QueryLimit, c.GrabLimit, c.BudgetWindow)); budgetErr != nil {
					e = budgetErr
				} else {
					native, clientErr := newOldBoysClient(ctx, s.Search.Store, s.Search.Scheduler, s.Search.OldBoysCredentials, i, s.Search.Transport)
					if clientErr != nil {
						e = clientErr
					} else {
						observations, oldBoysPartial, e = s.oldBoysBrowseObservations(ctx, native, i.ID.String(), oldBoysBrowseInput(in, media))
					}
				}
			} else {
				client, e = s.client(i, c)
				if e == nil {
					observations, e = s.browseNewznab(ctx, client, i, c, search, media, in)
				}
			}
			if e == nil && oldBoysPartial {
				// More OldBoys pages are on their way; the list is cached
				// briefly so the next open includes them.
				provider.State = "deferred"
			} else if e == nil {
				provider.State = "complete"
			} else {
				var retry interface{ RetryAt() time.Time }
				if errors.As(e, &retry) {
					provider.State = "deferred"
				}
			}

			// Extended search already includes media attributes on many indexers.
			// Bound optional enrichment to one matching release per provider so
			// opening a title cannot fan out hundreds of API requests. A short
			// budget keeps a slow details/NFO endpoint from delaying playback
			// choices; the unenriched extended-search facts remain usable.
			if e == nil && client != nil && s.EnrichDetails {
				enrichCtx, cancel := context.WithTimeout(ctx, browseEnrichmentTimeout)
				defer cancel()
				for n, observation := range observations {
					if !browseMatches(releases.InferTitleFacts(observation, time.Now().UTC()), media, in) {
						continue
					}
					observations[n] = s.enrichObservation(enrichCtx, client, i.ID.String(), observation)
					break
				}
			}
			seen := map[string]bool{}
			var local []browseCandidate
			for _, o := range observations {
				if len(local) >= 300 {
					break
				}
				if seen[o.NativeGUID] {
					continue
				}
				seen[o.NativeGUID] = true
				o = releases.InferTitleFacts(o, time.Now().UTC())
				if i.Kind == "oldboys" {
					if !oldBoysBrowseMatches(o, media, in) {
						continue
					}
				} else {
					if !browseMatches(o, media, in) {
						continue
					}
					if _, e := newznab.RetrievalID(o.NativeGUID, c.BaseURL); e != nil {
						continue
					}
				}
				o.Fields = nil // Only exact identity, locator and normalized display facts are retained.
				local = append(local, browseCandidate{
					choice:  browseChoice{input: in, integration: i, observation: o, locator: newznab.DownloadLocatorReference(o.DownloadURL, o.NativeGUID), expires: result.ExpiresAt},
					release: BrowseRelease{Title: o.Title, Indexer: i.Name, Facts: o.Facts, ObservedAt: o.ObservedAt},
				})
			}
			finish(i, provider, local, time.Since(providerStarted))
		}(integration, cfg)
	}
	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		cancelProviders()
		close(allDone)
	}()
	waitForBrowseProviders(allDone, started, func() bool {
		mu.Lock()
		defer mu.Unlock()
		if !hasDanishCandidate(candidates) {
			return true
		}
		for _, kind := range pending {
			if kind == "oldboys" {
				return true
			}
		}
		return false
	})
	mu.Lock()
	closed = true
	for name := range pending {
		result.Providers = append(result.Providers, BrowseProvider{Name: name, State: "deferred"})
		timings = append(timings, browseTiming{name: name, state: "late", elapsed: time.Since(started)})
	}
	candidates = append([]browseCandidate(nil), candidates...)
	mu.Unlock()
	logBrowseTimings(in, time.Since(started), timings)
	sort.Slice(result.Providers, func(i, j int) bool { return result.Providers[i].Name < result.Providers[j].Name })
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i].release, candidates[j].release
		ra, rb := browseRank(a.Facts), browseRank(b.Facts)
		if ra != rb {
			return ra > rb
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Indexer < b.Indexer
	})
	if len(candidates) > 300 {
		candidates = candidates[:300]
	}
	for _, candidate := range candidates {
		token := uuid.NewV4().String()
		candidate.release.ID = token
		choices[token] = candidate.choice
		result.Releases = append(result.Releases, candidate.release)
	}
	s.persistChoices(ctx, choices)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.choices == nil {
		s.choices = map[string]browseChoice{}
		s.cache = map[BrowseInput]browseCache{}
	}
	now := time.Now()
	for k, v := range s.choices {
		if now.After(v.expires) {
			delete(s.choices, k)
		}
	}
	for k, v := range s.cache {
		if now.After(v.until) {
			delete(s.cache, k)
		}
	}
	// Keep the in-memory copy bounded without making the next search fail. An
	// evicted choice is still read back from streaming_choices, so this only
	// costs one database read for a stale player URL.
	for len(s.choices)+len(choices) > maxBrowseChoices {
		oldestKey := ""
		var oldest time.Time
		for key, value := range s.choices {
			if oldestKey == "" || value.expires.Before(oldest) {
				oldestKey, oldest = key, value.expires
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.choices, oldestKey)
	}
	for len(s.cache) >= maxBrowseCache {
		oldestKey := BrowseInput{}
		var oldest time.Time
		found := false
		for key, value := range s.cache {
			if !found || value.until.Before(oldest) {
				oldestKey, oldest, found = key, value.until, true
			}
		}
		if !found {
			break
		}
		delete(s.cache, oldestKey)
	}
	for k, v := range choices {
		s.choices[k] = v
	}
	ttl := 5 * time.Minute
	for _, p := range result.Providers {
		if p.State != "complete" {
			ttl = 30 * time.Second
			break
		}
	}
	s.cache[in] = browseCache{result: result, until: now.Add(ttl)}
	return result, nil
}

// enrichObservation caches optional details/NFO lookups by provider release.
// The same release is otherwise inspected again for every episode that hits
// the provider's search result.
func (s *BrowseService) enrichObservation(ctx context.Context, client *newznab.Client, providerID string, observation releases.Observation) releases.Observation {
	if hasProviderSubtitles(observation) {
		return observation
	}
	key := providerID + "|" + observation.NativeGUID
	now := time.Now()
	s.mu.Lock()
	cached, ok := s.detailCache[key]
	s.mu.Unlock()
	if ok && now.Before(cached.until) {
		return cached.observation
	}
	enriched, err := client.InspectMedia(ctx, observation)
	if waitBrowsePacing(ctx, err) {
		enriched, err = client.InspectMedia(ctx, observation)
	}
	if err == nil {
		observation = enriched
	}
	if ctx.Err() == nil && !hasProviderSubtitles(observation) && client.AdvertisesNFO(observation) {
		enriched, err = client.InspectNFO(ctx, observation)
		if waitBrowsePacing(ctx, err) {
			enriched, err = client.InspectNFO(ctx, observation)
		}
		if err == nil {
			observation = enriched
		}
	}
	s.mu.Lock()
	if s.detailCache == nil {
		s.detailCache = map[string]detailBrowseCache{}
	}
	if len(s.detailCache) >= 2000 {
		for oldKey, entry := range s.detailCache {
			if now.After(entry.until) {
				delete(s.detailCache, oldKey)
			}
		}
		if len(s.detailCache) >= 2000 {
			for oldKey := range s.detailCache {
				delete(s.detailCache, oldKey)
				break
			}
		}
	}
	s.detailCache[key] = detailBrowseCache{observation: observation, until: now.Add(24 * time.Hour)}
	s.mu.Unlock()
	return observation
}

// browseNewznab performs a season-wide Newznab search once and reuses it for
// later episodes. A season query is intentionally attempted first because it
// can return the complete season or a pack; if that provider only returns
// episode-specific results, the exact episode request is used as a fallback.
func (s *BrowseService) browseNewznab(ctx context.Context, client *newznab.Client, i postgres.Integration, c indexerConfig, search postgres.SearchContext, media catalog.MediaItem, in BrowseInput) ([]releases.Observation, error) {
	if card, ok := parseBoxingCard(in); ok {
		return s.searchBoxing(ctx, client, card)
	}
	if in.Kind == catalog.KindMovie && sportsEventTitle.MatchString(strings.TrimSpace(media.Title)) {
		return s.searchSportsEvent(ctx, client, media)
	}
	if dates := in.airDates(); in.Kind == catalog.KindSeries && len(dates) > 0 && sportsTitle(media, in) != "" {
		return s.searchSportsEpisode(ctx, client, sportsTitle(media, in), dates[0])
	}
	if in.Kind != catalog.KindSeries || in.Season < 1 {
		return s.searchNewznab(ctx, client, i, c, search)
	}
	key := i.ID.String() + "|" + in.identityKey() + "|" + strconv.Itoa(int(in.Season))
	now := time.Now()
	s.mu.Lock()
	cached, hasCache := s.seasonCache[key]
	s.mu.Unlock()
	if hasCache && now.Before(cached.until) {
		if seasonHasEpisode(cached.observations, media, in) {
			return append([]releases.Observation(nil), cached.observations...), nil
		}
		// The cached season may only contain packs or a different episode.
		// Ask for the exact episode, then merge it into the season cache.
		exact, err := s.searchNewznab(ctx, client, i, c, search)
		if err != nil {
			return nil, err
		}
		s.mergeSeasonCache(key, exact, now)
		return exact, nil
	}
	seasonSearch := search
	seasonSearch.Variant = workflows.SeasonVariant(in.Season)
	season, seasonErr := s.searchNewznab(ctx, client, i, c, seasonSearch)
	if seasonErr == nil {
		s.storeSeasonCache(key, season, now)
		if seasonHasEpisode(season, media, in) {
			return season, nil
		}
	}
	exact, err := s.searchNewznab(ctx, client, i, c, search)
	if err != nil {
		return nil, err
	}
	if seasonErr == nil {
		s.mergeSeasonCache(key, exact, now)
	}
	return exact, nil
}

func (s *BrowseService) searchNewznab(ctx context.Context, client *newznab.Client, i postgres.Integration, c indexerConfig, search postgres.SearchContext) ([]releases.Observation, error) {
	request := buildRequest(search, c)
	request.Extended = true
	// A viewer list reads one page while someone waits for it; larger pages
	// are for acquisition searches only.
	if request.Limit > defaultSearchPageLimit {
		request.Limit = defaultSearchPageLimit
	}
	return client.BrowseSearch(ctx, request)
}

func seasonHasEpisode(observations []releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	for _, observation := range observations {
		if browseMatches(releases.InferTitleFacts(observation, time.Now().UTC()), media, in) {
			return true
		}
	}
	return false
}

func (s *BrowseService) storeSeasonCache(key string, observations []releases.Observation, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seasonCache == nil {
		s.seasonCache = map[string]seasonBrowseCache{}
	}
	if len(s.seasonCache) >= 200 {
		for oldKey, entry := range s.seasonCache {
			if now.After(entry.until) {
				delete(s.seasonCache, oldKey)
			}
		}
		if len(s.seasonCache) >= 200 {
			for oldKey := range s.seasonCache {
				delete(s.seasonCache, oldKey)
				break
			}
		}
	}
	s.seasonCache[key] = seasonBrowseCache{observations: append([]releases.Observation(nil), observations...), until: now.Add(seasonCacheTTL)}
}

func (s *BrowseService) mergeSeasonCache(key string, observations []releases.Observation, now time.Time) {
	s.mu.Lock()
	entry := s.seasonCache[key]
	if entry.until.IsZero() || now.After(entry.until) {
		entry = seasonBrowseCache{until: now.Add(seasonCacheTTL)}
	}
	seen := map[string]bool{}
	for _, observation := range entry.observations {
		seen[observation.NativeGUID] = true
	}
	for _, observation := range observations {
		if !seen[observation.NativeGUID] {
			entry.observations = append(entry.observations, observation)
		}
	}
	s.seasonCache[key] = entry
	s.mu.Unlock()
}

func oldBoysBrowseRequest(in BrowseInput) oldboys.SearchRequest {
	title := releases.SearchQueryTitle(in.Title)
	category := oldboys.MovieCategory
	if in.Kind == catalog.KindSeries {
		category = oldboys.SeriesCategory
	}
	// Ask for the title, not the exact episode: OldBoys' native filter is
	// title-oriented and the scene scope is enforced after parsing. This also
	// finds multi-episode uploads that cover the requested episode.
	return oldboys.SearchRequest{Name: title, Category: category, Page: 1}
}

var oldBoysEpisodeTag = regexp.MustCompile(`(?i)\bS([0-9]{1,3})[ ._-]?E([0-9]{1,3})\b`)
var oldBoysSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])S([0-9]{1,2})(?:[.\s_-]|$)`)

func oldBoysBrowseMatches(observation releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	if observation.ParseVersion != "oldboys-v1" || !mediaTitleMatches(observation.Title, media) {
		return false
	}
	if in.Kind == catalog.KindMovie {
		return browseMatches(observation, media, in)
	}
	match := oldBoysEpisodeTag.FindStringSubmatch(observation.Title)
	if len(match) == 3 {
		season, seasonErr := strconv.Atoi(match[1])
		episode, episodeErr := strconv.Atoi(match[2])
		return seasonErr == nil && episodeErr == nil && season == int(in.Season) && episode == int(in.Episode)
	}
	// OldBoys often has a complete season pack instead of a single episode.
	// The player can open the requested episode from the pack just as it does
	// for a Newznab season pack.
	pack := oldBoysSeasonTag.FindStringSubmatch(observation.Title)
	if len(pack) != 2 {
		return false
	}
	season, seasonErr := strconv.Atoi(pack[1])
	return seasonErr == nil && season == int(in.Season)
}

func (s *BrowseService) client(i postgres.Integration, c indexerConfig) (*newznab.Client, error) {
	if err := s.Search.Scheduler.Configure(i.ID.String(), indexers.NewznabBudget(c.MinimumIntervalMS, c.QueryLimit, c.GrabLimit, c.BudgetWindow)); err != nil {
		return nil, err
	}
	secret, err := s.Search.ResolveSecret(i.SecretRef)
	if err != nil {
		return nil, err
	}
	return newznab.New(newznab.Config{IndexerID: i.ID.String(), BaseURL: c.BaseURL, APIKey: secret, AllowHTTP: c.AllowHTTP, Timeout: 20 * time.Second}, s.Search.Scheduler, s.Search.Transport)
}

// Download is called only when the viewer selects a choice. Credentials and
// provider locators stay in this process; the addon receives validated NZB bytes.
func (s *BrowseService) Download(ctx context.Context, token string) ([]byte, string, BrowseInput, error) {
	s.mu.Lock()
	choice, ok := s.choices[token]
	s.mu.Unlock()
	if !ok {
		var err error
		choice, ok, err = s.storedChoice(ctx, token)
		if err != nil {
			return nil, "", BrowseInput{}, err
		}
	}
	if !ok || time.Now().After(choice.expires) {
		return nil, "", BrowseInput{}, ErrBrowseExpired
	}
	// Old persisted choices predate the movie identity/year check. Recheck
	// them before reserving a grab or asking the provider for any bytes.
	if choice.integration.Kind == "oldboys" && choice.input.Kind == catalog.KindMovie {
		media, err := s.browseMedia(ctx, choice.input)
		if err != nil {
			return nil, "", BrowseInput{}, err
		}
		observation := choice.observation
		observation.ParseVersion = "oldboys-v1"
		if !oldBoysBrowseMatches(observation, media, choice.input) {
			return nil, "", BrowseInput{}, ErrBrowseExpired
		}
	}
	guard := func(ctx context.Context) error {
		all, e := s.Search.Store.ListIntegrations(ctx)
		if e != nil {
			return e
		}
		for _, i := range all {
			if i.ID == choice.integration.ID && i.Enabled && i.SecretRef == choice.integration.SecretRef && string(i.Config) == string(choice.integration.Config) {
				if i.Kind == "oldboys" {
					return s.Search.Store.ValidateOldBoysSnapshot(ctx, i, false)
				}
				return nil
			}
		}
		return errors.New("indexer configuration changed; refresh the stream list")
	}
	if e := guard(ctx); e != nil {
		return nil, "", BrowseInput{}, e
	}
	var cfg indexerConfig
	if e := json.Unmarshal(choice.integration.Config, &cfg); e != nil {
		return nil, "", BrowseInput{}, e
	}
	key := fmt.Sprintf("%s|%v|%s|%s", choice.integration.ID, postgres.IntegrationFingerprint(choice.integration), choice.observation.NativeGUID, choice.locator)
	nzb, e := s.NZBCache.Get(ctx, key, func(work context.Context) (newznab.NZBPackage, error) {
		return s.downloadChoice(work, choice, cfg, guard)
	})
	if e != nil {
		return nil, "", BrowseInput{}, e
	}
	// A cache hit never bypasses a disabled/changed provider or a concurrent
	// credential rotation. It simply avoids reserving another real grab.
	if e := guard(ctx); e != nil {
		return nil, "", BrowseInput{}, e
	}
	// Stable across searches and restarts, distinct for different exact payloads.
	title := regexp.MustCompile(`[^a-zA-Z0-9._ -]+`).ReplaceAllString(choice.observation.Title, "_")
	if len(title) > 140 {
		title = title[:140]
	}
	hash := sha256.Sum256(nzb.Body)
	filename := fmt.Sprintf("%s.mm-%x.nzb", title, hash[:12])
	return nzb.Body, filename, choice.input, nil
}

var sportsEpisodeDate = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d{2})[._ -](\d{2})[._ -](\d{2})(?:[^0-9]|$)`)

// sportsEpisodeMatches accepts a date-named wrestling upload of the requested
// broadcast. Groups spell the show differently (WWE.SmackDown, WWE.Friday.
// Night.SmackDown), so the words before the date must start with the title's
// first word and contain all its words in order, with at most two extra.
// ok is false when the name has no single date and normal matching applies.
func sportsEpisodeMatches(o releases.Observation, media catalog.MediaItem, in BrowseInput) (match, ok bool) {
	dates := in.airDates()
	name := sportsTitle(media, in)
	if in.Kind != catalog.KindSeries || len(dates) == 0 || name == "" {
		return false, false
	}
	found := sportsEpisodeDate.FindAllStringSubmatchIndex(o.Title, -1)
	if len(found) != 1 {
		return false, false
	}
	m := found[0]
	date := o.Title[m[2]:m[3]] + "-" + o.Title[m[4]:m[5]] + "-" + o.Title[m[6]:m[7]]
	if date != dates[0] && (len(dates) < 2 || date != dates[1]) {
		return false, true
	}
	if sportsExtra(o.Title[m[1]-1:]) {
		return false, true
	}
	if conflictingIMDb(o, in) {
		return false, true
	}
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(o.Title[:m[2]])))
	title := strings.Fields(strings.ToLower(releases.SearchQueryTitle(name)))
	key := sportsEpisodeKeyWords(strings.Join(title, " "))
	if len(key) == 0 || len(words) == 0 || words[0] != key[0] || words[len(words)-1] != key[len(key)-1] {
		return false, true
	}
	known := map[string]bool{}
	for _, word := range title {
		known[word] = true
	}
	extra := 0
	for _, word := range words {
		if !known[word] {
			extra++
		}
	}
	return extra <= 1, true
}

// sportsTitle is the first name that marks a wrestling or fight-sport title:
// the viewer's name, then the saved ones. A library item can be saved under a
// bare name (TMDB calls WWE Raw "Raw") while the viewer sends IMDb's
// "WWE Monday Night RAW".
func sportsTitle(media catalog.MediaItem, in BrowseInput) string {
	for _, title := range append([]string{in.Title, media.Title}, media.SavedTitles()...) {
		if title = strings.TrimSpace(title); sportsEventTitle.MatchString(title) {
			return title
		}
	}
	return ""
}

// sportsEpisodeKeyWords shortens a weekly show's name to its first and last
// word: TMDB says "WWE Friday Night SmackDown" while most uploads are
// WWE.SmackDown.<date>, and a full-text search needs every word it is given.
func sportsEpisodeKeyWords(title string) []string {
	words := strings.Fields(releases.SearchQueryTitle(title))
	if len(words) > 2 {
		words = []string{words[0], words[len(words)-1]}
	}
	return words
}

func browseMatches(o releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	if card, ok := parseBoxingCard(in); ok {
		return card.matches(o.Title) && !sportsExtra(o.Title)
	}
	if match, ok := sportsEpisodeMatches(o, media, in); ok {
		return match
	}
	if date, ok := in.eventDate(); ok && in.Kind == catalog.KindMovie && sportsDateConflicts(o.Title, date) {
		return false
	}
	if card, ok := parseFightCard(media.Title); ok && in.Kind == catalog.KindMovie {
		// UFC uploads carry the card number or the fighters, rarely the year
		// and never the IMDb title, so the normal title/year check cannot apply.
		return card.matches(o.Title) && !sportsExtra(o.Title) && !conflictingIMDb(o, in)
	}
	verdict := constrainMediaMatch(o, releases.Evaluation{Verdict: releases.VerdictEligible}, media)
	if verdict.Verdict != releases.VerdictEligible {
		return false
	}
	if in.Kind == catalog.KindMovie {
		return !sportsEventTitle.MatchString(strings.TrimSpace(media.Title)) || !sportsExtra(o.Title)
	}
	season, episode, pack := false, false, false
	for _, f := range o.Facts {
		if f.Name == "release_scope" && (f.State == releases.FactObserved || f.State == releases.FactInferred) {
			for _, v := range f.Values {
				if v == "season_pack" {
					pack = true
				}
			}
		}
	}
	for _, f := range o.Facts {
		if f.State != releases.FactObserved && f.State != releases.FactInferred {
			if f.Name == "season_number" || f.Name == "episode_number" || f.Name == "episode" {
				return false
			}
			continue
		}
		switch f.Name {
		case "season_number":
			for _, v := range f.Values {
				if v != strconv.Itoa(int(in.Season)) {
					return false
				}
				season = true
			}
		case "episode_number", "episode":
			for _, v := range f.Values {
				n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(v), "e"))
				if err == nil && n == 0 && pack {
					continue
				}
				if err != nil || n != int(in.Episode) {
					return false
				}
				episode = true
			}
		case "release_scope":
			for _, v := range f.Values {
				if v == "season_pack" {
					pack = true
				}
			}
		}
	}
	return season && (episode || pack)
}
func browseRank(facts []releases.Fact) int {
	rank := 0
	for _, f := range facts {
		if f.State != releases.FactObserved && f.State != releases.FactInferred {
			continue
		}
		for _, v := range f.Values {
			if f.Name == "subtitle_languages" && v == "da" {
				if f.State == releases.FactObserved {
					rank += 100000
				} else {
					rank += 50000
				}
			}
			if f.Name == "resolution" {
				switch v {
				case "2160p":
					rank += 400
				case "1080p":
					rank += 300
				case "720p":
					rank += 200
				}
			}
		}
	}
	return rank
}

func hasProviderSubtitles(o releases.Observation) bool {
	for _, f := range o.Facts {
		if f.Name == "subtitle_languages" && f.State == releases.FactObserved && len(f.Values) > 0 {
			return true
		}
	}
	return false
}
func waitBrowsePacing(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	var retry interface{ RetryAt() time.Time }
	if !errors.As(err, &retry) {
		return false
	}
	delay := time.Until(retry.RetryAt()) + 50*time.Millisecond
	if delay < 0 {
		delay = 0
	}
	if delay > 5*time.Second {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// browseTiming is one provider's share of a stream-list search: from the
// start of the search until its results were in, including any wait for a
// worker, an in-flight slot or a pacing interval.
type browseTiming struct {
	name    string
	state   string
	elapsed time.Duration
}

// logBrowseTimings records how long a fresh (uncached) stream-list search took
// and which providers it waited for, slowest first. It holds indexer names,
// states and durations only.
func logBrowseTimings(in BrowseInput, total time.Duration, timings []browseTiming) {
	sort.Slice(timings, func(a, b int) bool { return timings[a].elapsed > timings[b].elapsed })
	parts := make([]string, 0, len(timings))
	for _, timing := range timings {
		parts = append(parts, fmt.Sprintf("%s=%dms/%s", timing.name, timing.elapsed.Milliseconds(), timing.state))
	}
	slog.Info("stream search", "kind", string(in.Kind), "elapsed_ms", total.Milliseconds(), "providers", strings.Join(parts, ", "))
}

// conflictingIMDb reports an upload the indexer tied to another IMDb title.
func conflictingIMDb(o releases.Observation, in BrowseInput) bool {
	for _, f := range o.Facts {
		if f.Name == "imdb_id" && f.State == releases.FactObserved && in.IMDb != "" {
			for _, v := range f.Values {
				if !providerIdentityEqual("imdb_id", v, in.IMDb) {
					return true
				}
			}
		}
	}
	return false
}

// waitForBrowseProviders returns when every provider answered, at the soft
// deadline when keepWaiting reports false, and at the Danish deadline at the
// latest.
func waitForBrowseProviders(allDone <-chan struct{}, started time.Time, keepWaiting func() bool) {
	soft := time.NewTimer(time.Until(started.Add(browseSoftDeadline)))
	defer soft.Stop()
	select {
	case <-allDone:
		return
	case <-soft.C:
	}
	hard := time.NewTimer(time.Until(started.Add(browseDanishDeadline)))
	defer hard.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for keepWaiting() {
		select {
		case <-allDone:
			return
		case <-hard.C:
			return
		case <-tick.C:
		}
	}
}

// hasDanishCandidate reports a release with Danish subtitles or audio named
// by a provider (observed or inferred from the release name).
func hasDanishCandidate(candidates []browseCandidate) bool {
	for _, candidate := range candidates {
		for _, fact := range candidate.release.Facts {
			if (fact.Name != "subtitle_languages" && fact.Name != "audio_languages") || (fact.State != releases.FactObserved && fact.State != releases.FactInferred) {
				continue
			}
			for _, value := range fact.Values {
				if value == "da" {
					return true
				}
			}
		}
	}
	return false
}

func providerAnswerKey(providerID string, in BrowseInput) string {
	key, _ := json.Marshal(in)
	return providerID + "|" + string(key)
}

func (s *BrowseService) storeProviderAnswer(providerID string, in BrowseInput, provider BrowseProvider, candidates []browseCandidate) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answers == nil {
		s.answers = map[string]providerAnswer{}
	}
	for key, answer := range s.answers {
		if now.After(answer.until) {
			delete(s.answers, key)
		}
	}
	if len(s.answers) >= maxBrowseCache*16 {
		return
	}
	s.answers[providerAnswerKey(providerID, in)] = providerAnswer{provider: provider, candidates: append([]browseCandidate(nil), candidates...), until: now.Add(providerAnswerTTL)}
}

// providerAnswer returns a provider's recent answer for in, with its choices
// moved to the new list's expiry.
func (s *BrowseService) providerAnswer(providerID string, in BrowseInput, expires time.Time) (providerAnswer, bool) {
	s.mu.Lock()
	answer, ok := s.answers[providerAnswerKey(providerID, in)]
	s.mu.Unlock()
	if !ok || time.Now().After(answer.until) {
		return providerAnswer{}, false
	}
	moved := make([]browseCandidate, len(answer.candidates))
	for n, candidate := range answer.candidates {
		candidate.choice.expires = expires
		moved[n] = candidate
	}
	answer.candidates = moved
	return answer, true
}
