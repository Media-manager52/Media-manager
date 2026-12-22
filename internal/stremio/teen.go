package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

// noTeenSegment is the path segment after the kids token that leaves out the
// teen section ("Unge"): a profile for the youngest installs
// <base>/<token>/uden-unge/manifest.json instead of <base>/<token>/manifest.json.
// Everything else stays the same addon, with the same history and settings.
const noTeenSegment = "uden-unge"

// teenExclusions carries the titles that only the teen section has. It lets the
// metadata worker skip cards removed before display, keeps a row with nothing
// but such cards out of the manifest, and stops their files.
type teenExclusions struct{}

// kidsAllowedIn is kidsAllowed for one request: Børn also does without the
// titles that only the teen section has.
func (a *addon) kidsAllowedIn(ctx context.Context, t target) bool {
	only, _ := ctx.Value(teenExclusions{}).(map[string]bool)
	return a.kidsAllowed(t) && !only[t.IMDb]
}

// teenFilter serves the kids addon without its teen libraries. It hides their
// rows, search and collection tiles, drops titles that only the teen section
// has from every other row, and gives those titles no streams or metadata.
type teenFilter struct {
	a    *addon
	next http.Handler
}

// teenSection is a profile's teen ids for one version of its catalogs.
type teenSection struct {
	mu       sync.Mutex
	catalogs *catalogSet
	snapshot *catalogSnapshot
	rows     map[string]bool // catalog ids of the teen libraries
	folders  map[string]bool // collection folder ids of the teen libraries
	only     map[string]bool // title ids in no row outside the teen libraries
}

func newTeenFilter(a *addon, next http.Handler) *teenFilter {
	return &teenFilter{a: a, next: next}
}

// hasTeen reports whether the profile has a teen section to leave out.
func (a *addon) hasTeen() bool {
	for _, library := range a.cat().Libraries() {
		if library.Teen {
			return true
		}
	}
	return false
}

// teenSets returns the teen ids, recomputed whenever the owner saves catalog
// settings or the nightly refresh replaces the snapshot.
func (a *addon) teenSets() (rows, folders, only map[string]bool) {
	catalogs, snapshot := a.cat(), a.currentSnapshot()
	section := &a.teen
	section.mu.Lock()
	defer section.mu.Unlock()
	if section.rows != nil && section.catalogs == catalogs && section.snapshot == snapshot {
		return section.rows, section.folders, section.only
	}
	rows, folders = map[string]bool{}, map[string]bool{}
	teenLibrary := map[string]bool{}
	for _, library := range catalogs.Libraries() {
		if library.Teen {
			teenLibrary[library.ID] = true
			folders["mm-"+library.ID] = true
		}
	}
	if catalogs != nil {
		for _, def := range catalogs.defs {
			if teenLibrary[def.Library] {
				rows[def.ID] = true
			}
		}
	}
	only = map[string]bool{}
	if catalogs != nil && snapshot != nil {
		// A row that was just switched off stays in the snapshot until the next
		// build, and nothing says there whether it was a teen row. So a title
		// is Børn's only through a row the settings still have for them.
		elsewhere := map[string]bool{}
		for _, def := range catalogs.defs {
			if rows[def.ID] {
				continue
			}
			for _, item := range snapshot.Catalogs[def.ID] {
				elsewhere[item.ID] = true
			}
		}
		for _, items := range snapshot.Catalogs {
			for _, item := range items {
				if !elsewhere[item.ID] {
					only[item.ID] = true
				}
			}
		}
	}
	section.catalogs, section.snapshot = catalogs, snapshot
	section.rows, section.folders, section.only = rows, folders, only
	return rows, folders, only
}

func (f *teenFilter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rows, folders, only := f.a.teenSets()
	if len(rows) == 0 && len(only) == 0 {
		f.next.ServeHTTP(w, r)
		return
	}
	_, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	resource, tail, _ := strings.Cut(rest, "/")
	switch resource {
	case "manifest.json":
		r = r.WithContext(context.WithValue(r.Context(), teenExclusions{}, only))
		f.rewrite(w, r, func(body map[string]any) {
			body["catalogs"] = keep(body["catalogs"], func(entry map[string]any) bool {
				id, _ := entry["id"].(string)
				return !rows[id]
			})
		})
	case "collections.json", "nuvio-collections.json":
		f.rewriteList(w, r, func(collection map[string]any) {
			collection["folders"] = keep(collection["folders"], func(folder map[string]any) bool {
				id, _ := folder["id"].(string)
				if folders[id] {
					return false
				}
				if rawSources, ok := folder["sources"].([]any); ok && len(rawSources) > 0 {
					kept := keep(rawSources, func(src map[string]any) bool {
						catID, _ := src["catalogId"].(string)
						return !rows[catID]
					})
					if len(kept) == 0 {
						return false
					}
					folder["sources"] = kept
				}
				return true
			})
		})
	case "catalog":
		_, file, _ := strings.Cut(tail, "/")
		id, _, _ := strings.Cut(strings.TrimSuffix(file, ".json"), "/")
		if rows[id] {
			writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), teenExclusions{}, only))
		f.rewrite(w, r, func(body map[string]any) {
			body["metas"] = keep(body["metas"], func(meta map[string]any) bool {
				id, _ := meta["id"].(string)
				return !only[id]
			})
		})
	case "stream", "meta":
		kind, file, _ := strings.Cut(tail, "/")
		if only[f.titleID(r, kind, strings.TrimSuffix(file, ".json"))] {
			if resource == "stream" {
				writeJSON(w, http.StatusOK, 0, map[string]any{"streams": []any{}})
			} else {
				http.NotFound(w, r)
			}
			return
		}
		// A tmdb: id that could not be looked up here may be known in a moment,
		// so the list and the page check again (kidsAllowedIn).
		f.next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), teenExclusions{}, only)))
	default:
		// An address of a file may be older than the viewer's move to Børn;
		// the player checks these too (kidsAllowedIn).
		f.next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), teenExclusions{}, only)))
	}
}

// titleID is the IMDb id of a stream or meta request, also for the tmdb: ids
// Nuvio sometimes asks with.
func (f *teenFilter) titleID(r *http.Request, kind, raw string) string {
	id := raw
	if f.a.tmdb != nil {
		if resolved, err := f.a.tmdb.streamID(r.Context(), kind, raw); err == nil {
			id = resolved
		}
	}
	if rest, ok := strings.CutPrefix(strings.ToLower(id), tmdbIDPrefix); ok {
		tmdbID, _, _ := strings.Cut(rest, ":")
		return tmdbIDPrefix + tmdbID
	}
	id, _, _ = strings.Cut(id, ":")
	return id
}

// rewrite edits a JSON object response; anything else passes unchanged.
func (f *teenFilter) rewrite(w http.ResponseWriter, r *http.Request, edit func(map[string]any)) {
	f.capture(w, r, func(raw []byte) ([]byte, bool) {
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil || body == nil {
			return nil, false
		}
		edit(body)
		out, err := json.Marshal(body)
		return out, err == nil
	})
}

// rewriteList edits each object of a JSON array response.
func (f *teenFilter) rewriteList(w http.ResponseWriter, r *http.Request, edit func(map[string]any)) {
	f.capture(w, r, func(raw []byte) ([]byte, bool) {
		var list []map[string]any
		if json.Unmarshal(raw, &list) != nil {
			return nil, false
		}
		for _, item := range list {
			edit(item)
		}
		out, err := json.Marshal(list)
		return out, err == nil
	})
}

func (f *teenFilter) capture(w http.ResponseWriter, r *http.Request, edit func([]byte) ([]byte, bool)) {
	// The addon's own ETag is of the answer with the teen section. An app that
	// kept that answer must not be told that it is still right.
	inner := r.Clone(r.Context())
	inner.Header.Del("If-None-Match")
	if r.Method == http.MethodHead {
		inner.Method = http.MethodGet // the ETag is of the answer itself
	}
	recorder := httptest.NewRecorder()
	f.next.ServeHTTP(recorder, inner)
	body := recorder.Body.Bytes()
	if recorder.Code == http.StatusOK {
		if out, ok := edit(bytes.TrimSpace(body)); ok {
			body = out
		}
	}
	for key, values := range recorder.Header() {
		if key != "Content-Length" {
			w.Header()[key] = values
		}
	}
	if w.Header().Get("ETag") != "" {
		etag := responseETag(noTeenSegment, body)
		w.Header().Set("ETag", etag)
		if etagMatches(strings.Join(r.Header.Values("If-None-Match"), ","), etag) {
			w.Header().Del("Content-Type")
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.WriteHeader(recorder.Code)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// keep filters a decoded JSON array of objects.
func keep(value any, ok func(map[string]any) bool) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if object, isObject := item.(map[string]any); !isObject || ok(object) {
			out = append(out, item)
		}
	}
	return out
}
