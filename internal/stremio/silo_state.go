package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// siloState keeps what a Silo viewer expects to remember between launches:
// resume points and watched marks, favorites, the watchlist, and a small card
// cache so Continue Watching renders without another metadata lookup.
type siloState struct {
	mu   sync.Mutex
	path string
	Data siloStateData
}

const (
	siloMaxViewerListItems = 2000
	siloMaxFailedItems     = 500
)

type siloStateData struct {
	Progress      map[string]map[string]*siloProgressEntry `json:"progress"`
	Favorites     map[string]map[string]string             `json:"favorites"`
	Watchlist     map[string]map[string]string             `json:"watchlist"`
	Cards         map[string]map[string]any                `json:"cards"`
	Failed        map[string]map[string]string             `json:"failed"`
	RevokedBefore map[string]int64                         `json:"revoked_before,omitempty"`
}

type siloProgressEntry struct {
	Position  float64 `json:"position"`
	Duration  float64 `json:"duration"`
	Played    bool    `json:"played"`
	UpdatedAt string  `json:"updated_at"`
}

func newSiloState(path string) *siloState {
	state := &siloState{path: path}
	state.Data = siloStateData{
		Progress:      map[string]map[string]*siloProgressEntry{},
		Favorites:     map[string]map[string]string{},
		Watchlist:     map[string]map[string]string{},
		Cards:         map[string]map[string]any{},
		Failed:        map[string]map[string]string{},
		RevokedBefore: map[string]int64{},
	}
	if path == "" {
		return state
	}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		var loaded siloStateData
		if json.Unmarshal(raw, &loaded) == nil {
			if loaded.Progress != nil {
				state.Data.Progress = loaded.Progress
			}
			if loaded.Favorites != nil {
				state.Data.Favorites = loaded.Favorites
			}
			if loaded.Watchlist != nil {
				state.Data.Watchlist = loaded.Watchlist
			}
			if loaded.Cards != nil {
				state.Data.Cards = loaded.Cards
			}
			if loaded.Failed != nil {
				state.Data.Failed = loaded.Failed
			}
			if loaded.RevokedBefore != nil {
				state.Data.RevokedBefore = loaded.RevokedBefore
			}
		}
	}
	return state
}

func (s *siloState) saveLocked() {
	if s.path == "" {
		return
	}
	raw, err := json.MarshalIndent(s.Data, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	_ = writeFileAtomic(s.path, raw, 0o600)
}

func (s *siloServer) revokedBefore(viewerKey string) int64 {
	if s.state == nil || viewerKey == "" {
		return 0
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	return s.state.Data.RevokedBefore[viewerKey]
}

func (s *siloServer) revokeViewerTokens(viewerKey string) {
	if s.state == nil || viewerKey == "" {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if s.state.Data.RevokedBefore == nil {
		s.state.Data.RevokedBefore = map[string]int64{}
	}
	s.state.Data.RevokedBefore[viewerKey] = time.Now().UnixNano()
	s.state.saveLocked()
}

func (s *siloServer) progressEntry(viewerKey, itemID string) (siloProgressEntry, bool) {
	if s.state == nil {
		return siloProgressEntry{}, false
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	byViewer, ok := s.state.Data.Progress[viewerKey]
	if !ok {
		return siloProgressEntry{}, false
	}
	entry, ok := byViewer[itemID]
	if !ok || entry == nil {
		return siloProgressEntry{}, false
	}
	return *entry, true
}

func (s *siloServer) setProgress(viewerKey, itemID string, position, duration float64, markPlayed *bool) {
	if s.state == nil || itemID == "" {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	byViewer := s.state.Data.Progress[viewerKey]
	if byViewer == nil {
		byViewer = map[string]*siloProgressEntry{}
		s.state.Data.Progress[viewerKey] = byViewer
	}
	entry := byViewer[itemID]
	if entry == nil {
		entry = &siloProgressEntry{}
		byViewer[itemID] = entry
	}
	if duration > 0 {
		entry.Duration = duration
	}
	if position >= 0 {
		entry.Position = position
	}
	if markPlayed != nil {
		entry.Played = *markPlayed
		if *markPlayed {
			entry.Position = 0
		}
	} else if entry.Duration > 0 && entry.Position/entry.Duration >= 0.9 {
		entry.Played = true
		entry.Position = 0
	} else if entry.Position > 1 {
		entry.Played = false
	}
	entry.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if len(byViewer) > siloMaxViewerListItems {
		var oldestID, oldestAt string
		for k, e := range byViewer {
			if k == itemID {
				continue
			}
			if e == nil {
				delete(byViewer, k)
				continue
			}
			if oldestID == "" || e.UpdatedAt < oldestAt {
				oldestID, oldestAt = k, e.UpdatedAt
			}
		}
		if len(byViewer) > siloMaxViewerListItems && oldestID != "" {
			delete(byViewer, oldestID)
		}
	}
	s.state.saveLocked()
}

func (s *siloServer) failedRelease(itemID, fileID string) bool {
	if s.state == nil || itemID == "" || fileID == "" {
		return false
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	byItem := s.state.Data.Failed[itemID]
	if byItem == nil {
		return false
	}
	at := byItem[fileID]
	if at == "" {
		return false
	}
	when, err := time.Parse(time.RFC3339, at)
	if err != nil || time.Since(when) > 6*time.Hour {
		delete(byItem, fileID)
		if len(byItem) == 0 {
			delete(s.state.Data.Failed, itemID)
		}
		s.state.saveLocked()
		return false
	}
	return true
}

func (s *siloServer) markFailedRelease(itemID, fileID string) {
	if s.state == nil || itemID == "" || fileID == "" {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	now := time.Now().UTC()
	for id, entries := range s.state.Data.Failed {
		for fk, ts := range entries {
			if when, err := time.Parse(time.RFC3339, ts); err != nil || now.Sub(when) > 6*time.Hour {
				delete(entries, fk)
			}
		}
		if len(entries) == 0 {
			delete(s.state.Data.Failed, id)
		}
	}
	if len(s.state.Data.Failed) >= siloMaxFailedItems && s.state.Data.Failed[itemID] == nil {
		for id := range s.state.Data.Failed {
			delete(s.state.Data.Failed, id)
			if len(s.state.Data.Failed) < siloMaxFailedItems {
				break
			}
		}
	}
	byItem := s.state.Data.Failed[itemID]
	if byItem == nil {
		byItem = map[string]string{}
		s.state.Data.Failed[itemID] = byItem
	}
	byItem[fileID] = now.Format(time.RFC3339)
	if len(byItem) > 50 {
		for key := range byItem {
			delete(byItem, key)
			if len(byItem) < 25 {
				break
			}
		}
	}
	s.state.saveLocked()
}

func (s *siloServer) clearFailedRelease(itemID, fileID string) {
	if s.state == nil || itemID == "" || fileID == "" {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if byItem := s.state.Data.Failed[itemID]; byItem != nil {
		if _, ok := byItem[fileID]; ok {
			delete(byItem, fileID)
			if len(byItem) == 0 {
				delete(s.state.Data.Failed, itemID)
			}
			s.state.saveLocked()
		}
	}
}

func (s *siloServer) rememberCard(itemID string, card map[string]any) {
	if s.state == nil || itemID == "" || len(card) == 0 {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if len(s.state.Data.Cards) > 2000 {
		for key := range s.state.Data.Cards {
			delete(s.state.Data.Cards, key)
			if len(s.state.Data.Cards) < 1000 {
				break
			}
		}
	}
	s.state.Data.Cards[itemID] = card
	s.state.saveLocked()
}

func (s *siloServer) cardByID(itemID string) map[string]any {
	if s.state == nil {
		return nil
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	card, ok := s.state.Data.Cards[itemID]
	if !ok || len(card) == 0 {
		return nil
	}
	clone := make(map[string]any, len(card))
	for k, v := range card {
		clone[k] = v
	}
	return clone
}

func (s *siloServer) member(list, viewerKey, itemID string) (string, bool) {
	if s.state == nil {
		return "", false
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	var byViewer map[string]string
	if list == "favorites" {
		byViewer = s.state.Data.Favorites[viewerKey]
	} else {
		byViewer = s.state.Data.Watchlist[viewerKey]
	}
	if byViewer == nil {
		return "", false
	}
	at, ok := byViewer[itemID]
	return at, ok
}

func (s *siloServer) setMember(list, viewerKey, itemID string, add bool) {
	if s.state == nil || itemID == "" {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	var byViewer map[string]string
	if list == "favorites" {
		byViewer = s.state.Data.Favorites[viewerKey]
	} else {
		byViewer = s.state.Data.Watchlist[viewerKey]
	}
	if byViewer == nil {
		byViewer = map[string]string{}
		if list == "favorites" {
			s.state.Data.Favorites[viewerKey] = byViewer
		} else {
			s.state.Data.Watchlist[viewerKey] = byViewer
		}
	}
	if add {
		byViewer[itemID] = time.Now().UTC().Format(time.RFC3339)
		if len(byViewer) > siloMaxViewerListItems {
			var oldestID, oldestAt string
			for k, ts := range byViewer {
				if k == itemID {
					continue
				}
				if oldestID == "" || ts < oldestAt {
					oldestID, oldestAt = k, ts
				}
			}
			if oldestID != "" {
				delete(byViewer, oldestID)
			}
		}
	} else {
		delete(byViewer, itemID)
	}
	s.state.saveLocked()
}

func (s *siloServer) members(list, viewerKey string) map[string]string {
	if s.state == nil {
		return nil
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	var byViewer map[string]string
	if list == "favorites" {
		byViewer = s.state.Data.Favorites[viewerKey]
	} else {
		byViewer = s.state.Data.Watchlist[viewerKey]
	}
	out := make(map[string]string, len(byViewer))
	for k, v := range byViewer {
		out[k] = v
	}
	return out
}

// applyCardState adds the viewer's resume point, played mark and list
// membership to a catalog card.
func (s *siloServer) applyCardState(v Viewer, card map[string]any) map[string]any {
	if card == nil {
		return nil
	}
	itemID := siloString(card["content_id"])
	if itemID == "" {
		return card
	}
	key := siloViewerKey(v)
	progress, hasProgress := s.progressEntry(key, itemID)
	_, favorite := s.member("favorites", key, itemID)
	_, watchlisted := s.member("watchlist", key, itemID)
	played := hasProgress && progress.Played
	card["user_state"] = map[string]any{
		"played": played, "is_favorite": favorite, "in_watchlist": watchlisted, "not_interested": false,
	}
	if hasProgress {
		if progress.Duration > 0 {
			card["duration_seconds"] = progress.Duration
		}
		if !progress.Played && progress.Position > 0 {
			card["position_seconds"] = progress.Position
			card["progress_updated_at"] = progress.UpdatedAt
		}
	}
	return card
}

func (s *siloServer) watchUserData(v Viewer, itemID string) map[string]any {
	progress, ok := s.progressEntry(siloViewerKey(v), itemID)
	played := ok && progress.Played
	position := 0.0
	duration := 0.0
	inProgress := false
	if ok {
		position = progress.Position
		duration = progress.Duration
		inProgress = !progress.Played && position > 1
	}
	watched, unplayed, inProgressCount := 0, 1, 0
	if played {
		watched, unplayed = 1, 0
	}
	if inProgress {
		inProgressCount = 1
	}
	data := map[string]any{
		"watched_count": watched, "unplayed_count": unplayed, "in_progress_count": inProgressCount,
		"played": played, "is_in_progress": inProgress, "position_seconds": position,
	}
	if duration > 0 {
		data["duration_seconds"] = duration
	}
	return data
}

func siloContentIDForRef(ref siloContentRef) string {
	switch ref.Kind {
	case "movie":
		return "movie:" + ref.IMDb
	case "episode":
		return "episode:" + ref.IMDb + ":" + strconv.Itoa(ref.Season) + ":" + strconv.Itoa(ref.Episode)
	case "series":
		if ref.Season > 0 || ref.Episode > 0 {
			return "episode:" + ref.IMDb + ":" + strconv.Itoa(ref.Season) + ":" + strconv.Itoa(ref.Episode)
		}
		return "series:" + ref.IMDb
	case "season":
		return "season:" + ref.IMDb + ":" + strconv.Itoa(ref.Season) + ":0"
	}
	return ""
}
