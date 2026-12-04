package stremio

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// requestPage shows what Media Manager knows about a title and, when nothing
// covers it yet, a button that requests it. Requests are POST-only so link
// previews and prefetchers can never create work.
func (a *addon) requestPage(w http.ResponseWriter, r *http.Request) {
	t, ok := parseTarget(r.PathValue("type"), r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	view := pageView{Target: t, Title: t.IMDb}
	if meta, err := a.cinemeta.Meta(r.Context(), t.Kind, t.IMDb); err == nil {
		view.Title, view.Poster = meta.Name, meta.Poster
		if year := meta.FirstYear(); year > 0 {
			view.Title += " (" + strconv.Itoa(year) + ")"
		}
	}
	status, err := a.status(r.Context(), t)
	if err != nil {
		log.Printf("request page %s: %v", t.stremioID(), err)
		view.Error = "Media Manager could not be reached. Try again in a minute."
	}
	view.Status = status
	if t.Kind == "series" && t.Season == 0 && status.Action != "" {
		view.Error, view.Status.Action = "Specials (season 0) can't be requested from Stremio. Add them in Media Manager instead.", ""
	}
	respond(w, r, view)
}

func (a *addon) submitRequest(w http.ResponseWriter, r *http.Request) {
	t, ok := parseTarget(r.PathValue("type"), r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	view := pageView{Target: t, Title: t.IMDb, Submitted: true}
	message, err := a.request(r.Context(), t)
	if err != nil {
		log.Printf("request %s: %v", t.stremioID(), err)
		view.Error = err.Error()
	} else {
		view.Message = message
	}
	if status, statusErr := a.status(r.Context(), t); statusErr == nil {
		view.Status = status
		view.Status.Action = "" // never offer a second submit on the result page
	}
	respond(w, r, view)
}

// request runs one serialized request for a target. It re-reads Media Manager
// first, so a double tap or a stale page cannot create the same work twice.
func (a *addon) request(ctx context.Context, t target) (string, error) {
	key := t.IMDb
	if t.Kind == "series" {
		key += ":" + strconv.Itoa(t.Season)
	}
	lock, _ := a.requestLocks.LoadOrStore(key, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	a.mm.InvalidateLibrary()
	status, err := a.status(ctx, t)
	if err != nil {
		return "", errors.New("Media Manager could not be reached; nothing was requested")
	}
	if t.Kind == "series" && t.Season == 0 && status.Action != "" {
		return "", errors.New("specials (season 0) can't be requested from Stremio")
	}
	switch status.Action {
	case "":
		return "Media Manager already has this. Nothing new was requested.", nil
	case "new_movie_workflow":
		if err := a.mm.CreateWorkflow(ctx, status.Existing.ID, map[string]any{"search_immediately": true}); err != nil {
			return "", fmt.Errorf("Media Manager refused the request: %w", err)
		}
		return "Requested. Media Manager is searching for this movie now.", nil
	case "add_season":
		tmdb, err := strconv.ParseInt(status.Existing.identity("tmdb"), 10, 64)
		if err != nil || tmdb <= 0 {
			return "", errors.New("this series has no verified TMDB ID in Media Manager; add the season from the Media Manager UI")
		}
		detail, err := a.mm.Discovery(ctx, "series", tmdb, t.Season)
		if err != nil {
			return "", fmt.Errorf("could not load the season from Seerr: %w", err)
		}
		season, err := seasonInput(detail, t.Season)
		if err != nil {
			return "", err
		}
		if err := a.mm.CreateWorkflow(ctx, status.Existing.ID, map[string]any{"season": season}); err != nil {
			return "", fmt.Errorf("Media Manager refused the request: %w", err)
		}
		return fmt.Sprintf("Requested season %d. Media Manager is searching for it now.", t.Season), nil
	case "create_media":
		input, err := a.createInput(ctx, t)
		if err != nil {
			return "", err
		}
		if err := a.mm.CreateMedia(ctx, input); err != nil {
			return "", fmt.Errorf("Media Manager refused the request: %w", err)
		}
		if t.Kind == "series" {
			return fmt.Sprintf("Requested season %d. Media Manager is searching for it now.", t.Season), nil
		}
		return "Requested. Media Manager is searching for this movie now.", nil
	}
	return "", fmt.Errorf("unknown request action %q", status.Action)
}

// createInput builds the same body the owner UI sends after a verified Seerr
// metadata lookup, and refuses if TMDB's IMDb ID disagrees with Stremio's.
func (a *addon) createInput(ctx context.Context, t target) (map[string]any, error) {
	meta, err := a.cinemeta.Meta(ctx, t.Kind, t.IMDb)
	if err != nil {
		return nil, fmt.Errorf("could not identify %s: %w", t.IMDb, err)
	}
	detail, err := a.resolveDiscovery(ctx, t, meta)
	if err != nil {
		return nil, err
	}
	identities := make([]identity, 0, len(detail.Identities)+1)
	imdbSeen := false
	for _, id := range detail.Identities {
		if id.Namespace == "imdb" {
			if id.Value != t.IMDb {
				return nil, fmt.Errorf("TMDB %d belongs to %s, not %s; request it from the Media Manager UI instead", detail.TMDBID, id.Value, t.IMDb)
			}
			imdbSeen = true
		}
		id.State = "verified"
		if id.Source == "" {
			id.Source = "seerr_metadata"
		}
		identities = append(identities, id)
	}
	if !imdbSeen {
		identities = append(identities, identity{Namespace: "imdb", Value: t.IMDb, State: "verified", Source: "stremio_cinemeta"})
	}
	year := detail.Year
	if year == 0 {
		year = meta.FirstYear()
	}
	if year == 0 {
		return nil, errors.New("no release year is known yet, so Media Manager can't search for it")
	}
	title := detail.Title
	if title == "" {
		title = meta.Name
	}
	input := map[string]any{"kind": t.Kind, "title": title, "year": year, "identities": identities, "search_immediately": true}
	if len(detail.Metadata) > 0 && string(detail.Metadata) != "null" {
		input["metadata"] = detail.Metadata
	}
	if t.Kind == "series" {
		season, err := seasonInput(detail, t.Season)
		if err != nil {
			return nil, err
		}
		input["seasons"] = []map[string]any{season}
	}
	return input, nil
}

// resolveDiscovery finds the TMDB entry for an IMDb ID: Cinemeta's TMDB ID
// first, then a title search whose detail must carry the same IMDb ID.
func (a *addon) resolveDiscovery(ctx context.Context, t target, meta cinemetaMeta) (discoveryDetail, error) {
	if meta.MovieDBID > 0 {
		detail, err := a.mm.Discovery(ctx, t.Kind, meta.MovieDBID, t.Season)
		if err != nil {
			return detail, fmt.Errorf("could not load TMDB %d through Seerr: %w", meta.MovieDBID, err)
		}
		return detail, nil
	}
	results, err := a.mm.Search(ctx, meta.Name)
	if err != nil {
		return discoveryDetail{}, fmt.Errorf("could not search Seerr for %q: %w", meta.Name, err)
	}
	checked := 0
	for _, result := range results {
		if result.MediaType != discoveryKind(t.Kind) || checked == 5 {
			continue
		}
		checked++
		detail, err := a.mm.Discovery(ctx, t.Kind, result.ID, t.Season)
		if err != nil {
			continue
		}
		for _, id := range detail.Identities {
			if id.Namespace == "imdb" && id.Value == t.IMDb {
				return detail, nil
			}
		}
	}
	return discoveryDetail{}, fmt.Errorf("no TMDB entry for %s (%s) was found through Seerr; add it from the Media Manager UI", meta.Name, t.IMDb)
}

func seasonInput(detail discoveryDetail, number int) (map[string]any, error) {
	if number < 1 {
		return nil, errors.New("specials (season 0) can't be requested from Stremio")
	}
	if detail.Season == nil || detail.Season.Number != number || len(detail.Season.Episodes) == 0 {
		return nil, fmt.Errorf("Seerr returned no episode list for season %d", number)
	}
	episodes := make([]map[string]any, 0, len(detail.Season.Episodes))
	for _, episode := range detail.Season.Episodes {
		episodes = append(episodes, map[string]any{"number": episode.Number, "provider_episode_id": episode.ProviderID, "title": episode.Title, "air_date": episode.AirDate})
	}
	return map[string]any{"number": number, "monitored": true, "search_immediately": true, "prefer_season_pack": true, "episodes": episodes}, nil
}

type pageView struct {
	Target    target
	Title     string
	Poster    string
	Status    itemStatus
	Submitted bool
	Message   string
	Error     string
}

// respond renders the request page, or the same facts as JSON for clients
// that ask for it (the Kodi add-on sends Accept: application/json).
func respond(w http.ResponseWriter, r *http.Request, view pageView) {
	if !strings.Contains(r.Header.Get("Accept"), "application/json") {
		renderPage(w, http.StatusOK, view)
		return
	}
	writeJSON(w, http.StatusOK, 0, map[string]any{
		"title":      view.Title,
		"poster":     view.Poster,
		"subject":    view.Status.Subject,
		"available":  len(view.Status.Files) > 0,
		"summary":    view.Status.Summary,
		"canRequest": view.Status.Action != "" && !view.Submitted,
		"submitted":  view.Submitted,
		"message":    view.Message,
		"error":      view.Error,
	})
}

func renderPage(w http.ResponseWriter, code int, view pageView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src https:; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(code)
	if err := pageTemplate.Execute(w, view); err != nil {
		log.Printf("render request page: %v", err)
	}
}

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><meta name="robots" content="noindex">
<title>{{.Title}} · Media Manager</title>
<style>
:root{color-scheme:light dark;--bg:#f6f6f4;--card:#fff;--fg:#1d1d1b;--muted:#6b6b66;--line:#e2e2dc;--accent:#5b4bdb;--ok:#1f7a4d;--warn:#9a5b00;--err:#b42318}
@media (prefers-color-scheme:dark){:root{--bg:#121211;--card:#1c1c1a;--fg:#f0f0ec;--muted:#a3a39c;--line:#2e2e2b;--accent:#8f83ff;--ok:#5fcf98;--warn:#f0b35a;--err:#ff8a7a}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
main{max-width:560px;margin:0 auto;padding:32px 16px}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:20px;display:grid;grid-template-columns:96px 1fr;gap:18px}
.card.noposter{grid-template-columns:1fr}img{width:96px;border-radius:8px;aspect-ratio:2/3;object-fit:cover}
h1{font-size:20px;margin:0 0 4px}.sub{color:var(--muted);font-size:14px;margin:0 0 14px}
.note{padding:10px 12px;border-radius:10px;border:1px solid var(--line);font-size:14px;margin:0 0 14px}
.ok{color:var(--ok)}.warn{color:var(--warn)}.err{color:var(--err)}
button{font:inherit;font-weight:600;background:var(--accent);color:#fff;border:0;border-radius:10px;padding:12px 18px;width:100%;cursor:pointer}
p.small{color:var(--muted);font-size:13px;margin:12px 0 0}
</style></head><body><main>
<div class="card{{if not .Poster}} noposter{{end}}">
{{if .Poster}}<img src="{{.Poster}}" alt="">{{end}}
<div>
<h1>{{.Title}}</h1>
<p class="sub">{{if eq .Target.Kind "series"}}Season {{.Target.Season}}, episode {{.Target.Episode}}{{else}}Movie{{end}} · {{.Target.IMDb}}</p>
{{if .Message}}<p class="note ok">{{.Message}}</p>{{end}}
{{if .Error}}<p class="note err">{{.Error}}</p>{{end}}
{{if .Status.Files}}<p class="note ok">Available. Go back to Stremio and pick the Media Manager stream.</p>
{{else if .Status.Summary}}<p class="note warn">{{.Status.Summary}}</p>{{end}}
{{if and .Status.Action (not .Submitted)}}
<form method="post"><button type="submit">Request {{.Status.Subject}}</button></form>
<p class="small">Media Manager searches your indexers, sends one release to AltMount, verifies it and publishes it to Plex. It shows up in Stremio once it's verified.</p>
{{else if not .Status.Action}}{{if not .Status.Files}}{{if not .Status.Summary}}{{if not .Message}}{{if not .Error}}<p class="note">Media Manager already has this.</p>{{end}}{{end}}{{end}}{{end}}{{end}}
</div></div></main></body></html>`))
