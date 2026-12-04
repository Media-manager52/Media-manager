package stremio

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

const addonVersion = "3.12.3"

// loadProfileConfigs keeps standalone KIDS_MODE compatible while allowing one
// process to host both private addon identities and their existing URLs.
func loadProfileConfigs() ([]config, error) {
	owner, err := loadConfig()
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

func newProfileHandler(profiles ...*addon) (http.Handler, error) {
	if len(profiles) == 0 {
		return nil, errors.New("at least one addon profile is required")
	}
	configs := make([]config, len(profiles))
	tokens := make([]string, len(profiles))
	handlers := make([]http.Handler, len(profiles))
	noTeen := make([]http.Handler, len(profiles))
	for i, a := range profiles {
		configs[i], tokens[i] = a.cfg, a.cfg.AddonToken
		if a.cfg.KidsMode && (a.catalogs == nil || a.currentSnapshot() == nil) {
			return nil, errors.New("kids catalog configuration or snapshot did not load")
		}
		handlers[i] = a.routeMux()
		if a.cfg.KidsMode && a.hasTeen() {
			noTeen[i] = newTeenFilter(a, handlers[i])
		}
	}
	if err := validateProfiles(configs); err != nil {
		return nil, err
	}
	return logProfileRequests(tokens, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			_, _ = w.Write([]byte("ok\n"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Public images, the same for every profile (assets.go).
			handlers[0].ServeHTTP(w, r)
			return
		}
		token, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		selected := -1
		for i, candidate := range tokens {
			if subtle.ConstantTimeCompare([]byte(token), []byte(candidate)) == 1 {
				selected = i
			}
		}
		if selected < 0 {
			http.NotFound(w, r)
			return
		}
		// <token>/uden-unge/... is the kids addon without its teen section.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/"+token+"/"+noTeenSegment+"/"); ok && noTeen[selected] != nil {
			inner := r.Clone(r.Context())
			inner.URL.Path, inner.URL.RawPath = "/"+token+"/"+rest, ""
			noTeen[selected].ServeHTTP(w, inner)
			return
		}
		handlers[selected].ServeHTTP(w, r)
	})), nil
}
