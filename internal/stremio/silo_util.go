package stremio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func siloViewerKey(v Viewer) string {
	if strings.TrimSpace(v.ID) != "" {
		return v.ID
	}
	return "name:" + strings.ToLower(strings.TrimSpace(v.Name))
}

func siloTokenFingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

func siloAccountID(v Viewer) string {
	sum := sha256.Sum256([]byte("media-manager-silo-account|" + siloViewerKey(v)))
	return "u" + hex.EncodeToString(sum[:7])
}

func siloProfileID(v Viewer) string {
	sum := sha256.Sum256([]byte("media-manager-silo-profile|" + siloViewerKey(v)))
	return "p" + hex.EncodeToString(sum[:7])
}

func (s *siloServer) installationID(v Viewer) string {
	sum := sha256.Sum256([]byte("media-manager-silo-installation|" + s.serverID + "|" + siloViewerKey(v)))
	return "i" + hex.EncodeToString(sum[:10])
}

// addonFor picks the profile addon (main or kids/teen) that already enforces
// the viewer's catalog and kids restrictions. Fails closed when the required
// profile is not configured so a kids/teen viewer never lands on the adult addon.
func (s *siloServer) addonFor(v Viewer) *addon {
	wantKids := addonProfile(v.Profile) == "kids"
	for _, a := range s.profiles {
		if a != nil && a.cfg.KidsMode == wantKids {
			return a
		}
	}
	return nil
}

func (s *siloServer) teenSets(a *addon, v Viewer) (rows, only map[string]bool) {
	if a == nil || !a.cfg.KidsMode || !v.noTeen() {
		return nil, nil
	}
	tf := s.teens[a]
	if tf == nil {
		return nil, nil
	}
	rows, _, only = tf.sets()
	return rows, only
}

func (s *siloServer) resolveSiloIMDb(ctx context.Context, a *addon, kind, rawID string) string {
	rawID = strings.TrimSpace(rawID)
	if !strings.HasPrefix(rawID, "tmdb:") || a == nil || a.tmdb == nil {
		return rawID
	}
	mediaKind := "movie"
	if kind == "series" || kind == "episode" || kind == "season" {
		mediaKind = "series"
	}
	resolved, err := a.tmdb.streamID(ctx, mediaKind, rawID)
	if err != nil || resolved == "" {
		return rawID
	}
	return resolved
}

// siloTitleAllowed enforces both kidsAllowed and the Børn (noTeen) boundary
// before any metadata, file version, state write or playback lookup.
func (s *siloServer) siloTitleAllowed(ctx context.Context, a *addon, v Viewer, kind, rawID string) (string, bool) {
	if a == nil || strings.TrimSpace(rawID) == "" {
		return "", false
	}
	mediaKind := "movie"
	if kind == "series" || kind == "episode" || kind == "season" {
		mediaKind = "series"
	}
	resolved := s.resolveSiloIMDb(ctx, a, mediaKind, rawID)
	if !a.cfg.KidsMode {
		return resolved, true
	}
	if !strings.HasPrefix(resolved, "tt") {
		return "", false
	}
	if !a.kidsAllowed(target{Kind: mediaKind, IMDb: resolved}) {
		return "", false
	}
	if _, only := s.teenSets(a, v); only[resolved] {
		return "", false
	}
	return resolved, true
}

func (s *siloServer) siloContentAllowed(ctx context.Context, a *addon, v Viewer, itemID string) bool {
	ref, ok := parseSiloContentID(itemID)
	if !ok {
		return false
	}
	_, allowed := s.siloTitleAllowed(ctx, a, v, ref.Kind, ref.IMDb)
	return allowed
}

func siloVideoEpisode(video map[string]any) int {
	if ep := siloInt(video["episode"]); ep > 0 {
		return ep
	}
	return siloInt(video["number"])
}

func siloViewerContext(r *http.Request, v Viewer) context.Context {
	return withViewer(r.Context(), requestViewer{
		ID: v.ID, Name: v.Name, Profile: addonProfile(v.Profile), ViewerProfile: v.Profile,
		DolbyVision: v.DolbyVision, Device: v.Device, Language: v.Language,
		MaxConcurrentStreams: v.MaxConcurrentStreams,
	})
}

func sha256Hex(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func siloRandomID(prefix string) string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return prefix + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(buf)
}

func siloUUID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return siloRandomID("s")
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", buf[0:4], buf[4:6], buf[6:8], buf[8:10], buf[10:16])
}

func siloSecureEqual(actual, expected string) bool {
	if actual == "" || expected == "" {
		return false
	}
	a := sha256.Sum256([]byte(actual))
	b := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

func writeSiloJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func siloProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "https://siloserver.org/docs/api/v2/problems/" + code,
		"title":  strings.ReplaceAll(code, "_", " "),
		"status": status,
		"detail": detail,
		"code":   code,
	})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, out any) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err := decoder.Decode(out); err != nil {
		if errors.Is(err, context.Canceled) {
			return false
		}
		siloProblem(w, http.StatusBadRequest, "invalid_request", "The request body is not valid JSON.")
		return false
	}
	return true
}

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, out any) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err := decoder.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		if errors.Is(err, context.Canceled) {
			return false
		}
		siloProblem(w, http.StatusBadRequest, "invalid_request", "The request body is not valid JSON.")
		return false
	}
	return true
}

func siloString(v any) string {
	switch value := v.(type) {
	case string:
		return strings.TrimSpace(value)
	case float64:
		if value == float64(int64(value)) {
			return strconv.FormatInt(int64(value), 10)
		}
		return strconv.FormatFloat(value, 'f', -1, 64)
	case int:
		return strconv.Itoa(value)
	}
	return ""
}

func siloStrings(v any) []string {
	switch values := v.(type) {
	case []any:
		out := []string{}
		for _, value := range values {
			if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case []string:
		return values
	case string:
		if strings.TrimSpace(values) != "" {
			return []string{strings.TrimSpace(values)}
		}
	}
	return []string{}
}

func siloInt(v any) int {
	switch value := v.(type) {
	case float64:
		return int(value)
	case int:
		return value
	case json.Number:
		n, _ := value.Int64()
		return int(n)
	case string:
		n, _ := strconvAtoi(strings.TrimSpace(value))
		return n
	}
	return 0
}

func siloFloat(v any) float64 {
	switch value := v.(type) {
	case float64:
		return value
	case int:
		return float64(value)
	case json.Number:
		f, _ := value.Float64()
		return f
	case string:
		var f float64
		_, _ = fmt.Sscanf(strings.TrimSpace(value), "%f", &f)
		return f
	}
	return 0
}

func strconvAtoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errors.New("invalid")
		}
		n = n*10 + int(r-'0')
	}
	if neg {
		n = -n
	}
	return n, nil
}
