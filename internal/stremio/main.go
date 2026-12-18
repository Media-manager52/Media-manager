// Package stremio is Media Manager's Stremio and Nuvio addon, served by the
// Media Manager process on its own listener. It lists the library as Stremio
// catalogs, finds Usenet releases for any title, plays verified files straight
// from the read-only AltMount mount, and lets the owner request missing movies
// or seasons through Media Manager's normal workflow. It talks to Media
// Manager only through Media Manager's HTTP API (answered in-process).
package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
