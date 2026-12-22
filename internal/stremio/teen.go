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

// teenExclusions lets the metadata worker skip cards removed before display,
// and keeps a row with nothing but such cards out of the manifest.
type teenExclusions struct{}

// teenFilter serves the kids addon without its teen libraries. It hides their
// rows, search and collection tiles, drops titles that only the teen section
// has from every other row, and gives those titles no streams or metadata.
type teenFilter struct {
	a    *addon
	next http.Handler

	mu       sync.Mutex
	snapshot *catalogSnapshot
	rows     map[string]bool // catalog ids of the teen libraries
	folders  map[string]bool // collection folder ids of the teen libraries
	only     map[string]bool // title ids found only in teen rows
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

// sets returns the teen ids for the current snapshot, recomputed whenever
// the nightly refresh replaces it.
func (f *teenFilter) sets() (rows, folders, only map[string]bool) {
	snapshot := f.a.currentSnapshot()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows != nil && f.snapshot == snapshot {
		return f.rows, f.folders, f.only
	}
	rows, folders = map[string]bool{}, map[string]bool{}
	teenLibrary := map[string]bool{}
	for _, library := range f.a.cat().Libraries() {
		if library.Teen {
			teenLibrary[library.ID] = true
			folders["mm-"+library.ID] = true
		}
	}
	if f.a.cat() != nil {
		for _, def := range f.a.cat().defs {
			if teenLibrary[def.Library] {
				rows[def.ID] = true
			}
		}
	}
	only = map[string]bool{}
	if snapshot != nil {
		elsewhere := map[string]bool{}
		for id, items := range snapshot.Catalogs {
			if rows[id] {
				continue
			}
			for _, item := range items {
				elsewhere[item.ID] = true
			}
		}
		for id := range rows {
			for _, item := range snapshot.Catalogs[id] {
				if !elsewhere[item.ID] {
					only[item.ID] = true
				}
			}
		}
	}
	f.snapshot, f.rows, f.folders, f.only = snapshot, rows, folders, only
	return rows, folders, only
}

func (f *teenFilter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rows, folders, only := f.sets()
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
		f.next.ServeHTTP(w, r)
	default:
		f.next.ServeHTTP(w, r)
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
	recorder := httptest.NewRecorder()
	f.next.ServeHTTP(recorder, r)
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
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(body)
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
