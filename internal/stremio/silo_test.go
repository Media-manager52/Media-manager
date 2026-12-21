package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newSiloTestServer(t *testing.T) (*siloServer, Viewer) {
	t.Helper()
	store := newViewerStore(t.TempDir() + "/viewers.json")
	viewer, err := store.add("Tester", "main", nil)
	if err != nil {
		t.Fatalf("add viewer: %v", err)
	}
	a := &addon{cfg: config{AddonToken: strings.Repeat("a", 32), MMOwnerToken: strings.Repeat("b", 32)}}
	return newSiloServer(store, nil, []*addon{a}), viewer
}

func siloTestRequest(t *testing.T, s *siloServer, method, path, token string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestSiloLoginProfilesRefreshAndCapabilities(t *testing.T) {
	s, viewer := newSiloTestServer(t)

	bad := siloTestRequest(t, s, "POST", "/api/v2/auth/login", "", map[string]any{"username": viewer.Name, "password": "wrong"}, nil)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", bad.Code)
	}
	login := siloTestRequest(t, s, "POST", "/api/v2/auth/login", "", map[string]any{"username": viewer.Name, "password": viewer.Token}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d: %s", login.Code, login.Body.String())
	}
	var tokens struct {
		AccessToken  string         `json:"access_token"`
		RefreshToken string         `json:"refresh_token"`
		ExpiresIn    int64          `json:"expires_in"`
		User         map[string]any `json:"user"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.ExpiresIn <= 0 || tokens.User["username"] != viewer.Name {
		t.Fatalf("unexpected token pair: %+v", tokens)
	}

	profiles := siloTestRequest(t, s, "GET", "/api/v2/profiles", tokens.AccessToken, nil, nil)
	if profiles.Code != http.StatusOK {
		t.Fatalf("profiles status = %d", profiles.Code)
	}
	var collection struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(profiles.Body.Bytes(), &collection); err != nil {
		t.Fatal(err)
	}
	if len(collection.Items) != 1 || collection.Items[0]["name"] != viewer.Name || collection.Items[0]["id"] == "" {
		t.Fatalf("unexpected profiles: %s", profiles.Body.String())
	}
	profileID := collection.Items[0]["id"].(string)

	wrongProfile := siloTestRequest(t, s, "GET", "/api/v2/user/libraries", tokens.AccessToken, nil, map[string]string{"X-Profile-Id": "other"})
	if wrongProfile.Code != http.StatusForbidden {
		t.Fatalf("wrong profile status = %d", wrongProfile.Code)
	}
	libs := siloTestRequest(t, s, "GET", "/api/v2/user/libraries", tokens.AccessToken, nil, map[string]string{"X-Profile-Id": profileID})
	if libs.Code != http.StatusOK || !strings.Contains(libs.Body.String(), `"movies"`) || !strings.Contains(libs.Body.String(), `"shows"`) {
		t.Fatalf("libraries: %d %s", libs.Code, libs.Body.String())
	}

	capabilities := siloTestRequest(t, s, "GET", "/api/v2/playback/capabilities", tokens.AccessToken, nil, map[string]string{"X-Profile-Id": profileID})
	if capabilities.Code != http.StatusOK {
		t.Fatalf("playback capabilities status = %d", capabilities.Code)
	}
	var caps struct {
		State            string   `json:"state"`
		Allowed          bool     `json:"allowed"`
		InstallationID   string   `json:"installation_id"`
		ProtocolVersions []int    `json:"protocol_versions"`
		Features         []string `json:"features"`
	}
	if err := json.Unmarshal(capabilities.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if caps.State != "available" || !caps.Allowed || caps.InstallationID == "" || len(caps.ProtocolVersions) != 1 || caps.ProtocolVersions[0] != 3 {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}
	for _, feature := range []string{"playback_plan_v3", "neutral_playback_v3_contract_v1", "header_authenticated_media_v1", "sequenced_progress_v1"} {
		found := false
		for _, got := range caps.Features {
			if got == feature {
				found = true
			}
		}
		if !found {
			t.Fatalf("capabilities missing %q: %v", feature, caps.Features)
		}
	}

	refresh := siloTestRequest(t, s, "POST", "/api/v2/auth/refresh", "", map[string]any{"refresh_token": tokens.RefreshToken}, nil)
	if refresh.Code != http.StatusOK {
		t.Fatalf("refresh status = %d: %s", refresh.Code, refresh.Body.String())
	}
	var refreshed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(refresh.Body.Bytes(), &refreshed); err != nil {
		t.Fatal(err)
	}
	if refreshed.AccessToken == "" || refreshed.RefreshToken == "" {
		t.Fatalf("refresh returned empty tokens")
	}
	if got := siloTestRequest(t, s, "GET", "/api/v2/account/me", tokens.AccessToken, nil, nil); got.Code != http.StatusOK {
		t.Fatalf("account/me status = %d", got.Code)
	}
	if got := siloTestRequest(t, s, "GET", "/api/v2/account/me", "", nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated account/me status = %d", got.Code)
	}
}

func TestSiloPlanDirectPlayShape(t *testing.T) {
	s, viewer := newSiloTestServer(t)
	file := managedFile{ID: "file-1", SourceRelative: "/movie.mkv", DestinationRelative: "/movie.mkv", SourceSizeBytes: 4_000_000}
	view := siloFileView{
		NumericID: s.registerFile(file, "movie", 0, 0, "tt0133093"),
		File:      file, Container: "mkv", Resolution: "1080p", VideoCodec: "hevc", AudioCodec: "eac3",
		HDR: true, Duration: 3600, Bitrate: 8888, Size: 4_000_000,
		Probe: siloMediaProbe{
			Duration: 3600,
			Video:    []siloProbeTrack{{Index: 0, CodecType: "video", Codec: "hevc", Width: 1920, Height: 1080, ColorTransfer: "smpte2084"}},
			Audio:    []siloProbeTrack{{Index: 1, CodecType: "audio", Codec: "eac3", Channels: 6, Default: true}},
			Subtitle: []siloProbeTrack{{Index: 2, CodecType: "subtitle", Codec: "subrip", Language: "da", Default: true}},
		},
		AudioTracks: []map[string]any{{"codec": "eac3", "default": true}},
		Subtitles:   []map[string]any{{"source": "embedded", "language": "da", "forced": false, "hearing_impaired": false, "codec": "subrip"}},
	}
	session := &siloSession{
		ID: siloUUID(), ViewerKey: siloViewerKey(viewer), ProfileID: siloProfileID(viewer),
		InstallationID: s.installationID(viewer), View: view, Position: 42, AudioPlace: 0,
		SubtitlePlace: 0, HasSubtitle: true, CreatedAt: time.Now(),
	}
	decision := s.buildDecision(session)
	if decision["outcome"] != "playable" || decision["protocol_version"] != 3 {
		t.Fatalf("unexpected decision: %+v", decision)
	}
	plan := decision["playback_plan"].(map[string]any)
	if plan["delivery"] != "original_http" || plan["media_transport"] != "regular" {
		t.Fatalf("unexpected delivery: %+v", plan)
	}
	stream := plan["stream"].(map[string]any)
	if stream["protocol"] != "http_progressive" || stream["url"] != "/api/v2/stream/"+session.ID {
		t.Fatalf("unexpected stream: %+v", stream)
	}
	timeline := plan["timeline"].(map[string]any)
	if timeline["player_start_seconds"] != 42.0 {
		t.Fatalf("player_start_seconds = %v", timeline["player_start_seconds"])
	}
	subtitle := plan["subtitle"].(map[string]any)
	if subtitle["mode"] != "render" {
		t.Fatalf("subtitle mode = %v", subtitle["mode"])
	}
	embedded := subtitle["embedded"].(map[string]any)
	if embedded["stream_index"] != 2 {
		t.Fatalf("embedded stream index = %v", embedded["stream_index"])
	}
	claims := plan["claims"].(map[string]any)
	videoClaims := claims["video"].(map[string]any)
	if videoClaims["hdr10"] != true {
		t.Fatalf("hdr10 claim = %v", videoClaims["hdr10"])
	}
}

func TestSiloSubtitleSupportAndContentIDs(t *testing.T) {
	if !siloSubtitleSupported("mkv", "subrip") || !siloSubtitleSupported("mkv", "hdmv_pgs_subtitle") || !siloSubtitleSupported("mp4", "mov_text") {
		t.Fatal("expected embedded subtitle support for MKV/MP4 codecs")
	}
	if siloSubtitleSupported("webm", "hdmv_pgs_subtitle") || siloSubtitleSupported("mp4", "ass") {
		t.Fatal("unexpected subtitle support")
	}
	ref, ok := parseSiloContentID("episode:tt1526318:2:3")
	if !ok || ref.Kind != "episode" || ref.IMDb != "tt1526318" || ref.Season != 2 || ref.Episode != 3 {
		t.Fatalf("unexpected ref: %+v ok=%v", ref, ok)
	}
	if _, ok := parseSiloContentID("movie:tt0133093"); !ok {
		t.Fatal("movie content id did not parse")
	}
	if _, ok := parseSiloContentID("bogus"); ok {
		t.Fatal("bogus content id parsed")
	}
	if got := normalizeLanguageTag("dan"); got != "da" {
		t.Fatalf("language = %q", got)
	}
}

func TestSiloKidsFailsClosedAndEnforcesTeenAndAdultBoundaries(t *testing.T) {
	store := newViewerStore(t.TempDir() + "/viewers.json")
	kid, err := store.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	teen, err := store.add("Ung", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Without a kids addon configured, kids/teen viewers must fail closed
	// (never fall back to the adult addon).
	adultOnly := &addon{cfg: config{AddonToken: strings.Repeat("a", 32), MMOwnerToken: strings.Repeat("b", 32)}}
	sFailClosed := newSiloServer(store, nil, []*addon{adultOnly})
	if got := sFailClosed.addonFor(kid); got != nil {
		t.Fatal("kids viewer fell back to adult addon")
	}
	if got := sFailClosed.addonFor(teen); got != nil {
		t.Fatal("teen viewer fell back to adult addon")
	}

	// Build a kids addon with both a young-kids row and a teen-only row.
	cfgJSON := `{
		"libraries": [
			{"id": "boern", "name": "Børn", "type": "movie", "rows": [{"id": "boern-film", "name": "Børnefilm", "home": true}]},
			{"id": "unge", "name": "Unge", "type": "movie", "teen": true, "rows": [{"id": "unge-film", "name": "Ungefilm", "home": true}]}
		]
	}`
	cfgPath := filepath.Join(t.TempDir(), "catalogs.json")
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cat, err := loadCatalogSet(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	snap := &catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"boern-film": {{ID: "tt0000101", Type: "movie", Name: "Børnefilm 1"}},
			"unge-film":  {{ID: "tt0000202", Type: "movie", Name: "Ungefilm 1"}},
		},
		byID: map[string]catalogSnapshotItem{
			"tt0000101": {ID: "tt0000101", Type: "movie", Name: "Børnefilm 1"},
			"tt0000202": {ID: "tt0000202", Type: "movie", Name: "Ungefilm 1"},
		},
	}
	mmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/media":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mmSrv.Close)
	metaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"meta":{"id":"tt9999999","type":"movie","name":"Voksenfilm"}}`))
	}))
	t.Cleanup(metaSrv.Close)
	kidsAddon := &addon{
		cfg:      config{KidsMode: true, AddonToken: strings.Repeat("k", 32), MMOwnerToken: strings.Repeat("b", 32)},
		mm:       newMediaManager(mmSrv.URL, "", mmSrv.Client()),
		cinemeta: cinemeta{base: metaSrv.URL, client: metaSrv.Client()},
	}
	kidsAddon.catalogSet.Store(cat)
	kidsAddon.snapshot.Store(snap)

	s := newSiloServer(store, nil, []*addon{adultOnly, kidsAddon})
	kidTok := s.signToken(kid, "access", time.Hour)
	teenTok := s.signToken(teen, "access", time.Hour)

	// Home sections: Børn must not see the Unge row; Unge does see it.
	kidHome := siloTestRequest(t, s, "GET", "/api/v2/home/sections", kidTok, nil, nil)
	if kidHome.Code != http.StatusOK || strings.Contains(kidHome.Body.String(), "tt0000202") || strings.Contains(kidHome.Body.String(), "cat-unge-film") {
		t.Fatalf("Børn home leaked teen row: %d %s", kidHome.Code, kidHome.Body.String())
	}
	teenHome := siloTestRequest(t, s, "GET", "/api/v2/home/sections", teenTok, nil, nil)
	if teenHome.Code != http.StatusOK || !strings.Contains(teenHome.Body.String(), "tt0000202") {
		t.Fatalf("Unge home missing teen row: %d %s", teenHome.Code, teenHome.Body.String())
	}

	// Børn must be denied teen-only and adult titles across item, versions, watch and favorites.
	for _, p := range []string{
		"/api/v2/catalog/items/movie:tt0000202",
		"/api/v2/catalog/items/movie:tt0000202/versions",
		"/api/v2/watch/movie:tt0000202",
		"/api/v2/catalog/items/movie:tt9999999",
		"/api/v2/catalog/items/movie:tt9999999/versions",
		"/api/v2/catalog/series/series:tt9999999/seasons",
		"/api/v2/watch/movie:tt9999999",
	} {
		if got := siloTestRequest(t, s, "GET", p, kidTok, nil, nil); got.Code != http.StatusNotFound {
			t.Fatalf("Børn GET %s = %d, want 404", p, got.Code)
		}
	}
	if got := siloTestRequest(t, s, "PUT", "/api/v2/favorites/movie:tt9999999", kidTok, nil, nil); got.Code != http.StatusNotFound {
		t.Fatalf("Børn favorite adult = %d, want 404", got.Code)
	}
	if got := siloTestRequest(t, s, "PUT", "/api/v2/favorites/movie:tt0000202", kidTok, nil, nil); got.Code != http.StatusNotFound {
		t.Fatalf("Børn favorite teen = %d, want 404", got.Code)
	}
	// Unge is still denied adult titles.
	if got := siloTestRequest(t, s, "GET", "/api/v2/catalog/items/movie:tt9999999", teenTok, nil, nil); got.Code != http.StatusNotFound {
		t.Fatalf("Unge adult item = %d, want 404", got.Code)
	}
	// Børn search must omit teen-only titles.
	kidSearch := siloTestRequest(t, s, "GET", "/api/v2/catalog?q=Ungefilm", kidTok, nil, nil)
	if kidSearch.Code != http.StatusOK || strings.Contains(kidSearch.Body.String(), "tt0000202") {
		t.Fatalf("Børn search leaked teen title: %s", kidSearch.Body.String())
	}
}

func TestSiloLogoutRevokesTokensAndSetsCORS(t *testing.T) {
	s, viewer := newSiloTestServer(t)
	login := siloTestRequest(t, s, "POST", "/api/v2/auth/login", "", map[string]any{"username": viewer.Name, "password": viewer.Token}, nil)
	if login.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing CORS header on login: %v", login.Header())
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	out := siloTestRequest(t, s, "POST", "/api/v2/auth/logout", tokens.AccessToken, nil, nil)
	if out.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", out.Code)
	}
	if got := siloTestRequest(t, s, "GET", "/api/v2/account/me", tokens.AccessToken, nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("revoked access token still accepted: %d", got.Code)
	}
	if got := siloTestRequest(t, s, "POST", "/api/v2/auth/refresh", "", map[string]any{"refresh_token": tokens.RefreshToken}, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("revoked refresh token still accepted: %d", got.Code)
	}
	relogin := siloTestRequest(t, s, "POST", "/api/v2/auth/login", "", map[string]any{"username": viewer.Name, "password": viewer.Token}, nil)
	if relogin.Code != http.StatusOK {
		t.Fatalf("relogin failed: %d", relogin.Code)
	}
}

func TestSiloProgressNullEntryNoDeadlockAndEpisodeContentID(t *testing.T) {
	s, viewer := newSiloTestServer(t)
	key := siloViewerKey(viewer)
	s.state.Data.Progress[key] = map[string]*siloProgressEntry{
		"movie:tt0000001": nil,
		"movie:tt0000002": {Position: 42, Duration: 100, UpdatedAt: "2026-12-21T00:00:00Z"},
	}
	tok := s.signToken(viewer, "access", time.Hour)
	got := siloTestRequest(t, s, "GET", "/api/v2/progress", tok, nil, nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "movie:tt0000002") {
		t.Fatalf("progress list with null entry = %d %s", got.Code, got.Body.String())
	}
	// Verify state lock was properly released by running a second request.
	if again := siloTestRequest(t, s, "GET", "/api/v2/progress", tok, nil, nil); again.Code != http.StatusOK {
		t.Fatalf("second progress list = %d", again.Code)
	}
	file := managedFile{ID: "ep-file-1", SourceRelative: "/ep.mkv", DestinationRelative: "/ep.mkv", SourceSizeBytes: 1000}
	numID := s.registerFile(file, "series", 2, 5, "tt1234567")
	ref, ok := s.lookupFile(numID)
	if !ok || ref.Kind != "episode" {
		t.Fatalf("episode ref = %+v ok=%v", ref, ok)
	}
	if cid := siloContentIDForRef(siloContentRef{Kind: ref.Kind, IMDb: ref.IMDb, Season: ref.Season, Episode: ref.Episode}); cid != "episode:tt1234567:2:5" {
		t.Fatalf("episode content id = %q", cid)
	}
}

func TestSiloStartPositionZeroEmptyStopAndTrackerEnforcement(t *testing.T) {
	dir := t.TempDir()
	payload := bytes.Repeat([]byte("a"), 2<<20)
	mediaFile := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(mediaFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	store := newViewerStore(filepath.Join(dir, "viewers.json"))
	limit := 1
	viewer, err := store.add("Guest", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err = store.update(viewer.Name, nil, nil, nil, &limit, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sizeStr := strconv.Itoa(len(payload))
	mmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/files/file-1":
			_, _ = w.Write([]byte(`{"data":{"id":"file-1","state":"current","origin":"altmount","source_relative":"movie.mkv","destination_relative":"movie.mkv","source_size_bytes":` + sizeStr + `}}`))
		case "/api/v1/files/file-2":
			_, _ = w.Write([]byte(`{"data":{"id":"file-2","state":"current","origin":"altmount","source_relative":"movie.mkv","destination_relative":"movie.mkv","source_size_bytes":` + sizeStr + `}}`))
		case "/api/v1/media":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mmSrv.Close)
	a := &addon{
		cfg:   config{AddonToken: strings.Repeat("a", 32), MMOwnerToken: strings.Repeat("b", 32), AltMountRoot: dir},
		mm:    newMediaManager(mmSrv.URL, "", mmSrv.Client()),
		files: map[string]cachedFile{},
	}
	tracker := newPlaybackTracker("")
	s := newSiloServer(store, tracker, []*addon{a})
	tok := s.signToken(viewer, "access", time.Hour)
	file := managedFile{ID: "file-1", SourceRelative: "movie.mkv", DestinationRelative: "movie.mkv", SourceSizeBytes: int64(len(payload))}
	numID := s.registerFile(file, "movie", 0, 0, "tt0133093")
	file2 := managedFile{ID: "file-2", SourceRelative: "movie.mkv", DestinationRelative: "movie.mkv", SourceSizeBytes: int64(len(payload))}
	numID2 := s.registerFile(file2, "movie", 0, 0, "tt0234215")
	s.setProgress(siloViewerKey(viewer), "movie:tt0133093", 120, 600, nil)

	// Explicit start_position: 0 must start at 0 rather than saved resume point 120.
	startZero := siloTestRequest(t, s, "POST", "/api/v2/playback/start", tok, map[string]any{
		"protocol_version": 3, "file_id": numID, "start_position": 0,
	}, nil)
	if startZero.Code != http.StatusCreated {
		t.Fatalf("start_position=0 status=%d body=%s", startZero.Code, startZero.Body.String())
	}
	var dec map[string]any
	if err := json.Unmarshal(startZero.Body.Bytes(), &dec); err != nil {
		t.Fatal(err)
	}
	plan := dec["playback_plan"].(map[string]any)
	timeline := plan["timeline"].(map[string]any)
	if timeline["player_start_seconds"] != 0.0 {
		t.Fatalf("start_position=0 ignored: got %v", timeline["player_start_seconds"])
	}
	sessID := dec["session_id"].(string)

	// Streaming through GET /api/v2/stream/{id} must register with playbackTracker.
	stream := siloTestRequest(t, s, "GET", "/api/v2/stream/"+sessID, tok, nil, nil)
	if stream.Code != http.StatusOK || stream.Body.Len() != len(payload) {
		t.Fatalf("stream = %d len=%d", stream.Code, stream.Body.Len())
	}
	live, hist := tracker.snapshot()
	if len(live) == 0 && len(hist) == 0 {
		t.Fatal("silo stream bypassed playbackTracker")
	}

	// Second distinct movie while first is live must be rejected with 429 (MaxConcurrentStreams=1).
	start2 := siloTestRequest(t, s, "POST", "/api/v2/playback/start", tok, map[string]any{
		"protocol_version": 3, "file_id": numID2,
	}, nil)
	if start2.Code != http.StatusCreated {
		t.Fatalf("start2 = %d %s", start2.Code, start2.Body.String())
	}
	var dec2 map[string]any
	if err := json.Unmarshal(start2.Body.Bytes(), &dec2); err != nil {
		t.Fatal(err)
	}
	sessID2 := dec2["session_id"].(string)
	if len(live) > 0 {
		over := siloTestRequest(t, s, "GET", "/api/v2/stream/"+sessID2, tok, nil, nil)
		if over.Code != http.StatusTooManyRequests {
			t.Fatalf("concurrent stream limit bypassed: status=%d body=%s", over.Code, over.Body.String())
		}
		// Admin termination must reject subsequent reads with 410 Gone.
		if ok, _ := tracker.terminate(live[0].ID); !ok {
			t.Fatalf("terminate(%q) returned false", live[0].ID)
		}
		killed := siloTestRequest(t, s, "GET", "/api/v2/stream/"+sessID, tok, nil, nil)
		if killed.Code != http.StatusGone {
			t.Fatalf("terminated stream status=%d, want 410", killed.Code)
		}
	}

	// DELETE /api/v2/playback/{id} with an empty body must succeed (not 400).
	stopped := siloTestRequest(t, s, "DELETE", "/api/v2/playback/"+sessID, tok, nil, nil)
	if stopped.Code != http.StatusOK {
		t.Fatalf("empty body stop = %d %s", stopped.Code, stopped.Body.String())
	}

	// Canceled probeFile must never cache a failure in s.probes.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = s.probeFile(ctx, a, file)
	s.mu.Lock()
	cachedProbes := len(s.probes)
	s.mu.Unlock()
	if cachedProbes != 0 {
		t.Fatalf("canceled probeFile cached failure (%d entries)", cachedProbes)
	}
}

func TestSiloCatalogCursorAndAllSeasonEpisodes(t *testing.T) {
	store := newViewerStore(t.TempDir() + "/viewers.json")
	viewer, err := store.add("Tester", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	mmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/media":
			_, _ = w.Write([]byte(`{"data":[{"id":"m1","kind":"movie","title":"One","year":2020,"playable_files":1,"identities":[{"namespace":"imdb","value":"tt0000001","state":"verified"}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mmSrv.Close)
	metaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"meta":{"id":"tt0100001","type":"series","name":"Show","videos":[
			{"season":2,"number":1,"title":"S2E1"},
			{"season":1,"number":2,"title":"S1E2"},
			{"season":1,"number":1,"title":"S1E1"}
		]}}`))
	}))
	t.Cleanup(metaSrv.Close)
	a := &addon{
		cfg:      config{AddonToken: strings.Repeat("a", 32), MMOwnerToken: strings.Repeat("b", 32)},
		mm:       newMediaManager(mmSrv.URL, "", mmSrv.Client()),
		cinemeta: cinemeta{base: metaSrv.URL, client: metaSrv.Client()},
	}
	s := newSiloServer(store, nil, []*addon{a})
	tok := s.signToken(viewer, "access", time.Hour)

	// Cursor past end must return empty page with has_more=false, not loop to page 1.
	past := siloTestRequest(t, s, "GET", "/api/v2/catalog?cursor=99", tok, nil, nil)
	if past.Code != http.StatusOK {
		t.Fatalf("past cursor = %d", past.Code)
	}
	var page struct {
		Items []any `json:"items"`
		Page  struct {
			HasMore bool `json:"has_more"`
		} `json:"page"`
	}
	if err := json.Unmarshal(past.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 || page.Page.HasMore {
		t.Fatalf("past cursor looped: items=%d has_more=%v", len(page.Items), page.Page.HasMore)
	}

	// Omitting season_number must return all seasons sorted by (season, episode).
	eps := siloTestRequest(t, s, "GET", "/api/v2/catalog/items/series:tt0100001/episodes", tok, nil, nil)
	if eps.Code != http.StatusOK {
		t.Fatalf("episodes = %d %s", eps.Code, eps.Body.String())
	}
	var epResp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(eps.Body.Bytes(), &epResp); err != nil {
		t.Fatal(err)
	}
	if len(epResp.Items) != 3 || epResp.Items[0]["title"] != "S1E1" || epResp.Items[1]["title"] != "S1E2" || epResp.Items[2]["title"] != "S2E1" {
		t.Fatalf("unexpected episodes order: %+v", epResp.Items)
	}
	// episode=0 must not match episode 1.
	if got := siloTestRequest(t, s, "GET", "/api/v2/catalog/items/episode:tt0100001:1:0", tok, nil, nil); got.Code != http.StatusNotFound {
		t.Fatalf("episode 0 matched: %d %s", got.Code, got.Body.String())
	}
}
