package stremio

import (
	"crypto/subtle"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
)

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
