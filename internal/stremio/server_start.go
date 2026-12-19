package stremio

import (
	"context"
	"net/http"
	"time"
)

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
			profile.failures = options.ReleaseFailureBackend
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
