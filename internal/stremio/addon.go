package stremio

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const catalogPageSize = 100

var (
	releaseIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
	imdbPattern      = regexp.MustCompile(`^tt[0-9]{1,10}$`)
	episodeToken     = regexp.MustCompile(` \([0-9]{4}\) - S([0-9]{2,3})E([0-9]{2,4})(?:-E([0-9]{2,4}))?(?: - |\.| \[)`)
	finishedStates   = map[string]bool{"plex_confirmed": true, "cancelled": true}
	stateLabels      = map[string]string{"monitored": "Overvåges", "waiting": "Venter på en udgivelse", "searching": "Søger", "candidate_selected": "Udgivelse valgt", "submitting": "Sendes til AltMount", "transport_unknown": "Tjekker AltMount", "queued": "I kø i AltMount", "streaming_ready": "Klar i AltMount", "import_complete": "Importeret", "verifying": "Kontrolleres", "publishing": "Udgives", "plex_scanning": "Venter på Plex", "needs_attention": "Kræver handling", "held": "Afventer", "blocked": "Blokeret", "quarantined": "I karantæne", "plex_confirmed": "Tilgængelig", "cancelled": "Annulleret"}
	requestPageNote  = "Åbn i en browser for at se status eller stille en anmodning"
)

type addon struct {
	usenet   *usenetService
	cfg      config
	mm       *mediaManager
	cinemeta cinemeta
	tmdb     *tmdbResolver
	tvdb     *tvdbClient // optional episode-list enrichment
	share    *plexShare  // nil when no Plex share is configured
	// live holds the settings the owner can change on the website.
	live *liveProfile
	// watchlist holds Min liste per person (nil without PostgreSQL).
	watchlist WatchlistBackend
	// minSide counts the Min side form posts per token (nil: unlimited).
	minSide *minSideLimiter
	// insights reads measured upload statistics when wired by
	// cmd/media-manager; nil keeps exploring unchanged.
	insights           MeasurementInsightsBackend
	reliabilityMu      sync.Mutex
	reliabilityRanks   map[string]int
	reliabilityAt      time.Time
	reliabilityLoaded  bool
	reliabilityLoading bool
	reliabilityWait    chan struct{}
	// catalogSet holds the curated catalog settings; SaveCatalogConfig
	// swaps it when the owner saves new settings, without a restart.
	catalogSet       atomic.Pointer[catalogSet]
	snapshot         atomic.Pointer[catalogSnapshot]
	snapshotReloadMu sync.Mutex
	snapshotStamp    string

	// rowHealth records rows whose last build failed; rowHook lets a test
	// make a named manifest row builder fail.
	rowHealth rowHealth
	rowHook   func(name string)

	filesMu   sync.Mutex
	files     map[string]cachedFile
	kidsMedia map[string]cachedMediaTarget

	streamsMu    sync.Mutex
	streamsCache map[string]streamCacheEntry
	streamLoads  map[string]*streamLoad
	// libraryDanish: per title in kids mode, a library file has Danish speech (premeasure.go).
	libraryDanish map[string]bool

	requestLocks sync.Map // request key -> *sync.Mutex

	metaCache  titleCache
	titleQueue *titleQueue
	episodes   *episodeSchedule // nil without episode rows

	collectionsMu    sync.Mutex
	wrestling        wrestlingCache
	ufc              ufcCache
	boxing           boxingCache
	sportsDB         *sportsDBGate // shared by the UFC and boxing menus
	collectionsCache []byte
	collectionsUntil time.Time
	readyMu          sync.Mutex
	readyCache       map[string]readyCacheEntry
	probes           playbackProbes
	playback         *playbackTracker
	// premeasureGate serializes one premeasure run (nightly or a single retry).
	premeasureGate sync.Mutex
	// clock drives the night scheduler; nil uses the system clock.
	clock scheduleTimerClock
	// lanes reports which background lanes the owner paused; nil means none.
	lanes LanePauseBackend
}

type streamCacheEntry struct {
	streams []map[string]any
	until   time.Time
}

type cachedFile struct {
	file managedFile
	at   time.Time
}

type cachedMediaTarget struct {
	target target
	at     time.Time
}

// target is one Stremio item: a movie, or one episode of a series.
type target struct {
	Kind    string // movie or series
	IMDb    string // IMDb id, or "tmdb:N" for a title TMDB has no IMDb link for
	Season  int
	Episode int
}

func (t target) variant() string {
	if t.Kind == "series" {
		return fmt.Sprintf("season:%02d:episode:%02d", t.Season, t.Episode)
	}
	return ""
}

func (t target) stremioID() string {
	if t.Kind == "series" {
		return fmt.Sprintf("%s:%d:%d", t.IMDb, t.Season, t.Episode)
	}
	return t.IMDb
}

// tmdbID returns the TMDB id of a title that has no IMDb link.
func (t target) tmdbID() (int, bool) {
	if !tmdbKeyPattern.MatchString(t.IMDb) {
		return 0, false
	}
	id, err := strconv.Atoi(strings.TrimPrefix(t.IMDb, tmdbIDPrefix))
	return id, err == nil
}

// parseStreamTarget also accepts the "tmdb:N" form streamID leaves for titles
// without an IMDb link. Request pages keep using parseTarget (IMDb only).
func parseStreamTarget(kind, id string) (target, bool) {
	id = strings.TrimSuffix(id, ".json")
	if ufcIDPattern.MatchString(id) || boxingIDPattern.MatchString(id) || wrestlingIDPattern.MatchString(id) {
		return target{Kind: "movie", IMDb: id}, kind == "movie"
	}
	if !strings.HasPrefix(id, tmdbIDPrefix) {
		return parseTarget(kind, id)
	}
	parts := strings.Split(id, ":")
	key := strings.Join(parts[:min(2, len(parts))], ":")
	if !tmdbKeyPattern.MatchString(key) {
		return target{}, false
	}
	// Reuse the IMDb parser for the season/episode rules with a stand-in id.
	t, ok := parseTarget(kind, strings.Join(append([]string{"tt1"}, parts[2:]...), ":"))
	t.IMDb = key
	return t, ok
}

func parseTarget(kind, id string) (target, bool) {
	id = strings.TrimSuffix(id, ".json")
	switch kind {
	case "movie":
		return target{Kind: kind, IMDb: id}, imdbPattern.MatchString(id)
	case "series":
		parts := strings.Split(id, ":")
		if len(parts) != 3 || !imdbPattern.MatchString(parts[0]) {
			return target{}, false
		}
		season, seasonErr := strconv.Atoi(parts[1])
		episode, episodeErr := strconv.Atoi(parts[2])
		if seasonErr != nil || episodeErr != nil || season < 0 || season > 999 || episode < 1 || episode > 9999 {
			return target{}, false
		}
		return target{Kind: kind, IMDb: parts[0], Season: season, Episode: episode}, true
	}
	return target{}, false
}

func newAddon(cfg config, mm *mediaManager, meta cinemeta) *addon {
	a := &addon{cfg: cfg, mm: mm, cinemeta: meta, tmdb: cfg.tmdbResolver(), tvdb: newTVDBClient(cfg.TVDBBaseURL, cfg.TVDBKey, nil), share: newPlexShare(cfg), minSide: newMinSideLimiter(), files: map[string]cachedFile{}, streamsCache: map[string]streamCacheEntry{}}
	a.live = newLiveProfile()
	a.sportsDB = &sportsDBGate{}
	a.ufc.eventsURL, a.ufc.artworkURL, a.ufc.gate = cfg.UFCEventsURL, cfg.UFCArtworkURL, a.sportsDB
	a.wrestling.wikiURL = cfg.WrestlingWikiURL
	// TheSportsDB's eventsday serves the UFC artwork and the boxing fights.
	a.boxing.url, a.boxing.gate, a.boxing.get, a.boxing.owner = cfg.UFCArtworkURL, a.sportsDB, a.ufc.getJSON, a
	if mm != nil && cfg.UsenetEnabled {
		a.boxing.check = a.boxingStreams
	}
	if cfg.UsenetStateDir != "" {
		a.ufc.path = filepath.Join(cfg.UsenetStateDir, "ufc-artwork.json")
		a.boxing.path = filepath.Join(cfg.UsenetStateDir, "boxing-days.json")
	}
	if cfg.CatalogConfig != "" {
		// Without curated catalog settings the addon shows the library rows;
		// a missing file is normal and not logged.
		if catalogs, err := loadCatalogSet(cfg.CatalogConfig); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logf("catalog config: %v", err)
			}
		} else {
			a.catalogSet.Store(catalogs)
		}
	}
	if cfg.CatalogSnapshot != "" {
		if snapshot, err := loadCatalogSnapshot(cfg.CatalogSnapshot); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logf("catalog snapshot: %v", err)
			}
		} else {
			a.snapshot.Store(snapshot)
			logf("catalog snapshot: %d catalogs from %s", len(snapshot.Catalogs), snapshot.Source)
		}
	}
	if a.cat() != nil {
		for _, def := range a.cat().defs {
			if def.Episodes != "" {
				a.episodes = newEpisodeSchedule(cfg.UsenetStateDir)
				break
			}
		}
	}
	a.usenet = newUsenet(a)
	return a
}

func (a *addon) routeMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{token}/usenet/{release}", a.authorized(a.usenetPlay))
	mux.HandleFunc("HEAD /{token}/usenet/{release}", a.authorized(a.usenetPlay))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /assets/logo.png", a.assetFile("assets/logo.png"))
	mux.HandleFunc("GET /assets/badges/{file}", a.assetFile(""))
	mux.HandleFunc("GET /{token}/manifest.json", a.authorized(cacheResponse(a.manifest, responseCacheManifest)))
	mux.HandleFunc("GET /{token}/configure", a.authorized(a.configure))
	mux.HandleFunc("GET /{token}/sources", a.authorized(a.sources))
	mux.HandleFunc("GET /{token}/catalog/{type}/{rest...}", a.authorized(cacheResponse(a.catalog, responseCacheCatalog)))
	mux.HandleFunc("GET /{token}/collections.json", a.authorized(a.collections))
	mux.HandleFunc("GET /{token}/art/{file}", a.authorized(a.artFile))
	// The same collection as a download named the way NuvioTV's "From File"
	// import expects it (Downloads/nuvio-collections.json).
	mux.HandleFunc("GET /{token}/nuvio-collections.json", a.authorized(a.collectionsFile))
	mux.HandleFunc("GET /{token}/stream/{type}/{id}", a.authorized(a.stream))
	mux.HandleFunc("GET /{token}/meta/{type}/{id}", a.authorized(a.meta))
	mux.HandleFunc("GET /{token}/besked", a.authorized(a.messageVideo))
	mux.HandleFunc("GET /{token}/play/{file}/{name}", a.authorized(a.play))
	mux.HandleFunc("HEAD /{token}/play/{file}/{name}", a.authorized(a.play))
	mux.HandleFunc("GET /{token}/share/{part}/{stamp}/{name}", a.authorized(a.sharePlay))
	mux.HandleFunc("HEAD /{token}/share/{part}/{stamp}/{name}", a.authorized(a.sharePlay))
	if !a.cfg.KidsMode {
		// Kids can't request titles; the request pages don't exist there.
		mux.HandleFunc("GET /{token}/request/{type}/{id}", a.authorized(a.requestPage))
		mux.HandleFunc("POST /{token}/request/{type}/{id}", a.authorized(a.submitRequest))
	}
	return mux
}

// authorized hides every route behind the secret token in the install URL. A
// wrong token looks exactly like an unknown path.
func (a *addon) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(a.cfg.AddonToken)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next(w, r)
	}
}

func (a *addon) baseURL() string { return a.cfg.PublicBaseURL + "/" + a.cfg.AddonToken }

// snapshotCatalogHasTitles reports whether the current snapshot has a title
// this row can serve. A row that ends up with no titles stays out of the
// manifest until a refresh gives it titles again.
func (a *addon) snapshotCatalogHasTitles(id string) bool {
	snapshot := a.currentSnapshot()
	if snapshot == nil || !snapshot.Has(id) {
		return false
	}
	kind := ""
	if def, ok := a.cat().Lookup(id); ok {
		kind = def.Type
	}
	for _, item := range snapshot.Catalogs[id] {
		if item.ID == "" {
			continue
		}
		if kind == "" || item.Type == "" || item.Type == kind {
			return true
		}
	}
	return false
}

// snapshotCatalogServed reports whether the catalog request belongs to a
// snapshot row. A configured row without titles is served as an empty
// snapshot list instead of falling back to the Media Manager library.
func (a *addon) snapshotCatalogServed(id string) bool {
	snapshot := a.currentSnapshot()
	if snapshot == nil {
		return false
	}
	if snapshot.Has(id) {
		return true
	}
	def, ok := a.cat().Lookup(id)
	return ok && !def.Search
}

func (a *addon) manifest(w http.ResponseWriter, r *http.Request) {
	extra := []map[string]any{{"name": "search"}, {"name": "skip"}}
	run := a.newRowRun(r.Context())
	snapshotMode := a.currentSnapshot() != nil && a.cat() != nil
	catalogs, _ := run.build("library", func() ([]map[string]any, error) {
		rows := []map[string]any{}
		if snapshotMode {
			for _, entry := range a.cat().Manifest(a.currentSnapshot().Genres()) {
				id, _ := entry["id"].(string)
				if run.allowed(id, func() bool {
					return a.snapshotCatalogHasTitles(id) || len(a.snapshotSearchRows(id)) > 0 || a.episodeRowServed(id)
				}) {
					rows = append(rows, entry)
				}
			}
		} else if !a.cfg.KidsMode { // kids without a snapshot (yet) list no library rows
			if a.cat() != nil {
				if a.mm == nil {
					return nil, errors.New("Media Manager library is unavailable")
				}
				library, err := a.mm.Library(r.Context())
				if err != nil {
					return nil, err
				}
				counts, genres := catalogCounts(a.cat(), library)
				for _, entry := range a.cat().Manifest(genres) {
					id, _ := entry["id"].(string)
					if run.allowed(id, func() bool { return counts[id] > 0 }) {
						rows = append(rows, entry)
					}
				}
			}
			rows = append(rows,
				map[string]any{"type": "movie", "id": "mm-movies", "name": "Alle film", "extra": extra},
				map[string]any{"type": "series", "id": "mm-series", "name": "Alle serier", "extra": extra},
			)
		}
		return rows, nil
	})
	catalogs = append(run.rows("family-popular", a.familyPopularManifestRows), catalogs...)
	watchlist, _ := run.build("watchlist/mm-min-liste", func() ([]map[string]any, error) {
		return a.watchlistManifestRowsResult(r.Context())
	})
	catalogs = append(watchlist, catalogs...)
	catalogs = append(catalogs, run.rows("ready-for-you", func() []map[string]any { return a.readyForYouManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("continue-watching", func() []map[string]any { return a.continueWatchingManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("episodes", a.episodeManifestRows)...)
	catalogs = append(catalogs, run.rows("live", func() []map[string]any { return a.liveManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("tmdb-search", a.tmdbSearchManifestRows)...)
	catalogs = append(catalogs, run.rows("wrestling", a.wrestlingManifestRows)...)
	catalogs = append(catalogs, run.rows("ufc", a.ufcManifestRows)...)
	catalogs = append(catalogs, run.rows("boxing", a.boxingManifestRows)...)
	maxAge := 60
	if r.Context().Err() != nil {
		// A cancelled request must never be cached as an empty manifest.
		markInternalHeader(w, noStoreHeader)
		maxAge = 0
	} else if run.failed > 0 {
		markInternalHeader(w, degradedHeader)
		maxAge = rowFailureMaxAge
	}
	if catalogs == nil {
		catalogs = []map[string]any{}
	}
	description := "Udvalgte film- og serierækker med streaming af Usenet-udgivelser. Når du vælger en titel, søger Media Manager hos dine indexere."
	name := "Media Manager"
	if a.cfg.KidsMode {
		name = "Media Manager Børn"
		description = "Film og serier for børn. Kun titler i børnekatalogerne kan afspilles."
	}
	if a.currentSnapshot() == nil && !a.cfg.KidsMode {
		description = "Dine biblioteksrækker fra Media Manager/Plex plus streaming af Usenet-udgivelser. Titler, du ikke har endnu, kan anmodes om gennem Media Manager."
		if a.usenet != nil {
			description = "Vælg Usenet-udgivelser med oplysninger om danske undertekster, detaljeret lyd- og billedinfo og streaming gennem AltMount. Inkluderer dit bekræftede bibliotek."
		}
	}
	if a.share != nil && !snapshotMode {
		description += " Udgaver på " + a.share.name + " tilbydes som ekstra streams."
		for _, kind := range []string{"movie", "series"} {
			row, ok := run.buildRow("share-"+kind, func() (map[string]any, error) {
				sections, err := a.share.sectionsFor(r.Context(), kind)
				if err != nil {
					return nil, err
				}
				libraries := []string{}
				for _, section := range sections {
					libraries = append(libraries, section.Title)
				}
				shareExtra := []map[string]any{{"name": "search"}, {"name": "skip"}}
				if len(libraries) > 1 {
					shareExtra = append(shareExtra, map[string]any{"name": "genre", "options": libraries})
				}
				return map[string]any{"type": kind, "id": "share-" + kind, "name": a.share.name, "extra": shareExtra}, nil
			})
			if ok {
				catalogs = append(catalogs, row)
			}
		}
	}
	resources := []any{
		"catalog",
		// tmdb: lets Nuvio offer playback for titles opened from its TMDB
		// rows, search, Trakt and Simkl; the addon maps them to IMDb ids.
		map[string]any{"name": "stream", "types": []string{"movie", "series"}, "idPrefixes": a.idPrefixes()},
	}
	resources = append(resources, map[string]any{"name": "meta", "types": []string{"movie", "series"}, "idPrefixes": a.idPrefixes()})
	// A short cache: Nuvio keeps a manifest in its HTTP cache for as long as
	// allowed, so new rows would stay invisible on the TV for an hour.
	writeJSON(w, http.StatusOK, maxAge, map[string]any{
		"id":            a.manifestID(),
		"version":       addonVersion,
		"name":          name,
		"description":   description,
		"logo":          a.logoURL(),
		"types":         []string{"movie", "series"},
		"idPrefixes":    a.idPrefixes(),
		"resources":     resources,
		"catalogs":      catalogs,
		"behaviorHints": map[string]any{"configurable": true, "configurationRequired": false, "adult": false},
	})
}

func (a *addon) catalogDispatch(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	rest := strings.TrimSuffix(r.PathValue("rest"), ".json")
	catalogID, extraRaw, _ := strings.Cut(rest, "/")
	if a.usenet != nil && ((kind == "movie" && catalogID == "history-movies") || (kind == "series" && catalogID == "history-series")) {
		a.historyCatalog(w, r, kind, extraRaw)
		return
	}
	if a.watchlistCatalog(w, r, kind, catalogID) {
		return
	}
	if a.tmdbSearchCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.boxingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.ufcCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.wrestlingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.episodesCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.familyPopularCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.liveCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.readyForYouCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.continueWatchingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.snapshotCatalogServed(catalogID) {
		mediaType := kind
		if def, ok := a.cat().Lookup(catalogID); ok {
			if !def.servesType(kind) {
				http.NotFound(w, r)
				return
			}
			// A shelf request still lists the titles under their own type.
			mediaType = def.Type
		}
		a.snapshotCatalog(w, r, []string{catalogID}, mediaType, extraRaw, false)
		return
	}
	if rows := a.snapshotSearchRows(catalogID); len(rows) > 0 {
		if def, _ := a.cat().Lookup(catalogID); def.Type != kind {
			http.NotFound(w, r)
			return
		}
		a.snapshotCatalog(w, r, rows, kind, extraRaw, true)
		return
	}
	if a.cfg.KidsMode {
		// Everything below reads the whole Media Manager library or the Plex
		// share, neither of which is filtered for kids.
		http.NotFound(w, r)
		return
	}
	if def, ok := a.cat().Lookup(catalogID); ok {
		if !def.servesType(kind) {
			http.NotFound(w, r)
			return
		}
		a.curatedCatalog(w, r, def, extraRaw)
		return
	}
	if a.share != nil && (kind == "movie" || kind == "series") && catalogID == "share-"+kind {
		a.shareCatalog(w, r, kind, extraRaw)
		return
	}
	if (kind != "movie" || catalogID != "mm-movies") && (kind != "series" || catalogID != "mm-series") {
		http.NotFound(w, r)
		return
	}
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	library, err := a.mm.Library(r.Context())
	if err != nil {
		a.catalogRowFailure(w, r, catalogID, err)
		return
	}
	items := make([]mediaItem, 0, len(library.items))
	for _, item := range library.items {
		if item.Kind == kind && item.identity("imdb") != "" && (search == "" || strings.Contains(strings.ToLower(item.Title), search)) {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	metas := []map[string]any{}
	for index := max(skip, 0); index < len(items) && len(metas) < catalogPageSize; index++ {
		metas = append(metas, metaPreview(items[index]))
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

func (a *addon) stream(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSuffix(r.PathValue("id"), ".json")
	id, err := a.tmdb.streamID(r.Context(), r.PathValue("type"), rawID)
	if err != nil {
		logf("stream %s: %v", r.PathValue("id"), err)
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{}})
		return
	}
	t, ok := parseStreamTarget(r.PathValue("type"), id)
	if !ok || !a.kidsAllowed(t) {
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{}})
		return
	}
	if card, blocked := a.streamLimitCard(r, t); blocked {
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{card}})
		return
	}
	streams, err := a.streamsFor(r.Context(), t)
	if err != nil {
		logf("stream %s: %v", t.stremioID(), err)
		streams = []map[string]any{}
	}
	a.noteKidsList(r.Context(), t, streams, err)
	// The publisher's source is independent of library and indexer availability.
	// Clip the slice before appending so concurrent callers sharing the cached
	// backing array never race.
	if official := officialStreams(t, strings.HasPrefix(strings.ToLower(rawID), tmdbIDPrefix)); len(official) > 0 {
		streams = append(streams[:len(streams):len(streams)], official...)
	}
	writeJSON(w, http.StatusOK, 0, map[string]any{"streams": streams})
}

// kidsAllowed reports whether t may be played. Outside kids mode everything
// may; in kids mode only titles in the kids catalog snapshot, which the
// snapshot generator built from age ratings. A title reached some other way,
// such as Nuvio's TMDB recommendations, gets no streams.
func (a *addon) kidsAllowed(t target) bool {
	if !a.cfg.KidsMode {
		return true
	}
	item, ok := a.currentSnapshot().Lookup(t.IMDb)
	return ok && (item.Type == "" || item.Type == t.Kind)
}

// listIncomplete reports whether t's last stream list left a provider loading.
func (a *addon) listIncomplete(t target) bool {
	return a.usenet.wasIncomplete(t.Kind + ":" + t.stremioID())
}
