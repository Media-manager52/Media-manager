package httpapi

import "net/http"

// StremioAddon describes the built-in Stremio/Nuvio addon for the owner. The
// URLs carry the addon's secret token, so only the owner route returns them.
// Media Manager fills it in after the addon has started, before the API
// serves requests.
type StremioAddon struct {
	Enabled          bool   `json:"enabled"`
	Version          string `json:"version,omitempty"`
	ManifestURL      string `json:"manifest_url,omitempty"`
	ConfigureURL     string `json:"configure_url,omitempty"`
	KidsManifestURL  string `json:"kids_manifest_url,omitempty"`
	KidsConfigureURL string `json:"kids_configure_url,omitempty"`
	// Error says why the addon did not start although it was asked to.
	Error string `json:"error,omitempty"`
}

func (server *Server) stremioAddon(writer http.ResponseWriter, _ *http.Request) {
	addon := StremioAddon{}
	if server.config.StremioAddon != nil {
		addon = *server.config.StremioAddon
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: addon})
}
