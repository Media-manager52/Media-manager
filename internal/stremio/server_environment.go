package stremio

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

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
