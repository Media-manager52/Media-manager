// Package stremio is Media Manager's Stremio and Nuvio addon, served by the
// Media Manager process on its own listener. It lists the library as Stremio
// catalogs, finds Usenet releases for any title, plays verified files straight
// from the read-only AltMount mount, and lets the owner request missing movies
// or seasons through Media Manager's normal workflow. It talks to Media
// Manager only through Media Manager's HTTP API (answered in-process).
package stremio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type config struct {
	SourceProbe bool
	// MeasureOnOpen measures the top cards of each opened stream list (see
	// measure.go).
	MeasureOnOpen bool
	// PremeasureAt is the local time (HH:MM, Europe/Copenhagen) the kids
	// profile measures the films on the first screen of its home rows each
	// night (premeasure.go); "" turns it off. PremeasureRows names those
	// rows (empty: the catalog's home movie rows) and PremeasureDepth how
	// many films of each row count as the first screen. PremeasureCatalog
	// goes on with every other film of the catalog.
	PremeasureCatalog bool
	PremeasureAt      string
	PremeasureRows    []string
	PremeasureDepth   int
	ReadyFirst        bool // rank prepared releases first and use exact library lookups
	// KidsMode serves the kids addon: its own manifest id, catalogs and
	// collection, streams only for titles in its catalog snapshot, and no
	// requests, Plex share or library-wide catalogs.
	KidsMode         bool
	UsenetEnabled    bool
	UsenetStateDir   string
	ListenAddr       string
	AddonToken       string
	PublicBaseURL    string
	MMBaseURL        string
	MMOwnerToken     string
	AltMountRoot     string
	CinemetaURL      string
	TMDBBaseURL      string
	TMDBToken        string
	websiteTMDBToken func(context.Context) (string, error)
	TVDBBaseURL      string
	TVDBKey          string
	UFCEventsURL     string // Wikipedia's List of UFC events; empty turns the UFC tile off
	WrestlingWikiURL string // Wikipedia's API for WWE's and AEW's event lists; empty keeps TMDB's
	UFCArtworkURL    string // TheSportsDB eventsday
	CatalogConfig    string
	CatalogSnapshot  string
	// Optional Plex server shared with the owner's Plex account.
	PlexShareURL   string
	PlexShareToken string
	PlexShareName  string
	ReleaseHealth  ReleaseHealthBackend
}

func loadConfig(options Options) (config, error) {
	cfg := config{
		SourceProbe:      getenv("PLAYBACK_SOURCE_PROBE") == "true",
		MeasureOnOpen:    getenv("MEASURE_ON_OPEN") == "true",
		ReadyFirst:       getenv("PLAYBACK_READY_FIRST") == "true",
		KidsMode:         getenv("KIDS_MODE") == "true",
		UsenetEnabled:    getenv("USENET_ENABLED") == "true",
		UsenetStateDir:   env("USENET_STATE_DIR", dataPath("state")),
		ListenAddr:       env("LISTEN_ADDR", "0.0.0.0:7000"),
		AddonToken:       "",
		PublicBaseURL:    normalizePublicURL(getenv("PUBLIC_BASE_URL")),
		MMBaseURL:        env("MM_API_URL", "http://media-manager-api-1:8080"),
		MMOwnerToken:     strings.TrimSpace(getenv("MM_OWNER_TOKEN")),
		AltMountRoot:     env("ALTMOUNT_ROOT", "/mnt/altmount"),
		CinemetaURL:      env("CINEMETA_URL", "https://v3-cinemeta.strem.io"),
		TMDBBaseURL:      env("TMDB_BASE_URL", officialTMDBBase),
		websiteTMDBToken: options.Secrets.TMDBToken,
		TMDBToken:        strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN")),
		TVDBBaseURL:      env("TVDB_BASE_URL", "https://api4.thetvdb.com/v4"),
		TVDBKey:          strings.TrimSpace(getenv("TVDB_API_KEY")),
		WrestlingWikiURL: env("WRESTLING_EVENTS_URL", "https://en.wikipedia.org/w/api.php"),
		UFCEventsURL:     env("UFC_EVENTS_URL", "https://en.wikipedia.org/w/api.php?action=parse&page=List_of_UFC_events&prop=wikitext&format=json&formatversion=2"),
		UFCArtworkURL:    env("UFC_ARTWORK_URL", "https://www.thesportsdb.com/api/v1/json/123/eventsday.php"),
		CatalogConfig:    env("CATALOG_CONFIG", dataPath("config", "catalogs.json")),
		CatalogSnapshot:  env("CATALOG_SNAPSHOT", dataPath("catalog", "catalog-snapshot.json")),
		PlexShareURL:     strings.TrimRight(strings.TrimSpace(getenv("PLEX_SHARE_URL")), "/"),
		PlexShareToken:   strings.TrimSpace(getenv("PLEX_SHARE_TOKEN")),
		PlexShareName:    env("PLEX_SHARE_NAME", "Plex share"),
		ReleaseHealth:    options.ReleaseHealthBackend,
	}
	if path := getenv("MM_OWNER_TOKEN_FILE"); path != "" && cfg.MMOwnerToken == "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read MM_OWNER_TOKEN_FILE: %w", err)
		}
		cfg.MMOwnerToken = strings.TrimSpace(string(raw))
	}
	if path := strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN_FILE")); path != "" && cfg.TMDBToken == "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read TMDB_ACCESS_TOKEN_FILE: %w", err)
		}
		cfg.TMDBToken = strings.TrimSpace(string(raw))
	}
	if path := strings.TrimSpace(getenv("TVDB_API_KEY_FILE")); path != "" && cfg.TVDBKey == "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read TVDB_API_KEY_FILE: %w", err)
		}
		cfg.TVDBKey = strings.TrimSpace(string(raw))
	}
	// Inside Media Manager the addon reuses Media Manager's own TMDB and TVDB
	// keys unless it has its own.
	if cfg.TMDBToken == "" {
		cfg.TMDBToken = mediaManagerSecret("TMDB_ACCESS_TOKEN")
	}
	if cfg.TVDBKey == "" {
		cfg.TVDBKey = mediaManagerSecret("TVDB_API_KEY")
	}
	if cfg.UsenetEnabled {
		// Media Manager prepares releases with AltMount; this addon only needs
		// its own state directory and the read-only mount.
		if !filepath.IsAbs(cfg.UsenetStateDir) {
			return cfg, errors.New("Usenet requires an absolute state directory")
		}
	}
	addonToken, err := token("ADDON_TOKEN", "addon-token")
	if err != nil {
		return cfg, err
	}
	cfg.AddonToken = addonToken
	if len(cfg.AddonToken) < 32 || strings.ContainsAny(cfg.AddonToken, "/?#% ") {
		return cfg, errors.New("ADDON_TOKEN must be at least 32 URL-safe characters")
	}
	if cfg.MMOwnerToken == "" {
		cfg.MMOwnerToken = options.Token
	}
	if options.Transport != nil && getenv("MM_API_URL") == "" {
		// The host only labels requests the in-process transport answers.
		cfg.MMBaseURL = "http://media-manager.internal"
	}
	if cfg.MMOwnerToken == "" {
		return cfg, errors.New("MM_OWNER_TOKEN or MM_OWNER_TOKEN_FILE is required")
	}
	public, err := url.Parse(cfg.PublicBaseURL)
	if err != nil || public.Host == "" || (public.Scheme != "https" && getenv("ALLOW_HTTP_PUBLIC_URL") != "true") {
		return cfg, errors.New("PUBLIC_BASE_URL must be the https:// address Stremio uses to reach this addon")
	}
	if cfg.KidsMode {
		// The kids addon never offers the shared Plex server, even when the
		// shared .env names one.
		cfg.PlexShareURL, cfg.PlexShareToken = "", ""
		// Spoken language matters most for children: measured by default.
		cfg.MeasureOnOpen = env("KIDS_MEASURE_ON_OPEN", "true") == "true"
		if err := loadPremeasureSettings(&cfg); err != nil {
			return cfg, err
		}
		if cfg.CatalogConfig == "" || cfg.CatalogSnapshot == "" {
			return cfg, errors.New("KIDS_MODE needs CATALOG_CONFIG and CATALOG_SNAPSHOT")
		}
	} else {
		if err := loadPremeasureSettingsFor(&cfg, "PREMEASURE_"); err != nil {
			return cfg, err
		}
	}
	if (cfg.PlexShareURL == "") != (cfg.PlexShareToken == "") {
		return cfg, errors.New("set both PLEX_SHARE_URL and PLEX_SHARE_TOKEN, or neither")
	}
	if cfg.PlexShareURL != "" {
		share, err := url.Parse(cfg.PlexShareURL)
		if err != nil || share.Scheme != "https" || share.Host == "" || share.Path != "" {
			return cfg, errors.New("PLEX_SHARE_URL must be the https:// address of the shared Plex server")
		}
	}
	if !filepath.IsAbs(cfg.AltMountRoot) {
		return cfg, errors.New("ALTMOUNT_ROOT must be an absolute path")
	}
	return cfg, nil
}

// getenv reads one setting. Inside Media Manager every addon setting carries
// the STREMIO_ prefix, so it never collides with Media Manager's own
// settings (LISTEN_ADDR, TMDB_ACCESS_TOKEN, ...).
func getenv(name string) string {
	return os.Getenv("STREMIO_" + name)
}

// mediaManagerSecret reads one of Media Manager's own settings (NAME or the
// file NAME_FILE names), or "" when it is not set or unreadable.
func mediaManagerSecret(name string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	if path := strings.TrimSpace(os.Getenv(name + "_FILE")); path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			return strings.TrimSpace(string(raw))
		}
	}
	return ""
}

// dataPath is a path in the addon's data folder (STREMIO_DATA_DIR, by
// default /var/lib/media-manager/stremio): state, state-kids, config,
// catalog and kids-catalog live there unless a setting names another place.
func dataPath(parts ...string) string {
	return filepath.Join(append([]string{env("DATA_DIR", "/var/lib/media-manager/stremio")}, parts...)...)
}

// normalizePublicURL writes the host the way Cosmos writes a route's host
// (lower case, "_" as "-", only letters, digits, "-" and "."), so an address
// built from the Cosmos service name ("stremio-{ServiceName}.{RootHostname}")
// matches the route Cosmos creates.
func normalizePublicURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	host, port := parsed.Hostname(), parsed.Port()
	host = strings.ReplaceAll(strings.ToLower(host), "_", "-")
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			return r
		}
		return -1
	}, host)
	if port != "" {
		host += ":" + port
	}
	parsed.Host = host
	return parsed.String()
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(getenv(name)); value != "" {
		return value
	}
	return fallback
}

// Options wires the addon into Media Manager.
type Options struct {
	// Transport answers the addon's Media Manager API requests. Inside Media
	// Manager it is the API handler itself, so a request never leaves the
	// process: no socket, no TLS, no second container.
	Transport http.RoundTripper
	// Token authorises those requests: Media Manager's player token, or its
	// owner token when no player token is set.
	Token string
	// Secrets are Media Manager's current provider keys for addon lookups and catalog builds.
	Secrets Secrets
	// ViewerBackend persists personal viewers in PostgreSQL when configured.
	// When nil, the addon falls back to viewers.json in its data folder.
	ViewerBackend ViewerBackend
	// PlaybackBackend persists finished playback history in PostgreSQL when
	// configured; when nil, playback-history.json is used.
	PlaybackBackend PlaybackBackend
	// LimitRefusalBackend records refusals of the per-viewer stream limit.
	LimitRefusalBackend StreamLimitRefusalBackend
	// SupportBackend stores problem reports from Min side.
	SupportBackend SupportBackend
	// WatchlistBackend stores Min liste per person.
	WatchlistBackend WatchlistBackend
	// SharingBackend persists personal-link sharing alerts in PostgreSQL;
	// when nil they are kept in sharing-alerts.json.
	SharingBackend SharingBackend
	// ReleaseBanBackend stores releases the owner banned from Nuvio/Stremio.
	ReleaseBanBackend ReleaseBanBackend
	// ReleaseFailureBackend stores releases that did not start for one title.
	ReleaseFailureBackend ReleaseFailureBackend
	// ReleaseHealthBackend persists Usenet release health in PostgreSQL when
	// configured; when nil, release-health.json is used.
	ReleaseHealthBackend ReleaseHealthBackend
	// LibraryBackend reads active library items directly from PostgreSQL when
	// configured; when nil, GET /api/v1/media is paged over HTTP.
	LibraryBackend LibraryBackend
	// MeasurementInsightsBackend reads measured upload statistics from
	// PostgreSQL when configured; when nil, exploring keeps its name-hint order.
	MeasurementInsightsBackend MeasurementInsightsBackend
	// LanePauseBackend reports which background lanes the owner paused.
	LanePauseBackend LanePauseBackend
}

// Secrets read Media Manager's current provider keys, from its environment
// or the connections saved on the website, so a key saved there is used by
// the next catalog build. A nil func or "" means none.
type Secrets struct {
	TMDBToken  func(context.Context) (string, error)
	MDBListKey func(context.Context) (string, error)
}

// Enabled reports whether the addon should run: STREMIO_ADDON_TOKEN is set,
// or STREMIO_ENABLED=true asks Media Manager to create and keep the token.
func Enabled() bool {
	return strings.TrimSpace(getenv("ADDON_TOKEN")) != "" || getenv("ENABLED") == "true"
}

// Links are the addresses an owner installs the addon with. They carry the
// secret token, so only the owner may see them.
type Links struct {
	Version          string
	ManifestURL      string
	ConfigureURL     string
	KidsManifestURL  string
	KidsConfigureURL string
}

// token returns a profile's token: the setting when it is set, else (with
// STREMIO_ENABLED=true) one Media Manager created on first start and keeps in
// the data folder.
func token(setting, file string) (string, error) {
	if value := strings.TrimSpace(getenv(setting)); value != "" || getenv("ENABLED") != "true" {
		return value, nil
	}
	path := dataPath(file)
	if raw, err := os.ReadFile(path); err == nil {
		if value := strings.TrimSpace(string(raw)); value != "" {
			return value, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read the addon token: %w", err)
	}
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	value := hex.EncodeToString(random)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create the addon data folder: %w", err)
	}
	if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("save the addon token: %w", err)
	}
	return value, nil
}

// NewServer loads the addon's settings (STREMIO_*), starts its background
// work (catalog reloads, the episode schedule) until ctx ends, and returns
// the HTTP server to run. The server has no write timeout: playback streams
// for as long as the film runs.
// Server is the running addon: its HTTP server, its install links, and what
// Media Manager's website shows and changes (playback, viewers).
type Server struct {
	// bans stores owner release bans (nil without PostgreSQL).
	bans     ReleaseBanBackend
	failures ReleaseFailureBackend
	support  SupportBackend
	profiles []*addon
	ctx      context.Context
	secrets  Secrets
	HTTP     *http.Server
	Links    Links
	tracker  *playbackTracker
	viewers  *viewerStore
	bases    map[string]string // profile ("main", "kids") -> public base URL

	// premeasureTonightAt rate-limits the owner's "Klargør til i aften"
	// trigger; premeasureTonightClock is time.Now unless tests set it.
	premeasureTonightMu    sync.Mutex
	premeasureTonightAt    time.Time
	premeasureTonightClock func() time.Time
}

// ViewerLink is a viewer with the address it installs the addon with.
type ViewerLink struct {
	Name        string `json:"name"`
	Profile     string `json:"profile"`
	ManifestURL string `json:"manifest_url"`
	// PortalURL is the person's own page (Min side): install help, their TV
	// preferences and what they watched. It carries the personal token.
	PortalURL string    `json:"portal_url"`
	CreatedAt time.Time `json:"created_at"`
	// DolbyVision is "yes", "no" or "" (not known): whether the person's
	// TV shows Dolby Vision.
	DolbyVision          string `json:"dolby_vision"`
	Device               string `json:"device"`
	Language             string `json:"language"`
	MaxConcurrentStreams int    `json:"max_concurrent_streams,omitempty"`
	// ExpiresAt is when a guest pass stops working (absent: no end).
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Playback returns the live sessions (newest first) and optionally the finished ones.
func (server *Server) Playback(liveOnly bool) (live, history []PlaybackSession) {
	return server.tracker.snapshotFor(liveOnly)
}

// PlaybackShield reports whether the live QoS Playback Shield is enabled and
// currently throttling background premeasure/probe bursts.
func (server *Server) PlaybackShield() PlaybackShieldStatus {
	if server == nil {
		return PlaybackShieldStatus{}
	}
	return server.tracker.shieldStatus()
}

// PersistQueues reports the durable-write queues' depth and cumulative drop
// and failure counters for the owner health view.
func (server *Server) PersistQueues() []PersistQueueStats {
	if server == nil {
		return []PersistQueueStats{}
	}
	out := make([]PersistQueueStats, 0, 4)
	if server.tracker != nil {
		waitCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		if server.tracker.lockContext(waitCtx) {
			playback := server.tracker.writer
			sharing := server.tracker.sharing.writer
			server.tracker.mu.Unlock()
			if playback != nil {
				out = append(out, playback.snapshot())
			}
			if sharing != nil {
				out = append(out, sharing.snapshot())
			}
		}
		cancel()
	}
	for _, profile := range server.profiles {
		if profile != nil && profile.usenet != nil && profile.usenet.healthWriter != nil {
			out = append(out, profile.usenet.healthWriter.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// TerminatePlayback immediately aborts active transfers for sessionID and
// prevents immediate client reconnects for a brief cooldown.
func (server *Server) TerminatePlayback(sessionID string) (bool, int) {
	if server == nil || server.tracker == nil {
		return false, 0
	}
	return server.tracker.terminate(sessionID)
}

// FlushPlayback writes active playback sessions and drains pending release
// health updates to durable storage during graceful shutdown.
func (server *Server) FlushPlayback() {
	if server == nil {
		return
	}
	server.tracker.flush()
	for _, profile := range server.profiles {
		if profile != nil && profile.usenet != nil {
			profile.usenet.flushHealth()
		}
	}
}

// Viewers lists the people with an own install address.
func (server *Server) Viewers() []ViewerLink {
	var links []ViewerLink
	for _, viewer := range server.viewers.list() {
		if base, ok := server.bases[addonProfile(viewer.Profile)]; ok {
			links = append(links, viewerLink(base, viewer))
		}
	}
	return links
}

// AddViewer gives a person an own install address for a profile.
func (server *Server) AddViewer(name, profile string, expiresAt *time.Time) (ViewerLink, error) {
	base, ok := server.bases[addonProfile(profile)]
	if !ok || !ValidViewerProfile(profile) {
		return ViewerLink{}, ErrViewerInvalid
	}
	viewer, err := server.viewers.add(name, profile, expiresAt)
	if err != nil {
		return ViewerLink{}, err
	}
	return viewerLink(base, viewer), nil
}

// RotateViewer gives a person a new address; the old one stops at once.
func (server *Server) RotateViewer(name string) (ViewerLink, error) {
	viewer, err := server.viewers.rotate(name)
	if err != nil {
		return ViewerLink{}, err
	}
	if server.tracker != nil {
		server.tracker.resolveSharing(viewer.ID, viewer.Name)
	}
	return viewerLink(server.bases[addonProfile(viewer.Profile)], viewer), nil
}

// RemoveViewer stops a person's address from working.
func (server *Server) RemoveViewer(name string) error {
	viewerID := ""
	viewerName := strings.TrimSpace(name)
	if server.viewers != nil {
		for _, viewer := range server.viewers.list() {
			if strings.EqualFold(viewer.Name, strings.TrimSpace(name)) {
				viewerID = viewer.ID
				break
			}
		}
	}
	if err := server.viewers.remove(name); err != nil {
		return err
	}
	if server.tracker != nil {
		server.tracker.resolveSharing(viewerID, viewerName)
	}
	return nil
}

// SharingAlerts lists personal links that streamed at the same time from two
// different public addresses. Only the owner routes expose this.
func (server *Server) SharingAlerts() []ViewerSharingAlert {
	if server == nil || server.tracker == nil {
		return nil
	}
	return server.tracker.SharingAlerts()
}

// SharedLinksEnabled reports whether the profile-wide shared links are allowed.
func (server *Server) SharedLinksEnabled() bool {
	if server == nil || server.viewers == nil {
		return true
	}
	return server.viewers.sharedLinksEnabled()
}

// SetSharedLinksEnabled turns the profile-wide shared links on or off.
func (server *Server) SetSharedLinksEnabled(enabled bool) error {
	if server == nil || server.viewers == nil {
		return nil
	}
	return server.viewers.setSharedLinksEnabled(enabled)
}

// ClearSharedPlaybackHistory removes finished playback entries recorded on a
// shared profile link and reports how many rows were removed once durable
// deletion succeeds.
func (server *Server) ClearSharedPlaybackHistory(ctx context.Context) (int, error) {
	if server == nil || server.tracker == nil {
		return 0, nil
	}
	return server.tracker.clearSharedHistory(ctx)
}

func NewServer(ctx context.Context, options Options) (*Server, error) {
	configs, err := loadProfileConfigs(options)
	if err != nil {
		return nil, err
	}
	mmClient := &http.Client{Timeout: 45 * time.Second, Transport: options.Transport}
	apiClient := &http.Client{Timeout: 45 * time.Second}
	// One Media Manager client for every profile: they share the library
	// index, which is read once at start so no viewer waits for it.
	mm := newMediaManager(configs[0].MMBaseURL, configs[0].MMOwnerToken, mmClient)
	mm.libraryBackend = options.LibraryBackend
	go func() {
		if _, err := mm.Library(ctx); err != nil {
			logf("library: %v", err)
		}
	}()
	profiles := make([]*addon, 0, len(configs))
	for _, cfg := range configs {
		installDefaultCatalogConfig(cfg)
		profiles = append(profiles, newAddon(cfg, mm, cinemeta{base: cfg.CinemetaURL, client: apiClient}))
	}
	viewers, err := newViewerStoreWithBackend(ctx, dataPath("viewers.json"), options.ViewerBackend)
	if err != nil {
		return nil, err
	}
	viewers.support = options.SupportBackend
	for _, profile := range profiles {
		if profile != nil {
			profile.watchlist = options.WatchlistBackend
			profile.insights = options.MeasurementInsightsBackend
			profile.lanes = options.LanePauseBackend
		}
	}
	tracker, err := newPlaybackTrackerWithBackend(ctx, dataPath("playback-history.json"), options.PlaybackBackend)
	if err != nil {
		return nil, err
	}
	tracker.refusals = options.LimitRefusalBackend
	if err := tracker.configureSharing(ctx, options.SharingBackend); err != nil {
		logf("sharing alerts: %v", err)
	}
	handler, err := newProfileHandler(viewers, tracker, profiles...)
	if err != nil {
		return nil, err
	}
	startTitlePages(ctx, profiles)
	for _, profile := range profiles {
		go profile.watchCatalog(ctx)
		go profile.runEpisodeSchedule(ctx)
		go profile.runPremeasure(ctx)
		go profile.runCatalogRefresh(ctx, options.Secrets)
	}
	links := Links{Version: addonVersion}
	bases := map[string]string{}
	for _, cfg := range configs {
		base := cfg.PublicBaseURL + "/" + cfg.AddonToken
		if cfg.KidsMode {
			links.KidsManifestURL, links.KidsConfigureURL = base+"/manifest.json", base+"/configure"
			bases["kids"] = cfg.PublicBaseURL
		} else {
			links.ManifestURL, links.ConfigureURL = base+"/manifest.json", base+"/configure"
			bases["main"] = cfg.PublicBaseURL
		}
	}
	logf("Media Manager addon %s ready on %s with %d profile(s)", addonVersion, configs[0].ListenAddr, len(profiles))
	server := &Server{HTTP: &http.Server{
		Addr:              configs[0].ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}, profiles: profiles, ctx: ctx, secrets: options.Secrets, Links: links, tracker: tracker, viewers: viewers, bases: bases,
		bans: options.ReleaseBanBackend, failures: options.ReleaseFailureBackend, support: options.SupportBackend}
	if err := server.reloadReleaseBans(ctx); err != nil {
		logf("release bans: %v", err)
	}
	if err := server.reloadReleaseFailures(ctx); err != nil {
		logf("release failures: %v", err)
	}
	viewers.healSupport = server.healSupportReport
	return server, nil
}
