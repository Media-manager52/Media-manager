package stremio

import (
	"net/http"
)

func (a *addon) usenetPlay(w http.ResponseWriter, r *http.Request) {
	if a.usenet == nil {
		http.NotFound(w, r)
		return
	}
	if !releaseIDPattern.MatchString(r.PathValue("release")) {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("release")
	info := a.usenet.choice(id)
	selectedInfo := info
	if !a.kidsAllowedIn(r.Context(), info.target) {
		http.NotFound(w, r)
		return
	}
	if r.Method == "HEAD" {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		return
	}
	prepared := false
	var prepErr error
	var raw string
	reused := false
	degradedReused := false
	if info.seasonPack {
		raw, reused = a.usenet.packedEpisode(info)
	} else {
		raw, reused = a.usenet.preparedFor(info.title)
		if reused && !a.usenet.validPrepared(raw) {
			// AltMount cleaned up the previously prepared file; evict the
			// stale cache entry and re-prepare cleanly instead of returning 503.
			a.usenet.evictPrepared(info.title)
			raw, reused = "", false
		}
	}
	if reused && info.measured && !measuredUpload(info.measuredPath, raw, info.seasonPack) {
		// The card described its own measured upload; another copy with
		// the same name was prepared meanwhile. Play the one described.
		raw, reused = "", false
	}
	startRange := isStartRange(r.Header.Get("Range"))
	if reused && startRange && a.usenet.sourceUnhealthy(r.Context(), raw) {
		logf("Evicting unhealthy prepared release %s from %s", info.title, info.indexer)
		a.usenet.markUnhealthyChoice(id, raw, info)
		raw, reused, degradedReused = "", false, true
	}
	if reused && startRange {
		// The copy may have become ready after the list was shown, and then
		// nothing on disk ties this choice to its file yet. Without that, a
		// restart in the middle of the film ends it.
		if err := a.usenet.persistReadyChoice(id, raw, info.target, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
	if !reused {
		if degradedReused {
			prepErr = errDeadRelease
		} else {
			raw, prepErr = a.usenet.prepare(r.Context(), id)
			if prepErr == nil && startRange && a.usenet.sourceUnhealthy(r.Context(), raw) {
				logf("Evicting unhealthy prepared release %s from %s", info.title, info.indexer)
				a.usenet.markUnhealthyChoice(id, raw, info)
				raw, prepErr = "", errDeadRelease
			}
		}
		if prepErr == nil {
			prepared = true
			if info.seasonPack {
				a.usenet.rememberPack(info, raw)
			}
		} else if fallback, actual, ok := a.usenet.tryFallback(r.Context(), id, prepErr); ok {
			logf("Usenet release unavailable; using exact-target fallback from %s", actual.indexer)
			raw, info = fallback, actual
			prepared = true
		} else {
			if blockablePrepareError(prepErr) {
				a.usenet.blockRelease(info.healthKey, info.indexer, info.title)
			}
			http.Error(w, prepErr.Error(), http.StatusServiceUnavailable)
			return
		}
	}
	if !reused {
		if prepErr == nil {
			a.usenet.markReleaseHealthy(info.healthKey)
		} else if blockablePrepareError(prepErr) {
			a.usenet.blockRelease(selectedInfo.healthKey, selectedInfo.indexer, selectedInfo.title)
		}
	}
	prepareOnly := r.Header.Get(prepareOnlyHeader) == "1"
	if !prepareOnly {
		a.usenet.recordPlayback(info)
	}
	if !a.usenet.validPreparedSyntax(raw) {
		http.Error(w, "Kilden kan ikke afspilles lige nu. Vælg en anden kilde.", http.StatusServiceUnavailable)
		return
	}
	if prepared && !info.seasonPack {
		a.usenet.rememberPrepared(raw, info.title)
	}
	if prepareOnly {
		// A client (the Kodi add-on) prepares before its player starts. That
		// is not a playback yet, so nothing is recorded and nothing is sent.
		if !a.preparedReadable(r.Context(), raw) {
			http.Error(w, preparedUnreadable, http.StatusBadGateway)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The prepared file is read straight from the read-only AltMount mount;
	// this addon has no AltMount credential to stream it any other way.
	if !a.servePreparedFromMount(w, r, raw) {
		http.Error(w, preparedUnreadable, http.StatusBadGateway)
	}
}

// prepareOnlyHeader asks GET /usenet/{release} to prepare the release and
// answer 204 without recording a playback or sending the file.
const prepareOnlyHeader = "X-MM-Prepare"

const preparedUnreadable = "Filen kan endnu ikke læses fra AltMount. Prøv igen om lidt."

// preparedErrorMessage turns older stored English preparation errors into Danish.
func preparedErrorMessage(message string) string {
	switch message {
	case "The indexer could not deliver this release. Try another source.", "The indexer could not deliver this release":
		return "Indexeren kunne ikke levere udgivelsen. Vælg en anden kilde."
	case "Preparation was interrupted. Refresh releases before retrying.":
		return "Klargøringen blev afbrudt. Opdatér listen og prøv igen."
	case "Stream is not readable on the AltMount mount yet. Try again shortly.":
		return preparedUnreadable
	case "Could not persist stream state":
		return "Kunne ikke gemme afspilningen. Prøv igen."
	case "could not persist preparation intent":
		return "Kunne ikke gemme klargøringen. Prøv igen."
	}
	return message
}
