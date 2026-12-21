package stremio

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// siloServer answers the subset of Silo's native API v2 that Silo's iPhone and
// iPad apps need to sign in with a Media Manager viewer, browse the library and
// play its AltMount files directly. It lives beside the Stremio addon because
// the addon already owns the viewer, catalog and file lookups; the Silo routes
// are served on the same listener under /api/v2/.
type siloServer struct {
	viewers  *viewerStore
	tracker  *playbackTracker
	profiles []*addon
	teens    map[*addon]*teenFilter
	key      []byte
	serverID string
	mux      *http.ServeMux
	state    *siloState

	mu       sync.Mutex
	sessions map[string]*siloSession
	files    map[int64]siloFileRef
	probes   map[string]siloProbeCache
}

const (
	siloVersion        = "media-manager-silo-test"
	siloContractDigest = "bc2b31a3c08c5a78b61d21c09b57a2be5f608aeaab1cae01504928fb2f7bada1"
	siloRevision       = "media-manager-silo-1"
)

var (
	siloAccessTTL  = 24 * time.Hour
	siloRefreshTTL = 30 * 24 * time.Hour
)

func newSiloServer(viewers *viewerStore, tracker *playbackTracker, profiles []*addon) *siloServer {
	s := &siloServer{
		viewers:  viewers,
		tracker:  tracker,
		profiles: profiles,
		teens:    map[*addon]*teenFilter{},
		mux:      http.NewServeMux(),
		sessions: map[string]*siloSession{},
		files:    map[int64]siloFileRef{},
		probes:   map[string]siloProbeCache{},
	}
	for _, a := range profiles {
		if a != nil && a.cfg.KidsMode && a.cat() != nil && a.hasTeen() {
			s.teens[a] = newTeenFilter(a, nil)
		}
	}
	if len(profiles) > 0 {
		a := profiles[0]
		s.key = sha256Hex("media-manager-silo-key|" + a.cfg.MMOwnerToken + "|" + a.cfg.AddonToken)
		s.serverID = hex.EncodeToString(sha256Hex("media-manager-silo-server|" + a.cfg.AddonToken))[:24]
		statePath := ""
		if a.cfg.UsenetStateDir != "" {
			statePath = filepath.Join(a.cfg.UsenetStateDir, "silo-state.json")
		}
		s.state = newSiloState(statePath)
	} else {
		s.key = sha256Hex("media-manager-silo-empty")
		s.serverID = hex.EncodeToString(s.key)[:24]
		s.state = newSiloState("")
	}
	s.registerRoutes()
	return s
}

func (s *siloServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Profile-Id")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *siloServer) registerRoutes() {
	s.mux.HandleFunc("GET /api/v2/system/info", s.handleSystemInfo)
	s.mux.HandleFunc("GET /api/v2/system/identity", s.handleSystemIdentity)
	s.mux.HandleFunc("GET /api/v2/system/setup", s.handleSystemSetup)
	s.mux.HandleFunc("GET /api/v2/theme/branding", s.handleBranding)
	s.mux.HandleFunc("GET /api/v2/auth/providers", s.handleAuthProviders)
	s.mux.HandleFunc("POST /api/v2/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/v2/auth/refresh", s.handleRefresh)
	s.mux.HandleFunc("POST /api/v2/auth/logout", s.handleLogout)
	s.mux.HandleFunc("GET /api/v2/account/me", s.authed(s.handleAccountMe))
	s.mux.HandleFunc("GET /api/v2/profiles", s.authed(s.handleProfiles))
	s.mux.HandleFunc("GET /api/v2/profiles/{id}", s.authed(s.handleProfile))
	s.mux.HandleFunc("PATCH /api/v2/profiles/{id}", s.authed(s.handleProfile))
	s.mux.HandleFunc("PUT /api/v2/profiles/{id}", s.authed(s.handleProfile))
	s.mux.HandleFunc("POST /api/v2/profiles/{id}/verify-pin", s.authed(s.handleProfile))

	s.siloCompatRoutes()
	s.siloBrowseRoutes()
	s.siloStateRoutes()
	s.siloPlaybackRoutes()

	s.mux.HandleFunc("/api/v2/", func(w http.ResponseWriter, _ *http.Request) {
		siloProblem(w, http.StatusNotFound, "not_found", "This Silo API endpoint is not available on Media Manager.")
	})
}

// ---- auth ----

type siloTokenPayload struct {
	Sub  string `json:"sub"`
	FP   string `json:"fp"`
	Kind string `json:"kind"`
	Iat  int64  `json:"iat,omitempty"`
	Exp  int64  `json:"exp"`
}

func (s *siloServer) signToken(v Viewer, kind string, ttl time.Duration) string {
	now := time.Now()
	payload := siloTokenPayload{
		Sub:  siloViewerKey(v),
		FP:   siloTokenFingerprint(v.Token),
		Kind: kind,
		Iat:  now.UnixNano(),
		Exp:  now.Add(ttl).Unix(),
	}
	raw, _ := json.Marshal(payload)
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("mm1." + body))
	return "mm1." + body + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *siloServer) parseToken(token, wantKind string) (Viewer, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "mm1" {
		return Viewer{}, false
	}
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	expected := mac.Sum(nil)
	got, err := hex.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(got, expected) != 1 {
		return Viewer{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Viewer{}, false
	}
	var payload siloTokenPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Viewer{}, false
	}
	if payload.Kind != wantKind || time.Now().Unix() >= payload.Exp {
		return Viewer{}, false
	}
	if revoked := s.revokedBefore(payload.Sub); revoked > 0 && payload.Iat <= revoked {
		return Viewer{}, false
	}
	v, ok := s.viewerByKey(payload.Sub)
	if !ok || v.expired(time.Now()) || siloTokenFingerprint(v.Token) != payload.FP {
		return Viewer{}, false
	}
	return v, true
}

func (s *siloServer) viewerByKey(key string) (Viewer, bool) {
	if s.viewers == nil || key == "" {
		return Viewer{}, false
	}
	for _, v := range s.viewers.list() {
		if siloViewerKey(v) == key {
			return v, true
		}
	}
	return Viewer{}, false
}

func (s *siloServer) bearer(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// authed wraps a handler that needs a signed-in viewer; the profile header, if
// the app sends one, must belong to that viewer.
func (s *siloServer) authed(next func(http.ResponseWriter, *http.Request, Viewer)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.parseToken(s.bearer(r), "access")
		if !ok {
			siloProblem(w, http.StatusUnauthorized, "unauthorized", "Sign in to continue.")
			return
		}
		if pid := strings.TrimSpace(r.Header.Get("X-Profile-Id")); pid != "" && pid != siloProfileID(v) {
			siloProblem(w, http.StatusForbidden, "permission_denied", "That profile is not the account's.")
			return
		}
		next(w, r, v)
	}
}

func (s *siloServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Username)
	var found Viewer
	ok := false
	if s.viewers != nil {
		for _, v := range s.viewers.list() {
			if strings.EqualFold(strings.TrimSpace(v.Name), name) && !v.expired(time.Now()) {
				found, ok = v, true
				break
			}
		}
	}
	if !ok || !siloSecureEqual(body.Password, found.Token) {
		siloProblem(w, http.StatusUnauthorized, "invalid_credentials", "Wrong username or password.")
		return
	}
	writeSiloJSON(w, http.StatusOK, s.tokenPair(found))
}

func (s *siloServer) tokenPair(v Viewer) map[string]any {
	user := s.accountJSON(v)
	resp := map[string]any{
		"access_token":  s.signToken(v, "access", siloAccessTTL),
		"refresh_token": s.signToken(v, "refresh", siloRefreshTTL),
		"expires_in":    int64(siloAccessTTL.Seconds()),
		"user":          user,
	}
	if !v.CreatedAt.IsZero() {
		resp["account_created_at"] = v.CreatedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

func (s *siloServer) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	v, ok := s.parseToken(strings.TrimSpace(body.RefreshToken), "refresh")
	if !ok {
		siloProblem(w, http.StatusUnauthorized, "unauthorized", "The session has ended. Sign in again.")
		return
	}
	pair := s.tokenPair(v)
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"access_token":  pair["access_token"],
		"refresh_token": pair["refresh_token"],
		"expires_in":    pair["expires_in"],
	})
}

func (s *siloServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	v, ok := s.parseToken(s.bearer(r), "access")
	if !ok {
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		if r.Body != nil {
			defer r.Body.Close()
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body) == nil && strings.TrimSpace(body.RefreshToken) != "" {
				v, ok = s.parseToken(strings.TrimSpace(body.RefreshToken), "refresh")
			}
		}
	}
	if ok {
		key := siloViewerKey(v)
		s.revokeViewerTokens(key)
		s.mu.Lock()
		for id, sess := range s.sessions {
			if sess.ViewerKey == key {
				delete(s.sessions, id)
			}
		}
		s.mu.Unlock()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *siloServer) handleAccountMe(w http.ResponseWriter, _ *http.Request, v Viewer) {
	writeSiloJSON(w, http.StatusOK, s.accountJSON(v))
}

func (s *siloServer) accountJSON(v Viewer) map[string]any {
	created := ""
	if !v.CreatedAt.IsZero() {
		created = v.CreatedAt.UTC().Format(time.RFC3339)
	}
	resp := map[string]any{
		"id":                       siloAccountID(v),
		"username":                 v.Name,
		"email":                    "",
		"role":                     "user",
		"permissions":              []string{},
		"download_allowed":         false,
		"password_change_required": false,
	}
	if created != "" {
		resp["created_at"] = created
	}
	return resp
}

func (s *siloServer) handleProfiles(w http.ResponseWriter, _ *http.Request, v Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"items":                           []any{s.profileJSON(v)},
		"avatar_upload_enabled":           false,
		"max_advisory_age_supported":      false,
		"require_advisory_age_supported":  false,
		"requests_allowed_supported":      false,
		"farm_avatars_supported":          false,
		"max_profiles":                    1,
		"avatar_upload_enabled_supported": false,
	})
}

func (s *siloServer) handleProfile(w http.ResponseWriter, r *http.Request, v Viewer) {
	if r.PathValue("id") != siloProfileID(v) {
		siloProblem(w, http.StatusNotFound, "not_found", "Profile not found.")
		return
	}
	if r.Method == http.MethodPost {
		// verify-pin: this profile has no PIN, so any verification succeeds.
		writeSiloJSON(w, http.StatusOK, map[string]any{"valid": true})
		return
	}
	if r.Method == http.MethodPatch || r.Method == http.MethodPut {
		var body map[string]any
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	}
	writeSiloJSON(w, http.StatusOK, s.profileJSON(v))
}

func (s *siloServer) profileJSON(v Viewer) map[string]any {
	created := time.Now().UTC().Format(time.RFC3339)
	if !v.CreatedAt.IsZero() {
		created = v.CreatedAt.UTC().Format(time.RFC3339)
	}
	language := "da"
	if v.Profile == "kids" {
		language = "da"
	}
	subtitleLanguage := ""
	if v.Language == "danish_audio" || v.Language == "danish_subtitles" {
		subtitleLanguage = "da"
	}
	return map[string]any{
		"id":                           siloProfileID(v),
		"sync_id":                      nil,
		"name":                         v.Name,
		"has_pin":                      false,
		"is_child":                     v.Profile == "kids",
		"is_primary":                   true,
		"max_content_rating":           "",
		"max_advisory_age":             nil,
		"require_advisory_age":         false,
		"requests_allowed":             false,
		"quality_preference":           "auto",
		"language":                     language,
		"preferred_metadata_language":  language,
		"subtitle_language":            subtitleLanguage,
		"subtitle_mode":                "auto",
		"auto_skip_intro":              false,
		"auto_skip_credits":            false,
		"auto_skip_recap":              false,
		"auto_play_next_preview":       false,
		"show_forced_subtitles":        false,
		"library_restrictions_enabled": false,
		"allowed_library_ids":          []string{},
		"max_playback_quality":         "",
		"created_at":                   created,
		"updated_at":                   created,
		"avatar":                       "",
		"avatar_source":                "none",
	}
}

// ---- helpers shared with the Silo handlers ----
