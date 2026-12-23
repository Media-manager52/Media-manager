package stremio

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const addonVersion = "3.14.0"

// loadProfileConfigs keeps standalone KIDS_MODE compatible while allowing one
// process to host both private addon identities and their existing URLs.
func loadProfileConfigs(options Options) ([]config, error) {
	owner, err := loadConfig(options)
	if err != nil {
		return nil, err
	}
	profiles := []config{owner}
	if owner.KidsMode || getenv("KIDS_ENABLED") != "true" {
		return profiles, nil
	}
	kids := owner
	kids.KidsMode = true
	if kids.AddonToken, err = token("KIDS_ADDON_TOKEN", "kids-addon-token"); err != nil {
		return nil, err
	}
	kids.PublicBaseURL = normalizePublicURL(env("KIDS_PUBLIC_BASE_URL", owner.PublicBaseURL))
	kids.CatalogConfig = env("KIDS_CATALOG_CONFIG", dataPath("config", "catalogs-kids.json"))
	kids.CatalogSnapshot = env("KIDS_CATALOG_SNAPSHOT", dataPath("kids-catalog", "catalog-snapshot-kids.json"))
	kids.UsenetStateDir = env("KIDS_USENET_STATE_DIR", dataPath("state-kids"))
	kids.UsenetEnabled = env("KIDS_USENET_ENABLED", "true") == "true"
	// Spoken language matters most for children: measured by default.
	kids.MeasureOnOpen = env("KIDS_MEASURE_ON_OPEN", "true") == "true"
	kids.PremeasureAt, kids.PremeasureCatalog, kids.PremeasureRows, kids.PremeasureDepth = "", false, nil, 0
	if err := loadPremeasureSettings(&kids); err != nil {
		return nil, err
	}
	kids.PlexShareURL, kids.PlexShareToken, kids.PlexShareName = "", "", ""
	profiles = append(profiles, kids)
	if err := validateProfiles(profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

func validateProfiles(profiles []config) error {
	for i, cfg := range profiles {
		if len(cfg.AddonToken) < 32 || strings.ContainsAny(cfg.AddonToken, "/?#% \t\r\n") {
			return fmt.Errorf("profile %d requires its own URL-safe addon token of at least 32 characters", i+1)
		}
		public, err := url.Parse(cfg.PublicBaseURL)
		if err != nil || public.Host == "" || public.User != nil || public.RawQuery != "" || public.Fragment != "" || (public.Scheme != "https" && !(public.Scheme == "http" && getenv("ALLOW_HTTP_PUBLIC_URL") == "true")) {
			return fmt.Errorf("profile %d requires a valid HTTPS public URL", i+1)
		}
		if cfg.UsenetEnabled && !filepath.IsAbs(cfg.UsenetStateDir) {
			return fmt.Errorf("profile %d requires an absolute state directory", i+1)
		}
		for _, other := range profiles[:i] {
			if subtle.ConstantTimeCompare([]byte(cfg.AddonToken), []byte(other.AddonToken)) == 1 {
				return errors.New("profiles must use different addon tokens")
			}
			if cfg.KidsMode == other.KidsMode {
				return errors.New("duplicate addon profile identity")
			}
			if cfg.UsenetEnabled && other.UsenetEnabled && filepath.Clean(cfg.UsenetStateDir) == filepath.Clean(other.UsenetStateDir) {
				return errors.New("profiles must use separate state directories")
			}
		}
	}
	return nil
}

func newProfileHandler(viewers *viewerStore, tracker *playbackTracker, profiles ...*addon) (http.Handler, error) {
	if len(profiles) == 0 {
		return nil, errors.New("at least one addon profile is required")
	}
	configs := make([]config, len(profiles))
	tokens := make([]string, len(profiles))
	handlers := make([]http.Handler, len(profiles))
	noTeen := make([]http.Handler, len(profiles))
	for i, a := range profiles {
		if tracker != nil {
			a.playback = tracker
		}
		configs[i], tokens[i] = a.cfg, a.cfg.AddonToken
		// A kids profile needs its catalog settings. Its snapshot may still
		// be missing when Media Manager builds it (catalog_refresh.go):
		// until then the kids catalogs are empty and nothing can be played,
		// because only titles in the snapshot are allowed.
		if a.cfg.KidsMode && (a.cat() == nil || (a.currentSnapshot() == nil && catalogScript() == "")) {
			return nil, errors.New("kids catalog configuration or snapshot did not load")
		}
		handlers[i] = a.routeMux()
		if a.cfg.KidsMode {
			// Also without a teen section: the owner can add one while the
			// addon runs, and the filter then takes effect at once.
			noTeen[i] = newTeenFilter(a, handlers[i])
		}
	}
	if err := validateProfiles(configs); err != nil {
		return nil, err
	}
	allTokens := func() []string {
		list := append([]string(nil), tokens...)
		if viewers != nil {
			for _, viewer := range viewers.list() {
				if viewer.Token != "" {
					list = append(list, viewer.Token)
				}
			}
		}
		return list
	}
	silo := newSiloServer(viewers, tracker, profiles)
	return logProfileRequests(allTokens, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		if r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			_, _ = w.Write([]byte("ok\n"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v2/") {
			silo.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Public images, the same for every profile (assets.go).
			handlers[0].ServeHTTP(w, r)
			return
		}
		if clean := cleanURLPath(r.URL.Path); clean != r.URL.Path {
			// Here and not in the router: its redirect to the clean path would
			// name the profile's shared address and leave out noTeenSegment.
			r = r.Clone(r.Context())
			r.URL.Path, r.URL.RawPath = clean, ""
		}
		token, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		selected := -1
		for i, candidate := range tokens {
			if subtle.ConstantTimeCompare([]byte(token), []byte(candidate)) == 1 {
				selected = i
			}
		}
		identity := requestViewer{}
		withoutTeen := false
		if selected < 0 && viewers != nil {
			// A viewer's own token opens its profile under its own name.
			if viewer, ok := viewers.lookup(token); ok {
				for i, cfg := range configs {
					if cfg.KidsMode == (addonProfile(viewer.Profile) == "kids") {
						selected = i
					}
				}
				if rest := strings.TrimPrefix(r.URL.Path, "/"+token+"/"); selected >= 0 && strings.TrimSuffix(rest, "/") == portalSegment {
					servePortal(w, r, viewers, tracker, viewer, profiles[selected], token)
					return
				}
				if selected >= 0 {
					identity.Name = viewer.Name
					// Børn never sees the teen section, whichever address it installed.
					withoutTeen = viewer.noTeen()
					inner := r.Clone(withViewer(r.Context(), requestViewer{ID: viewer.ID, Name: viewer.Name, Profile: addonProfile(viewer.Profile), ViewerProfile: viewer.Profile, DolbyVision: viewer.DolbyVision, Device: viewer.Device, Language: viewer.Language, MaxConcurrentStreams: viewer.MaxConcurrentStreams}))
					inner.URL.Path = "/" + tokens[selected] + strings.TrimPrefix(r.URL.Path, "/"+token)
					inner.URL.RawPath = ""
					rest := strings.TrimPrefix(inner.URL.Path, "/"+tokens[selected]+"/")
					if !isMediaPath(strings.TrimPrefix(rest, noTeenSegment+"/")) {
						rewriter := &tokenRewriter{ResponseWriter: w, from: tokens[selected], to: token}
						defer rewriter.finish()
						w = rewriter
					}
					r, token = inner, tokens[selected]
				}
			}
		}
		if selected < 0 {
			http.NotFound(w, r)
			return
		}
		if identity.Name == "" {
			if viewers != nil && !viewers.sharedLinksEnabled() {
				http.NotFound(w, r)
				return
			}
			profile := "main"
			if configs[selected].KidsMode {
				profile = "kids"
			}
			r = r.Clone(withViewer(r.Context(), requestViewer{Profile: profile}))
		}
		// Video answers feed the playback dashboard.
		if rest := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/"+token+"/"), noTeenSegment+"/"); tracker != nil && isMediaPath(rest) && r.Method == http.MethodGet && !(strings.HasPrefix(rest, "usenet/") && r.Header.Get(prepareOnlyHeader) == "1") {
			viewer := viewerFrom(r.Context())
			key := playbackRequestKey(viewer, rest, r)
			info := playbackInfo{}
			if !tracker.known(key) {
				info = profiles[selected].describePlayback(r.Context(), rest)
			}
			streamCtx, cancelStream := context.WithCancel(r.Context())
			transferOutcome := &playbackTransferOutcome{}
			streamCtx = context.WithValue(streamCtx, playbackTransferOutcomeKey{}, transferOutcome)
			// Never set a deadline on a connection after the handler has returned.
			var finish sync.Once
			defer finish.Do(cancelStream)
			control := http.NewResponseController(w)
			stop := func() {
				finish.Do(func() {
					cancelStream()
					// Interrupt even a blocked sendfile or socket write.
					_ = control.SetWriteDeadline(time.Now())
				})
			}
			r = r.WithContext(streamCtx)
			report, status := tracker.admit(key, viewer, info, r, rangeStart(r), stop)
			switch status {
			case http.StatusGone:
				http.Error(w, "Afspilningen blev afsluttet af administratoren.", status)
				return
			case http.StatusTooManyRequests:
				message := streamLimitMessage(1)
				if counted, ok := tracker.limitMessageFor(viewer, info, clientAddress(r)); ok {
					message = counted
				}
				if serveMessageVideo(w, r, tracker, key, viewer, message) {
					return
				}
				w.Header().Set("Retry-After", "30")
				http.Error(w, message, status)
				return
			}
			if id, ok := strings.CutPrefix(rest, "usenet/"); ok && profiles[selected].usenet != nil {
				// Reading progress drives the next-episode preparation.
				usenet, inner := profiles[selected].usenet, report
				report = func(sent int64, done bool) {
					inner(sent, done)
					usenet.noteProgress(id, tracker, key, viewer)
				}
			}
			counter := &countingWriter{
				ResponseWriter: w,
				startedAt:      startedAt, ctx: streamCtx,
				onTotal:     func(total int64) { tracker.noteFileSize(key, total) },
				onFirstByte: func(ttfbMs int64) { tracker.noteTTFB(key, ttfbMs) },
				report:      report,
			}
			defer func() {
				*transferOutcome = counter.outcome()
				report(counter.sent, true)
			}()
			w = counter
		}
		// <token>/uden-unge/... is the kids addon without its teen section.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/"+token+"/"+noTeenSegment+"/"); ok && noTeen[selected] != nil {
			inner := r.Clone(r.Context())
			inner.URL.Path, inner.URL.RawPath = "/"+token+"/"+rest, ""
			noTeen[selected].ServeHTTP(w, inner)
			return
		}
		if withoutTeen && noTeen[selected] != nil {
			noTeen[selected].ServeHTTP(w, r)
			return
		}
		handlers[selected].ServeHTTP(w, r)
	})), nil
}

// cleanURLPath is a request path without double slashes and dots, the way
// http.ServeMux wants it.
func cleanURLPath(raw string) string {
	clean := path.Clean("/" + raw)
	if strings.HasSuffix(raw, "/") && clean != "/" {
		clean += "/"
	}
	return clean
}

// playbackRequestKey keeps two public addresses on one personal link as
// separate live sessions, so the sharing hint can see them at the same time.
func playbackRequestKey(viewer requestViewer, rest string, r *http.Request) string {
	key := playbackKey(viewer, rest)
	if viewer.ID != "" || viewer.Name != "" {
		key += fmt.Sprintf("|%x", sha256.Sum256([]byte(clientAddress(r))))
	}
	return key
}
