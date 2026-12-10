package stremio

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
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
	stateLabels      = map[string]string{"monitored": "Monitored", "waiting": "Waiting for a release", "searching": "Searching", "candidate_selected": "Release selected", "submitting": "Sending to AltMount", "transport_unknown": "Checking AltMount", "queued": "Queued in AltMount", "streaming_ready": "Ready in AltMount", "import_complete": "Imported", "verifying": "Verifying", "publishing": "Publishing", "plex_scanning": "Waiting for Plex", "needs_attention": "Needs attention", "held": "On hold", "blocked": "Blocked", "quarantined": "Quarantined", "plex_confirmed": "Available", "cancelled": "Cancelled"}
	requestPageNote  = "Open in a browser to see the status or request it"
)

type addon struct {
	usenet           *usenetService
	cfg              config
	mm               *mediaManager
	cinemeta         cinemeta
	tmdb             *tmdbResolver
	tvdb             *tvdbClient // optional episode-list enrichment
	share            *plexShare  // nil when no Plex share is configured
	catalogs         *catalogSet
	snapshot         atomic.Pointer[catalogSnapshot]
	snapshotReloadMu sync.Mutex
	snapshotStamp    string

	filesMu   sync.Mutex
	files     map[string]cachedFile
	kidsMedia map[string]cachedMediaTarget

	streamsMu    sync.Mutex
	streamsCache map[string]streamCacheEntry
	streamLocks  sync.Map
	// libraryDanish: per title, a library file has Danish speech (premeasure.go).
	libraryDanish sync.Map

	requestLocks sync.Map // request key -> *sync.Mutex

	metaCache seriesMetaCache
	episodes  *episodeSchedule // nil without episode rows

	collectionsMu    sync.Mutex
	wrestling        wrestlingCache
	ufc              ufcCache
	boxing           boxingCache
	sportsDB         *sportsDBGate // shared by the UFC and boxing menus
	collectionsCache []byte
	collectionsUntil time.Time
	probes           playbackProbes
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
	a := &addon{cfg: cfg, mm: mm, cinemeta: meta, tmdb: newTMDBResolver(cfg.TMDBBaseURL, cfg.TMDBToken), tvdb: newTVDBClient(cfg.TVDBBaseURL, cfg.TVDBKey, nil), share: newPlexShare(cfg), files: map[string]cachedFile{}, streamsCache: map[string]streamCacheEntry{}}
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
			a.catalogs = catalogs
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
	if a.catalogs != nil {
		for _, def := range a.catalogs.defs {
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
	mux.HandleFunc("GET /{token}/manifest.json", a.authorized(a.manifest))
	mux.HandleFunc("GET /{token}/configure", a.authorized(a.configure))
	mux.HandleFunc("GET /{token}/sources", a.authorized(a.sources))
	mux.HandleFunc("GET /{token}/catalog/{type}/{rest...}", a.authorized(a.catalog))
	mux.HandleFunc("GET /{token}/collections.json", a.authorized(a.collections))
	mux.HandleFunc("GET /{token}/art/{file}", a.authorized(a.artFile))
	// The same collection as a download named the way NuvioTV's "From File"
	// import expects it (Downloads/nuvio-collections.json).
	mux.HandleFunc("GET /{token}/nuvio-collections.json", a.authorized(a.collectionsFile))
	mux.HandleFunc("GET /{token}/stream/{type}/{id}", a.authorized(a.stream))
	mux.HandleFunc("GET /{token}/meta/{type}/{id}", a.authorized(a.meta))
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

func (a *addon) manifest(w http.ResponseWriter, r *http.Request) {
	extra := []map[string]any{{"name": "search"}, {"name": "skip"}}
	catalogs := []map[string]any{}
	snapshotMode := a.currentSnapshot() != nil && a.catalogs != nil
	if snapshotMode {
		for _, entry := range a.catalogs.Manifest(a.currentSnapshot().Genres()) {
			id, _ := entry["id"].(string)
			if a.currentSnapshot().Has(id) || len(a.snapshotSearchRows(id)) > 0 || a.episodeRowServed(id) {
				catalogs = append(catalogs, entry)
			}
		}
	} else if !a.cfg.KidsMode {
		// A kids profile shows no library rows: until its snapshot is built
		// it has no catalogs of its own.
		if a.catalogs != nil {
			counts, genres := map[string]int{}, map[string][]string{}
			loaded := false
			if library, err := a.mm.Library(r.Context()); err == nil {
				counts, genres = catalogCounts(a.catalogs, library)
				loaded = true
			} else {
				logf("manifest: catalog counts: %v", err)
			}
			for _, entry := range a.catalogs.Manifest(genres) {
				id, _ := entry["id"].(string)
				if !loaded || counts[id] > 0 {
					catalogs = append(catalogs, entry)
				}
			}
		}
		catalogs = append(catalogs,
			map[string]any{"type": "movie", "id": "mm-movies", "name": "Alle film", "extra": extra},
			map[string]any{"type": "series", "id": "mm-series", "name": "Alle serier", "extra": extra},
		)
	}
	catalogs = append(catalogs, a.episodeManifestRows()...)
	catalogs = append(catalogs, a.historyManifestRows(extra)...)
	catalogs = append(catalogs, a.tmdbSearchManifestRows()...)
	catalogs = append(catalogs, a.wrestlingManifestRows()...)
	catalogs = append(catalogs, a.ufcManifestRows()...)
	catalogs = append(catalogs, a.boxingManifestRows()...)
	description := "Curated movie and series catalogs with Usenet release streaming. Selecting a title searches your indexers through Media Manager."
	name := "Media Manager"
	if a.cfg.KidsMode {
		name = "Media Manager Børn"
		description = "Film og serier for børn. Kun titler i børnekatalogerne kan afspilles."
	}
	if a.currentSnapshot() == nil && !a.cfg.KidsMode {
		description = "Curated library rows for your Media Manager/Plex library, plus Usenet release streaming. Titles you don't have yet can be requested through Media Manager."
		if a.usenet != nil {
			description = "Choose Usenet releases with Danish subtitle information, detailed audio/video metadata and AltMount streaming. Includes your verified library."
		}
	}
	if a.share != nil && !snapshotMode {
		description += " Copies on " + a.share.name + " are offered as extra streams."
		for _, kind := range []string{"movie", "series"} {
			libraries := []string{}
			if sections, err := a.share.sectionsFor(r.Context(), kind); err == nil {
				for _, section := range sections {
					libraries = append(libraries, section.Title)
				}
			} else {
				logf("manifest: %v", err)
			}
			shareExtra := []map[string]any{{"name": "search"}, {"name": "skip"}}
			if len(libraries) > 1 {
				shareExtra = append(shareExtra, map[string]any{"name": "genre", "options": libraries})
			}
			catalogs = append(catalogs, map[string]any{"type": kind, "id": "share-" + kind, "name": a.share.name, "extra": shareExtra})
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
	writeJSON(w, http.StatusOK, 60, map[string]any{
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

func (a *addon) catalog(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	rest := strings.TrimSuffix(r.PathValue("rest"), ".json")
	catalogID, extraRaw, _ := strings.Cut(rest, "/")
	if a.usenet != nil && ((kind == "movie" && catalogID == "history-movies") || (kind == "series" && catalogID == "history-series")) {
		a.historyCatalog(w, r, kind, extraRaw)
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
	if a.currentSnapshot() != nil && a.currentSnapshot().Has(catalogID) {
		mediaType := kind
		if def, ok := a.catalogs.Lookup(catalogID); ok {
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
		if def, _ := a.catalogs.Lookup(catalogID); def.Type != kind {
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
	if def, ok := a.catalogs.Lookup(catalogID); ok {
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
		logf("catalog: %v", err)
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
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

func metaPreview(item mediaItem) map[string]any {
	imdb := item.identity("imdb")
	meta := map[string]any{"id": imdb, "type": item.Kind, "name": item.Title, "poster": "https://images.metahub.space/poster/medium/" + imdb + "/img"}
	if item.Year > 0 {
		meta["releaseInfo"] = strconv.Itoa(item.Year)
	}
	if item.Metadata != nil {
		if item.Metadata.PosterURL != "" {
			meta["poster"] = item.Metadata.PosterURL
		}
		if item.Metadata.Overview != "" {
			meta["description"] = item.Metadata.Overview
		}
		if len(item.Metadata.Genres) > 0 {
			meta["genres"] = item.Metadata.Genres
		}
		if rating, _, ok := bestRating(item.Metadata); ok {
			meta["imdbRating"] = fmt.Sprintf("%.1f", rating)
		}
		if runtime := metaRuntime(item.Metadata.RuntimeMinutes); runtime != "" {
			meta["runtime"] = runtime
		}
	}
	return meta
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

func (a *addon) streamsFor(ctx context.Context, t target) ([]map[string]any, error) {
	key := t.Kind + ":" + t.stremioID()
	// Lists differ by the viewer's Dolby Vision choice (viewer_dolby_vision.go).
	cacheKey := key + dolbyVisionCacheSuffix(ctx)
	a.streamsMu.Lock()
	cached, ok := a.streamsCache[cacheKey]
	a.streamsMu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.streams, nil
	}
	lock, _ := a.streamLocks.LoadOrStore(cacheKey, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	// A concurrent request for the same title may have filled the cache while
	// this one waited for the lock.
	a.streamsMu.Lock()
	cached, ok = a.streamsCache[cacheKey]
	a.streamsMu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.streams, nil
	}
	streams, err := a.loadStreams(ctx, t)
	streams = a.withoutDolbyVisionOnly(ctx, streams)
	if ctx.Err() != nil {
		// Never poison the cache with a truncated or empty list when the
		// viewer disconnected mid-search.
		return streams, ctx.Err()
	}
	a.orderProfileStreams(streams)
	if err != nil {
		return streams, err
	}
	ttl := 5 * time.Minute
	if len(streams) == 0 || a.usenet.wasIncomplete(key) {
		// A provider such as OldBoys was still loading: reopening the title
		// soon should show its releases instead of this list for 5 minutes.
		ttl = 30 * time.Second
	}
	a.streamsMu.Lock()
	if len(a.streamsCache) >= 512 {
		a.streamsCache = map[string]streamCacheEntry{}
	}
	a.streamsCache[cacheKey] = streamCacheEntry{streams: streams, until: time.Now().Add(ttl)}
	a.streamsMu.Unlock()
	// An incomplete list may still be missing the Danish releases of a slow
	// provider; preparing its top card could be the wrong file.
	if a.usenet != nil && ctx.Value(noListPrewarm{}) == nil && !a.usenet.wasIncomplete(key) {
		claimed := a.usenet.prewarmList(t, streams)
		a.usenet.measureList(t, streams, claimed)
	}
	return streams, nil
}

func (a *addon) invalidateStreams() {
	a.streamsMu.Lock()
	a.streamsCache = map[string]streamCacheEntry{}
	a.streamsMu.Unlock()
}

func (a *addon) loadStreams(ctx context.Context, t target) ([]map[string]any, error) {
	// Search alongside local lookups even when a file is already ready. Ready
	// files lead the combined list without hiding alternative releases.
	usenet := make(chan []map[string]any, 1)
	go func() {
		if a.usenet == nil {
			usenet <- nil
			return
		}
		choices, e := a.usenet.search(ctx, t)
		if e != nil {
			logf("Usenet search unavailable for %s", t.stremioID())
		}
		usenet <- choices
	}()
	if _, tmdbOnly := t.tmdbID(); tmdbOnly || ufcIDPattern.MatchString(t.IMDb) || boxingIDPattern.MatchString(t.IMDb) || wrestlingIDPattern.MatchString(t.IMDb) {
		// Media Manager's library, the Plex share and request pages are all
		// keyed by IMDb id; only the Usenet search can find this title.
		choices := <-usenet
		if choices == nil {
			choices = []map[string]any{}
		}
		return choices, nil
	}
	shared := make(chan []map[string]any, 1)
	go func() {
		if a.currentSnapshot() != nil {
			// Curated catalogs intentionally do not depend on Plex. Playback
			// uses Media Manager's prepared files and the Usenet indexers.
			shared <- nil
			return
		}
		shared <- a.shareStreamsFor(ctx, t)
	}()
	streams := []map[string]any{}
	status, err := a.status(ctx, t)
	// Saved packs after the search, which may just have measured one.
	found, savedPacks := <-usenet, []map[string]any(nil)
	if a.usenet != nil {
		if saved, ok := a.usenet.savedPackStreams(t); ok {
			savedPacks = saved
			streams = append(streams, saved...)
		}
	}
	extra := append(<-shared, dedupeSavedStreams(savedPacks, found)...)
	if err != nil {
		streams = append(streams, extra...)
		if len(streams) > 0 {
			logf("stream %s: Media Manager: %v", t.stremioID(), err)
			return streams, nil
		}
		return nil, err
	}
	for _, file := range status.Files {
		streams = append(streams, a.fileStream(file))
	}
	a.libraryDanish.Store(t.Kind+":"+t.stremioID(), filesHaveDanishSpeech(status.Files))
	if len(streams) > 0 {
		return append(streams, extra...), nil
	}
	streams = append(streams, extra...)
	if a.usenet != nil && (len(streams) > 0 || a.cfg.ReadyFirst) || a.cfg.KidsMode {
		return streams, nil
	}
	pageURL := a.baseURL() + "/request/" + t.Kind + "/" + url.PathEscape(t.stremioID())
	title := "➕ Request " + status.Subject + " in Media Manager"
	if status.Summary != "" {
		title = "⏳ " + status.Summary
	}
	return append(streams, map[string]any{"name": "Media Manager", "title": title + "\n" + requestPageNote, "externalUrl": pageURL}), nil
}

func streamReleaseKey(stream map[string]any) string {
	hints, _ := stream["behaviorHints"].(map[string]any)
	filename, _ := hints["filename"].(string)
	if filename == "" {
		return ""
	}
	return normalizeReleaseTitle(strings.TrimSuffix(filename, path.Ext(filename)))
}

func dedupeSavedStreams(saved, incoming []map[string]any) []map[string]any {
	if len(saved) == 0 || len(incoming) == 0 {
		return incoming
	}
	seen := make(map[string]bool, len(saved))
	for _, stream := range saved {
		if key := streamReleaseKey(stream); key != "" {
			seen[key] = true
		}
	}
	if len(seen) == 0 {
		return incoming
	}
	out := make([]map[string]any, 0, len(incoming))
	for _, stream := range incoming {
		if key := streamReleaseKey(stream); key != "" && seen[key] {
			continue
		}
		out = append(out, stream)
	}
	return out
}

// shareStreamsFor looks the target up on the shared Plex server. Failures are
// logged and never hide Media Manager's own streams.
func (a *addon) shareStreamsFor(ctx context.Context, t target) []map[string]any {
	if a.share == nil || a.share.coolingDown() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	copies, err := a.share.Find(ctx, t.Kind, t.IMDb, func() (cinemetaMeta, error) { return a.cinemeta.Meta(ctx, t.Kind, t.IMDb) })
	if err != nil {
		logf("share %s: %v", t.stremioID(), err)
		return nil
	}
	return a.shareStreams(a.share.Playable(ctx, t, copies))
}

func (a *addon) shareCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	var metas []map[string]any
	var err error
	if search := strings.TrimSpace(extra.Get("search")); search != "" {
		if skip == 0 {
			metas, err = a.share.Search(r.Context(), kind, search)
		}
	} else {
		metas, err = a.share.Catalog(r.Context(), kind, extra.Get("genre"), skip)
	}
	if err != nil {
		logf("share catalog: %v", err)
	}
	if metas == nil {
		metas = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, 300, map[string]any{"metas": metas})
}

func (a *addon) fileStream(file managedFile) map[string]any {
	name := path.Base(file.DestinationRelative)
	if name == "." || name == "/" {
		name = path.Base(file.SourceRelative)
	}
	var facts qualityFacts
	if file.QualityEvidence != nil {
		facts = file.QualityEvidence.Facts
	}
	// Media Manager measured the file: describe it like an indexer release
	// whose facts were reported.
	release := usenetRelease{Title: strings.TrimSuffix(name, path.Ext(name))}
	for _, fact := range []releaseFact{
		{Name: "resolution", Values: nonEmpty(facts.Resolution)},
		{Name: "video_codec", Values: nonEmpty(facts.VideoCodec)},
		{Name: "audio_codec", Values: facts.AudioCodecs},
		{Name: "audio_languages", Values: facts.AudioLanguages},
		{Name: "subtitle_languages", Values: facts.SubtitleLanguages},
	} {
		if len(fact.Values) > 0 {
			fact.State = "observed"
			release.Facts = append(release.Facts, fact)
		}
	}
	card := streamCard{release: release, role: cardReady, ready: true, kids: a.cfg.KidsMode, size: file.SourceSizeBytes, place: "I dit bibliotek"}
	hints := map[string]any{"filename": name, "notWebReady": !webReady(name, facts)}
	if group := releaseBingeGroup(release); group != "" {
		hints["bingeGroup"] = group
	}
	if file.SourceSizeBytes > 0 {
		hints["videoSize"] = file.SourceSizeBytes
	}
	return map[string]any{
		"name":          card.name(),
		"title":         card.text(),
		"url":           a.baseURL() + "/play/" + url.PathEscape(file.ID) + "/" + url.PathEscape(name),
		"behaviorHints": hints,
	}
}

func nonEmpty(value string) []string {
	if value = strings.TrimSpace(value); value != "" {
		return []string{value}
	}
	return nil
}

// webReady reports whether a browser can play the file directly; everything
// else is routed through Stremio's own streaming server.
func webReady(name string, facts qualityFacts) bool {
	if !strings.HasSuffix(strings.ToLower(name), ".mp4") || facts.VideoCodec != "h264" {
		return false
	}
	for _, codec := range facts.AudioCodecs {
		if codec != "aac" && codec != "mp3" {
			return false
		}
	}
	return true
}

// itemStatus is what Media Manager knows about one Stremio target.
type itemStatus struct {
	Subject  string // "this movie" / "season 2"
	Existing *mediaItem
	Files    []managedFile
	Summary  string // human status when Media Manager already handles it
	Action   string // what a request would do: create_media, add_season, new_movie_workflow, or ""
}

func (a *addon) status(ctx context.Context, t target) (itemStatus, error) {
	status := itemStatus{Subject: "this movie"}
	if t.Kind == "series" {
		status.Subject = fmt.Sprintf("season %d", t.Season)
	}
	var item mediaItem
	var found bool
	var err error
	if a.cfg.ReadyFirst {
		item, found, err = a.mm.Lookup(ctx, t.Kind, t.IMDb)
	} else {
		var library *libraryIndex
		library, err = a.mm.Library(ctx)
		if err == nil {
			item, found = library.byIMDb[t.IMDb]
		}
	}
	if err != nil {
		return status, err
	}
	if !found || item.Kind != t.Kind {
		status.Action = "create_media"
		return status, nil
	}
	status.Existing = &item
	detail, err := a.mm.Detail(ctx, item.ID)
	if isNotFound(err) {
		a.mm.InvalidateLibrary()
		status.Existing, status.Action = nil, "create_media"
		return status, nil
	}
	if err != nil {
		return status, err
	}
	for _, file := range detail.Files {
		if file.State == "current" && file.Origin == "altmount" && (t.Kind == "movie" || coversEpisode(file, t)) {
			status.Files = append(status.Files, file)
		}
	}
	if t.Kind == "movie" {
		for _, wf := range detail.Workflows {
			if wf.TerminalAt == nil && !finishedStates[wf.State] {
				status.Summary = describe(wf.State, wf.AttentionDetail)
				return status, nil
			}
		}
		if len(status.Files) == 0 {
			status.Action = "new_movie_workflow"
		}
		return status, nil
	}
	for _, wf := range detail.Workflows {
		if wf.Variant == t.variant() && wf.TerminalAt == nil && !finishedStates[wf.State] {
			status.Summary = fmt.Sprintf("Episode %d: %s", t.Episode, describe(wf.State, wf.AttentionDetail))
			return status, nil
		}
	}
	for _, season := range detail.Seasons {
		if season.Number == t.Season {
			state := season.WorkflowState
			if state == "" {
				state = season.State
			}
			status.Summary = fmt.Sprintf("Season %d: %s", t.Season, describe(state, season.WaitingReason))
			if state == "plex_confirmed" {
				status.Summary = fmt.Sprintf("Season %d is in Media Manager, but it has no file for episode %d", t.Season, t.Episode)
			}
			return status, nil
		}
	}
	status.Action = "add_season"
	return status, nil
}

// coversEpisode matches a file to one episode. Single-episode workflows carry
// the episode in their variant. Season-pack files carry only "season:NN", so
// the episode comes from the name Media Manager gave the published file,
// which it renders from its exact episode mapping ("Show (2026) - S01E03 ..."
// or "S01E01-E02" for a multi-episode file).
func coversEpisode(file managedFile, t target) bool {
	if file.Variant == t.variant() {
		return true
	}
	if file.Variant != fmt.Sprintf("season:%02d", t.Season) {
		return false
	}
	match := episodeToken.FindStringSubmatch(path.Base(file.DestinationRelative))
	if match == nil {
		return false
	}
	season, _ := strconv.Atoi(match[1])
	first, _ := strconv.Atoi(match[2])
	last := first
	if match[3] != "" {
		last, _ = strconv.Atoi(match[3])
	}
	return season == t.Season && first <= t.Episode && t.Episode <= last
}

func describe(state, detail string) string {
	label := stateLabels[state]
	if label == "" {
		label = strings.ReplaceAll(state, "_", " ")
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		return label + " — " + detail
	}
	return label
}

func humanSize(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value, unit := float64(bytes), 0
	for value >= 1024 && unit < len(units)-1 {
		value, unit = value/1024, unit+1
	}
	return strconv.FormatFloat(value, 'f', 1, 64) + " " + units[unit]
}

func writeJSON(w http.ResponseWriter, status, maxAge int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if maxAge > 0 {
		w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(maxAge))
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// snapshotCatalog serves a prebuilt catalog. Search and skip use the standard
// Stremio catalog extras, so Nuvio can paginate and search without provider
// calls.
// snapshotSearchRows returns the snapshot rows a library search catalog
// covers, or nil when id is not a library search catalog.
func (a *addon) snapshotSearchRows(id string) []string {
	if a.currentSnapshot() == nil {
		return nil
	}
	def, ok := a.catalogs.Lookup(id)
	if !ok || !def.Search {
		return nil
	}
	for _, library := range a.catalogs.Libraries() {
		if library.ID != def.Library {
			continue
		}
		rows := []string{}
		for _, row := range library.Rows {
			if a.currentSnapshot().Has(row) {
				rows = append(rows, row)
			}
		}
		return rows
	}
	return nil
}

func (a *addon) snapshotCatalog(w http.ResponseWriter, r *http.Request, catalogIDs []string, kind, extraRaw string, searchOnly bool) {
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	genre := strings.TrimSpace(extra.Get("genre"))
	items := []catalogSnapshotItem{}
	seen := map[string]bool{}
	for _, catalogID := range catalogIDs {
		if searchOnly && search == "" {
			break
		}
		for _, item := range a.currentSnapshot().Catalogs[catalogID] {
			if item.Type != "" && item.Type != kind || seen[item.ID] {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(item.Name), search) {
				continue
			}
			if genre != "" && !hasGenre(item.Genres, genre) {
				continue
			}
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	metas := make([]map[string]any, 0, catalogPageSize)
	for index := max(skip, 0); index < len(items) && len(metas) < catalogPageSize; index++ {
		item := items[index]
		poster := item.Poster
		if poster == "" {
			poster = "https://images.metahub.space/poster/medium/" + item.ID + "/img"
		}
		meta := map[string]any{
			"id":     item.ID,
			"type":   kind,
			"name":   item.Name,
			"poster": poster,
		}
		if item.ReleaseInfo != "" {
			meta["releaseInfo"] = item.ReleaseInfo
		}
		if item.IMDbRating != nil {
			meta["imdbRating"] = fmt.Sprintf("%.1f", *item.IMDbRating)
		}
		if len(item.Genres) > 0 {
			meta["genres"] = item.Genres
		}
		if item.Description != "" {
			meta["description"] = item.Description
		}
		metas = append(metas, meta)
	}
	writeJSON(w, http.StatusOK, 300, map[string]any{"metas": metas})
}

// snapshotMeta returns the title/year used to search indexers without another
// Cinemeta lookup. Catalog titles already carry this metadata.
func (a *addon) snapshotMeta(kind, imdb string) (string, int, bool) {
	item, ok := a.currentSnapshot().Lookup(imdb)
	if !ok || item.Name == "" || (item.Type != "" && item.Type != kind) {
		return "", 0, false
	}
	year, _ := strconv.Atoi(item.ReleaseInfo)
	if year < 1880 {
		return "", 0, false
	}
	return item.Name, year, true
}
