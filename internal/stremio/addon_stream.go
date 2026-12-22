package stremio

import (
	"net/http"
	"strings"
)

func (a *addon) stream(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSuffix(r.PathValue("id"), ".json")
	id, err := a.tmdb.streamID(r.Context(), r.PathValue("type"), rawID)
	if err != nil {
		logf("stream %s: %v", r.PathValue("id"), err)
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{}})
		return
	}
	t, ok := parseStreamTarget(r.PathValue("type"), id)
	if !ok || !a.kidsAllowedIn(r.Context(), t) {
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{}})
		return
	}
	if card, blocked := a.streamLimitCard(r, t); blocked {
		writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{card}})
		return
	}
	streams, err := a.streamsFor(r.Context(), t)
	if err != nil {
		logf("stream %s: %v", t.stremioID(), err)
		streams = []map[string]any{}
	}
	a.noteKidsList(r.Context(), t, streams, err)
	// The publisher's source is independent of library and indexer availability.
	// Clip the slice before appending so concurrent callers sharing the cached
	// backing array never race.
	if official := officialStreams(t, strings.HasPrefix(strings.ToLower(rawID), tmdbIDPrefix)); len(official) > 0 {
		streams = append(streams[:len(streams):len(streams)], official...)
	}
	writeJSON(w, http.StatusOK, 0, map[string]any{"streams": streams})
}

// kidsAllowed reports whether t may be played. Outside kids mode everything
// may; in kids mode only titles in the kids catalog snapshot, which the
// snapshot generator built from age ratings. A title reached some other way,
// such as Nuvio's TMDB recommendations, gets no streams.
func (a *addon) kidsAllowed(t target) bool {
	if !a.cfg.KidsMode {
		return true
	}
	item, ok := a.currentSnapshot().Lookup(t.IMDb)
	return ok && (item.Type == "" || item.Type == t.Kind)
}

// listIncomplete reports whether t's last stream list left a provider loading.
func (a *addon) listIncomplete(t target) bool {
	return a.usenet.wasIncomplete(t.Kind + ":" + t.stremioID())
}
