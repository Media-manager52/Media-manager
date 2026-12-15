package acquisition

// Interactive browsing shares the production Newznab adapter and durable budget
// scheduler, but never creates an acquisition workflow or selects a release.
import (
	"context"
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
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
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
	// A background NFO request may wait for the provider's pacing; it never
	// delays a stream list. At most a few run at once.
	backgroundNFOTimeout = 30 * time.Second
	maxBackgroundNFO     = 4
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
	// Background marks pre-measuring searches so live viewer searches always
	// keep dedicated concurrency slots ahead of background work.
	Background bool `json:"background,omitempty"`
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
	// OldBoys rows are shared by query, before per-episode filtering.
	oldBoysCache  map[string]oldBoysBrowseCache
	seasonCache   map[string]seasonBrowseCache
	detailCache   map[string]detailBrowseCache
	nfoFlights    map[string]bool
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
	in.Background = false
	allowances, err := s.Search.Store.StreamingGrabAllowances(ctx, time.Now().UTC())
	if err != nil {
		return BrowseResult{}, err
	}
	s.mu.Lock()
	cached, ok := s.cache[in]
	s.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return s.withMeasurements(ctx, filterBrowseGrabBudgets(cached.result, allowances, s.grabFree)), nil
	}
	key, _ := json.Marshal(in)
	result := s.flights.DoChan(string(key), func() (any, error) {
		// A single disconnected viewer must not cancel a shared bounded search.
		work, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		return s.search(work, in, allowances, background)
	})
	select {
	case <-ctx.Done():
		return BrowseResult{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return BrowseResult{}, r.Err
		}
		return s.withMeasurements(ctx, filterBrowseGrabBudgets(r.Val.(BrowseResult), allowances, s.grabFree)), nil
	}
}
func (s *BrowseService) search(ctx context.Context, in BrowseInput, allowances map[string]postgres.IndexerAllowance, background bool) (BrowseResult, error) {
	releaseSlot, err := s.acquireSearchSlot(ctx, background)
	if err != nil {
		return BrowseResult{}, err
	}
	defer releaseSlot()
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
	lateComplete := false
	finish := func(i postgres.Integration, provider BrowseProvider, local []browseCandidate, elapsed time.Duration, fresh bool) {
		if fresh && provider.State == "complete" {
			s.storeProviderAnswer(i, in, provider, local)
		}
		mu.Lock()
		delete(pending, i.Name)
		if closed {
			late := provider.State == "complete" && len(local) > 0
			if late {
				lateComplete = true
			}
			mu.Unlock()
			if late {
				s.dropBrowseLists(in)
			}
			return
		}
		defer mu.Unlock()
		result.Providers = append(result.Providers, provider)
		timings = append(timings, browseTiming{name: i.Name, state: provider.State, elapsed: elapsed})
		candidates = append(candidates, s.withoutGrabs(local, allowances)...)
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
		// OldBoys serves films and TV series only, never sports events.
		if integration.Kind == "oldboys" && oldBoysSportsEvent(in, media) {
			continue
		}
		// An indexer whose grabs are used up is still asked (its queries
		// are a separate budget): uploads whose NZB is cached play without
		// a grab and stay listed; filterBrowseGrabBudgets leaves out the rest.
		if answer, ok := s.providerAnswer(integration, in, result.ExpiresAt); ok {
			finish(integration, answer.provider, answer.candidates, 0, false)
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
				finish(i, BrowseProvider{Name: i.Name, State: "unavailable"}, nil, time.Since(providerStarted), true)
				return
			}
			provider := BrowseProvider{Name: i.Name, State: "unavailable"}
			var observations []releases.Observation
			var client *newznab.Client
			var e error
			oldBoysPartial := false
			if i.Kind == "oldboys" {
				if budgetErr := s.Search.Scheduler.Configure(i.ID.String(), indexers.IndexerBudget(i.Kind, c.MinimumIntervalMS, c.QueryLimit, c.GrabLimit, c.BudgetWindow)); budgetErr != nil {
					e = budgetErr
				} else {
					native, clientErr := newOldBoysClient(ctx, s.Search.Store, s.Search.Scheduler, s.Search.OldBoysCredentials, i, s.Search.Transport)
					if clientErr != nil {
						e = clientErr
					} else if in.Kind == catalog.KindSeries {
						numbering := s.browseNumbering(ctx, media, in)
						observations, e = s.oldBoysSeries(ctx, native, i, media, in, numbering)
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
			if e == nil && client != nil && !s.EnrichDetails && client.FetchesNFOInBackground() {
				// Without detail enrichment, a provider whose NFO lists the
				// languages its search answer omits gets that NFO fetched
				// after this answer, so its releases are never late; later
				// opens read the cached facts.
				for n, observation := range observations {
					if releases.FullDiscRelease(observation.Title) || !browseMatches(releases.InferTitleFacts(observation, time.Now().UTC()), media, in) {
						continue
					}
					observations[n] = s.backgroundNFO(client, i.ID.String(), observation)
					break
				}
			}
			if e == nil && client != nil && s.EnrichDetails {
				enrichCtx, cancel := context.WithTimeout(ctx, browseEnrichmentTimeout)
				defer cancel()
				for n, observation := range observations {
					if releases.FullDiscRelease(observation.Title) || !browseMatches(releases.InferTitleFacts(observation, time.Now().UTC()), media, in) {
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
				if releases.FullDiscRelease(o.Title) {
					continue
				}
				o = releases.InferTitleFacts(o, time.Now().UTC())
				if i.Kind == "oldboys" {
					// oldBoysSeries has already checked each episode against the frozen mapping.
					if in.Kind == catalog.KindMovie && !oldBoysBrowseMatches(o, media, in) {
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
			if in.Kind == catalog.KindSeries && i.Kind == "newznab" && len(local) == 0 {
				slog.Debug("series search without eligible releases", "provider", i.Name, "season", in.Season, "episode", in.Episode, "returned", len(observations), "state", provider.State)
			}
			finish(i, provider, local, time.Since(providerStarted), true)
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
			if kind == "oldboys" && time.Since(started) < oldBoysBrowseFirstPageWait {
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
	mu.Lock()
	outdated := lateComplete
	mu.Unlock()
	if !outdated {
		// A provider that answered after the deadline (while the choices were
		// saved) already made this list incomplete; do not keep it.
		s.cache[in] = browseCache{result: result, until: now.Add(ttl)}
	}
	return result, nil
}
