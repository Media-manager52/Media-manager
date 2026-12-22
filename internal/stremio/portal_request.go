package stremio

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// portalNow is the clock behind Min side; tests pin it to stay date-independent.
var portalNow = time.Now

// deviceHint explains in plain Danish what the saved screen choice changes.
func deviceHint(device string) string {
	switch device {
	case Device4K:
		return "Vi vælger 4K-versioner først."
	case DeviceHD:
		return "Vi vælger 1080p-versioner der starter hurtigere."
	case DeviceMobile:
		return "Vi vælger mindre HD-versioner der starter hurtigere."
	default:
		return "Vi følger profilens normale rækkefølge."
	}
}

// dolbyVisionHint explains what the saved Dolby Vision choice changes.
func dolbyVisionHint(choice string) string {
	switch choice {
	case DolbyVisionYes:
		return "Dolby Vision-filer vises som alle andre."
	case DolbyVisionNo:
		return "Filer, der kun virker på Dolby Vision-tv, skjules, når der er andre valg."
	default:
		return "Filer, der kun virker på Dolby Vision-tv, får en advarsel."
	}
}

// servePortal answers <base>/<personal token>/min-side for one person.
func servePortal(w http.ResponseWriter, r *http.Request, viewers *viewerStore, tracker *playbackTracker, viewer Viewer, profile *addon, token string) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		// The page posts to itself; refuse posts from any other site.
		if !samePortalOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	saved, failed := "", ""
	if r.Method == http.MethodPost && profile != nil && !profile.minSide.allow(token) {
		failed = "Du har sendt mange ændringer. Prøv igen om lidt."
	} else if r.Method == http.MethodPost && r.PostFormValue("action") == "report" {
		var status int
		saved, failed, status = portalReport(r, viewers, tracker, viewer, profile)
		if status != 0 {
			http.Error(w, failed, status)
			return
		}
	} else if r.Method == http.MethodPost && r.PostFormValue("action") == "stream_stop" {
		id := strings.TrimSpace(r.PostFormValue("session"))
		found := false
		if tracker != nil && id != "" {
			found, _ = tracker.terminateOwn(viewer, id)
		}
		if !found {
			http.Error(w, "Den afspilning kunne ikke findes.", http.StatusNotFound)
			return
		}
		saved = "Streamen er stoppet."
	} else if r.Method == http.MethodPost && strings.HasPrefix(r.PostFormValue("action"), "watch_") {
		var status int
		saved, failed, status = portalWatchlistChange(r, profile, viewer)
		if status != 0 {
			http.Error(w, failed, status)
			return
		}
	} else if r.Method == http.MethodPost {
		var device, dolbyVision, language *string
		if r.PostForm.Has("device") {
			value := r.PostFormValue("device")
			device = &value
		}
		if r.PostForm.Has("dolby_vision") {
			value := r.PostFormValue("dolby_vision")
			dolbyVision = &value
		}
		if r.PostForm.Has("language") {
			value := r.PostFormValue("language")
			language = &value
		}
		valid := true
		if device != nil && !ValidDevice(*device) {
			valid = false
		}
		if dolbyVision != nil && !ValidDolbyVision(*dolbyVision) {
			valid = false
		}
		if language != nil && !ValidLanguage(*language) {
			valid = false
		}
		if !valid {
			failed = "Det valg findes ikke. Prøv igen."
		} else if updated, err := viewers.update(viewer.Name, nil, dolbyVision, device, nil, nil, nil, language); err != nil {
			failed = "Det kunne ikke gemmes lige nu. Prøv igen om lidt."
		} else {
			viewer, saved = updated, "Gemt. Det gælder fra næste gang, du vælger noget at se."
		}
	}
	base := strings.TrimRight(profile.cfg.PublicBaseURL, "/") + "/" + token
	manifest := base + "/manifest.json"
	view := portalView{
		Name: viewer.Name, Profile: portalProfileNames[viewer.Profile], ManifestURL: manifest, PortalURL: base + "/" + portalSegment,
		StremioURL: template.URL("stremio://" + strings.TrimPrefix(strings.TrimPrefix(manifest, "https://"), "http://")),
		QR:         qrSVG(manifest), Device: viewer.Device, DolbyVision: viewer.DolbyVision, Language: viewer.Language,
		DeviceHint: deviceHint(viewer.Device), DolbyVisionHint: dolbyVisionHint(viewer.DolbyVision), LanguageHint: languageHint(viewer.Language),
		Saved: saved, Error: failed, Devices: portalDevices, DolbyVisionChoices: portalDolbyVision, Languages: portalLanguages, MaxStreams: viewer.MaxConcurrentStreams,
		HistoryDays: portalHistoryDays,
	}
	if viewer.ExpiresAt != nil {
		at := viewer.ExpiresAt.In(copenhagen)
		view.Ends = fmt.Sprintf("%d. %s kl. %02d:%02d", at.Day(), danishMonths[at.Month()-1], at.Hour(), at.Minute())
	}
	if profile.cat() != nil {
		view.CollectionsURL = base + "/collections.json"
	}
	now := portalNow()
	activeStreams := 0
	if tracker != nil {
		watched := profile.watchedBy(tracker, viewer)
		view.Week = portalWeekSummary(watched, viewer, now)
		view.Watches = portalWatches(watched, viewer, now)
		view.Continue = portalContinueItems(watched, viewer, now)
		view.History = portalHistoryView(watched, viewer, now)
		view.Streams = portalStreams(watched, viewer, now)
		activeStreams = len(view.Streams)
	} else {
		view.History = &portalHistory{Error: "Kunne ikke hente din historik lige nu. Prøv igen om lidt."}
	}
	if viewer.MaxConcurrentStreams > 0 {
		view.StreamUsage = fmt.Sprintf("%d af %d i brug", activeStreams, viewer.MaxConcurrentStreams)
	}
	if profile.watchlist != nil {
		view.CanList = true
		view.Query = strings.TrimSpace(r.FormValue("q"))
		view.List, view.Results = portalWatchlist(r.Context(), profile, viewer, view.Query)
	}
	if viewers.support != nil {
		view.CanReport, view.Categories = true, supportCategories
		view.Cases = portalCases(r.Context(), viewers.support, viewer)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+portalScriptHash+"'; style-src 'unsafe-inline'; img-src 'self' https:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	_ = portalPage.Execute(w, view)
}

// samePortalOrigin accepts a form post only when the browser says it came
// from this page's own host.
func samePortalOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && ref.Host != "" {
			return strings.EqualFold(ref.Host, r.Host)
		}
		// Browsers send Origin on POST; anything without it is no browser form.
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, r.Host)
}
