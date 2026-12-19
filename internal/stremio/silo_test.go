package stremio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
