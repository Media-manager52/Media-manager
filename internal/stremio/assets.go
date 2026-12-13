package stremio

import (
	"embed"
	"net/http"
	"regexp"
	"strings"
)

// Public images that hold nothing private: the addon logo in the manifest
// and the stream-card badges named by assets/badges.json. They are served
// without the profile token, so the URLs can sit in Nuvio's synced settings.
//
//go:embed assets/logo.png assets/badges/*.png assets/badges.json
var assetFiles embed.FS

var badgeFileName = regexp.MustCompile(`^[a-z0-9-]+\.(png|json)$`)

// badgeAssetVersion busts NuvioTV's persistent Coil disk cache (keyed by full
// imageURL) whenever badge PNG artwork changes.
const badgeAssetVersion = "3"

// assetFile serves /assets/logo.png and /assets/badges/<name>.png, and the
// badge rules as /assets/badges/badges.json with absolute versioned image URLs,
// which Nuvio can import by URL (Settings > Layout > stream badges). Exact
// patterns: a /assets/ prefix would clash with the /{token}/... routes.
func (a *addon) assetFile(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := name
		if path == "" {
			file := r.PathValue("file")
			if !badgeFileName.MatchString(file) {
				http.NotFound(w, r)
				return
			}
			path = "assets/badges/" + file
			if file == "badges.json" {
				path = "assets/badges.json"
			}
		}
		raw, err := assetFiles.ReadFile(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		if strings.HasSuffix(path, ".json") {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "public, no-cache")
			rewritten := strings.ReplaceAll(string(raw), `"/assets/badges/`, `"`+a.cfg.PublicBaseURL+`/assets/badges/`)
			rewritten = strings.ReplaceAll(rewritten, `.png"`, `.png?v=`+badgeAssetVersion+`"`)
			raw = []byte(rewritten)
		}
		_, _ = w.Write(raw)
	}
}

// logoURL is the Media Manager icon; Nuvio shows it on every stream card.
func (a *addon) logoURL() string {
	if a.cfg.PublicBaseURL == "" {
		return ""
	}
	return a.cfg.PublicBaseURL + "/assets/logo.png"
}
