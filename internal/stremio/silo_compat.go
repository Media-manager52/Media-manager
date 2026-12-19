package stremio

import (
	"net/http"
	"strings"
)

func (s *siloServer) handleSystemInfo(w http.ResponseWriter, _ *http.Request) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"server_version":  siloVersion,
		"api_major":       2,
		"contract_digest": siloContractDigest,
		"links": map[string]any{
			"openapi":      "/api/v2/openapi.json",
			"capabilities": "/api/v2/capabilities",
			"identity":     "/api/v2/system/identity",
		},
	})
}

func (s *siloServer) handleSystemIdentity(w http.ResponseWriter, _ *http.Request) {
	writeSiloJSON(w, http.StatusOK, map[string]any{"server_id": s.serverID})
}

func (s *siloServer) handleSystemSetup(w http.ResponseWriter, _ *http.Request) {
	writeSiloJSON(w, http.StatusOK, map[string]any{"needs_setup": false, "wizard_completed": true})
}

func (s *siloServer) handleBranding(w http.ResponseWriter, _ *http.Request) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"server_name":       "Media Manager",
		"login_subtitle":    "Media Manager test",
		"storage_available": false,
	})
}

func (s *siloServer) handleAuthProviders(w http.ResponseWriter, _ *http.Request) {
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": []any{}, "password_login": true})
}

// siloCompatRoutes registers the discovery documents Silo's apps read to know
// which features are off. Every unsupported document carries the contract's
// required fields with the feature disabled, and operations the apps call
// regardless of a discovery document answer 501 capability_unsupported.
func (s *siloServer) siloCompatRoutes() {
	s.mux.HandleFunc("GET /api/v2/capabilities/password-reset", func(w http.ResponseWriter, _ *http.Request) {
		writeSiloJSON(w, http.StatusOK, map[string]any{"state": "disabled", "revision": siloRevision, "allowed": false})
	})
	s.mux.HandleFunc("GET /api/v2/auth/device/capability", func(w http.ResponseWriter, _ *http.Request) {
		writeSiloJSON(w, http.StatusOK, map[string]any{
			"state": "disabled", "revision": siloRevision, "allowed": false,
			"remote_playback_handoff": false, "jellyfin_quick_connect": false,
			"protocol_versions": []int{}, "cancel": false, "opened_signal": false,
			"session_binding": false, "preapprove": false,
		})
	})
	s.mux.HandleFunc("GET /api/v2/system/connections", s.authed(s.handleSystemConnections))
	s.mux.HandleFunc("GET /api/v2/images/capabilities", s.authed(s.handleImageCapabilities))
	s.mux.HandleFunc("GET /api/v2/home/capabilities", s.authed(s.handleHomeCapabilities))
	s.mux.HandleFunc("GET /api/v2/catalog/search/capabilities", s.authed(s.handleSearchCapabilities))
	s.mux.HandleFunc("GET /api/v2/playback/connection", s.authed(s.handlePlaybackConnection))
	s.mux.HandleFunc("GET /api/v2/catalog/filters", s.authed(s.handleCatalogFilters))

	for path, doc := range siloUnsupportedDocuments {
		doc := doc
		if strings.HasPrefix(path, "/api/v2/auth/") {
			s.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { writeSiloJSON(w, http.StatusOK, doc) })
		} else {
			s.mux.HandleFunc("GET "+path, s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) { writeSiloJSON(w, http.StatusOK, doc) }))
		}
	}
	for _, pattern := range []string{
		"GET /api/v2/settings/values/effective", "POST /api/v2/settings/values/effective",
		"GET /api/v2/onboarding/state", "GET /api/v2/onboarding/flow", "PUT /api/v2/onboarding/progress",
		"GET /api/v2/settings/values", "GET /api/v2/settings/values/{key}",
		"PUT /api/v2/settings/values/{key}", "DELETE /api/v2/settings/values/{key}",
		"GET /api/v2/settings/contract",
		"GET /api/v2/collections", "GET /api/v2/collections/capabilities",
		"GET /api/v2/notifications/sync", "GET /api/v2/events/ws-ticket",
	} {
		s.mux.HandleFunc(pattern, s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
			siloProblem(w, http.StatusNotImplemented, "capability_unsupported", "This server does not offer this feature to Silo's apps.")
		}))
	}
}

func (s *siloServer) handleSystemConnections(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"state": "available", "allowed": true, "revision": siloRevision,
		"server_id": s.serverID, "current": map[string]any{"kind": "default"},
		"endpoints": []any{}, "local_route": nil,
	})
}

func (s *siloServer) handleImageCapabilities(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"state": "not_configured", "allowed": false, "revision": siloRevision,
		"param": "", "sizes": []string{}, "widths": map[string]any{},
		"original_max_width_px": 0, "slot_width_params": map[string]string{},
		"season_list_artwork_param": "", "episode_still_provenance": false,
		"episode_parent_artwork": false, "extended_item_artwork": false,
		"storage_backend": "local", "delivery": "direct",
	})
}

func (s *siloServer) handleHomeCapabilities(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"state": "available", "allowed": true, "revision": siloRevision,
		"section_item_limit_max": 100, "row_item_limit_max": 100, "include_items_max": 4,
	})
}

func (s *siloServer) handleSearchCapabilities(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"state": "available", "allowed": true, "revision": siloRevision,
		"people_media_scope": false, "box_sets": false, "letter_index": false,
	})
}

func (s *siloServer) handlePlaybackConnection(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{"connection": map[string]any{}, "learned_limit": nil})
}

func (s *siloServer) handleCatalogFilters(w http.ResponseWriter, _ *http.Request, _ Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"genres": []string{}, "studios": []string{}, "networks": []string{}, "countries": []string{},
		"original_languages": []string{}, "content_ratings": []string{}, "authors": []string{},
		"narrators": []string{}, "series": []string{},
	})
}

var siloUnsupportedDocuments = map[string]map[string]any{
	"/api/v2/capabilities/title-allowances": {"state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/capabilities/downloads": {
		"bounded_creation": false, "subscription_mutations": false, "bounded_subscription_sync": false,
		"subscription_reads": false, "bounded_manifests": false, "file_delivery": false, "enabled": false,
		"download_allowed": false, "proxy_delivery": false, "ordered_status": false, "quality_presets": []any{},
		"quality_options": []any{}, "transcode_enabled": false, "transcode_user_allowed": false,
		"season_download": false, "series_monitoring": false, "monitoring_modes": []any{}, "bulk_quality": false,
		"monitor_quality": false, "preparation_progress": false, "direct_download_links": false,
		"prepare_again": false, "revoked_removes_local": false, "batch_version": false,
		"state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/capabilities/metadata-ai":          {"on_view": "off", "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/capabilities/ratings":              {"sources": []any{}, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/capabilities/unavailable-episodes": {"state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/onboarding/capabilities":           {"available": false, "revision_guarded": false, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/diagnostics/capabilities": {
		"status": "", "server_instance_id": "", "accepted_schema_versions": []any{}, "max_bundle_bytes": 0,
		"max_manifest_bytes": 0, "retention_days": 0, "consent_notice_version": 0, "upload_chunk_bytes": 0,
		"accepted_crash_sources": []any{}, "state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/devices/push/apple/capabilities":         {"registration_available": false, "installation_reset_available": false, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/notifications/push/devices/capabilities": {"registration_available": false, "platforms": []any{}, "binds_login_session": false, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/notifications/capabilities": {
		"in_app":              map[string]any{"enabled": false},
		"apple_push":          map[string]any{"available": false, "provider": "", "supported_modes": []any{}},
		"android_push":        map[string]any{"available": false, "provider": "", "supported_modes": []any{}},
		"web_push":            map[string]any{"available": false},
		"webhooks":            map[string]any{"available": false, "max_per_profile": 0, "supported_types": []any{}},
		"email":               map[string]any{"available": false, "modes": []any{}, "digest_hour": 0},
		"discord":             map[string]any{"available": false, "modes": []any{}, "digest_hour": 0},
		"series":              map[string]any{"available": false, "mute": false, "bulk_mute": false},
		"plugin_destinations": map[string]any{"available": false, "max_per_profile": 0},
		"state":               "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/playback/sessions/control/capabilities": {"available": false, "protocol": "", "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/subtitles/providers/status":             {"schema_version": 1, "enabled": false, "providers": []any{}, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/subtitles/ai/status":                    {"enabled": false, "transcribe_enabled": false, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/subtitles/sync/status":                  {"auto_sync": false, "external": false, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/requests/status": {
		"requests_enabled": false, "rating_restrictions_enforced": false, "follow_supported": false,
		"season_requests_supported": false, "missing_seasons_requestable": false, "download_progress_supported": false,
		"watchlist_titles_supported": false, "watchlist_requests": false, "discover_rows_supported": false,
		"remove_failed_supported": false, "state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/auth/external-sign-in/capabilities": {
		"available": false, "identities": false, "admin_identities": false, "break_glass": false,
		"connection_test": false, "live_provider_changes": false, "provider_recheck": false,
		"credentials_linking": false, "network_sign_in": false, "network_link_keeps_password": false,
		"local_password_off_accounts": false, "local_password_off_blocking": false,
		"state": "unsupported", "revision": siloRevision,
	},
	"/api/v2/auth/oauth/capabilities": {
		"available": false, "native": false, "linking": false, "provider_logout": false,
		"stable_callback": false, "select_account": false, "state": "unsupported", "revision": siloRevision,
	},
	"/api/v2/invitations/capabilities": {"default_profile": false, "profileless": false, "state": "unsupported", "revision": siloRevision},
	"/api/v2/watch-together/capabilities": {
		"staged_selection": false, "lobby_ready": false, "connection_replaced": false, "selection_mode_switch": false,
		"member_state": false, "picker": false, "vote_host_override": false, "stop_playback": false,
		"max_member_state_ids": 0, "socket_protocol": "", "party_upgrades": false,
		"state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/catalog/themes/capabilities": {"delivery": "local_direct_play", "transcode": false, "cluster_routing": false, "grant_lifetime_seconds": 0, "state": "unsupported", "revision": siloRevision, "allowed": false},
	"/api/v2/settings/contract/capabilities": {
		"api_version": 0, "manifest_revision": 0, "contract_etag": "", "definition_count": 0,
		"scopes": []any{}, "client_families": []any{}, "supports_batched_effective": false,
		"supports_idempotent_writes": false, "supports_atomic_shortcuts": false,
		"supports_device_rename": false, "supports_overlay_images": false,
		"state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/events/capabilities": {
		"schema_version": 1, "subscribe_frame": false, "declared_channels": false,
		"subscribe_grace_period_seconds": 0, "max_requested_channels": 0, "channels": []any{},
		"state": "unsupported", "revision": siloRevision, "allowed": false,
	},
	"/api/v2/settings/overlay-config": {"enabled": false, "quick_actions_enabled": false, "quick_actions_default": "both", "images": []any{}, "image_uploads_available": false},
	"/api/v2/theme/branding-extra":    {"state": "unsupported", "revision": siloRevision, "allowed": false},
}
