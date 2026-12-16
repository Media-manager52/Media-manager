package stremio

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// rowFailureMaxAge is the only time a partial answer may be cached: the
// short failure window shared with the other degraded catalog paths.
const rowFailureMaxAge = 30

// rowFailureShown is how long a failed row stays "failing" for the owner
// when it is not requested again.
const rowFailureShown = 15 * time.Minute

// degradedHeader marks a 200 answer that left a failed row out. cacheResponse
// removes it and caps the cache time at rowFailureMaxAge.
const degradedHeader = "X-MM-Degraded"

// noStoreHeader marks a 200 answer built after the request was cancelled.
// cacheResponse removes it and never caches that answer.
const noStoreHeader = "X-MM-No-Store"

type rowFailure struct {
	at    time.Time
	count int
}

// rowHealth remembers which rows failed on their last build, for the owner
// overview. The zero value is ready to use.
type rowHealth struct {
	mu     sync.Mutex
	failed map[string]rowFailure
}

func (h *rowHealth) mark(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failed == nil {
		h.failed = map[string]rowFailure{}
	}
	f := h.failed[id]
	h.failed[id] = rowFailure{at: time.Now(), count: f.count + 1}
}

func (h *rowHealth) clear(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failed, id)
}

func (h *rowHealth) failing(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, ok := h.failed[id]
	return ok && time.Since(f.at) < rowFailureShown
}

func (h *rowHealth) failures(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.failed[id].count
}

// withHealth flags an owner row view whose last build failed.
func (a *addon) withHealth(row CatalogRowView) CatalogRowView {
	row.Failing = a.rowHealth.failing(row.ID)
	return row
}

// rowFailed counts and logs one failed row once for this request. A request
// that was cancelled or rejected says nothing about the row.
func (a *addon) rowFailed(ctx context.Context, kind, row string, reason any) bool {
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	a.rowHealth.mark(row)
	logf("%s row %s failed: %v", kind, row, reason)
	return true
}

// catalogRowDegraded records one failed catalog row and marks the answer as
// short-cached. A cancelled request is never recorded or cached.
func (a *addon) catalogRowDegraded(w http.ResponseWriter, r *http.Request, rowID string, err error) bool {
	if _, buffered := w.(*bufferedResponse); !buffered {
		return a.rowFailed(r.Context(), "catalog", rowID, err)
	}
	if r.Context().Err() != nil {
		w.Header().Set(noStoreHeader, "1")
		return false
	}
	if !a.rowFailed(r.Context(), "catalog", rowID, err) {
		return false
	}
	w.Header().Set(degradedHeader, "1")
	return true
}

// catalogRowFailure answers a failed row with a valid empty catalog answer
// instead of an error.
func (a *addon) catalogRowFailure(w http.ResponseWriter, r *http.Request, rowID string, err error) {
	a.catalogRowDegraded(w, r, rowID, err)
	if r.Context().Err() != nil {
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, rowFailureMaxAge, map[string]any{"metas": []any{}})
}

// rowRun assembles the manifest rows of one request. A row builder that
// panics or returns an error is left out; the other rows are unaffected.
type rowRun struct {
	a      *addon
	ctx    context.Context
	failed int
}

func (a *addon) newRowRun(ctx context.Context) *rowRun { return &rowRun{a: a, ctx: ctx} }

func (run *rowRun) rows(name string, build func() []map[string]any) []map[string]any {
	rows, _ := run.build(name, func() ([]map[string]any, error) {
		return build(), nil
	})
	return rows
}

func (run *rowRun) build(name string, build func() ([]map[string]any, error)) (rows []map[string]any, ok bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			rows, ok = nil, false
			run.fail(name, recovered)
		}
	}()
	if run.a.rowHook != nil {
		run.a.rowHook(name)
	}
	built, err := build()
	if err != nil {
		run.fail(name, err)
		return nil, false
	}
	run.clear(name)
	return built, true
}

func (run *rowRun) fail(name string, reason any) {
	if run.a.rowFailed(run.ctx, "manifest", "manifest:"+name, reason) {
		run.failed++
		run.a.rowHealth.mark(name)
	}
}

func (run *rowRun) clear(name string) {
	run.a.rowHealth.clear("manifest:" + name)
	run.a.rowHealth.clear(name)
}

func (run *rowRun) buildRow(name string, build func() (map[string]any, error)) (map[string]any, bool) {
	rows, ok := run.build(name, func() ([]map[string]any, error) {
		row, err := build()
		if err != nil || row == nil {
			return nil, err
		}
		return []map[string]any{row}, nil
	})
	if !ok || len(rows) == 0 {
		return nil, false
	}
	return rows[0], true
}

// allowed runs one row's visibility check, omitting it when that check fails.
func (run *rowRun) allowed(id string, check func() bool) (allowed bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			allowed = false
			run.fail(id, recovered)
		}
	}()
	if run.a.rowHook != nil {
		run.a.rowHook("manifest-row:" + id)
	}
	allowed = check()
	run.clear(id)
	return allowed
}

func (a *addon) catalog(w http.ResponseWriter, r *http.Request) {
	a.guardCatalog(a.catalogDispatch)(w, r)
}

// guardCatalog turns a panic while building one catalog row into a valid
// empty answer with a short cache time. Nothing from the failed build is
// sent. A cancelled request gets an uncacheable empty answer instead.
func (a *addon) guardCatalog(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tmp := &bufferedResponse{header: make(http.Header)}
		row := catalogRowID(r.PathValue("rest"))
		failed := func() (failed bool) {
			defer func() {
				if recovered := recover(); recovered != nil {
					failed = true
					if r.Context().Err() == nil {
						a.rowFailed(r.Context(), "catalog", row, recovered)
					}
				}
			}()
			if a.rowHook != nil {
				a.rowHook("catalog:" + row)
			}
			next(tmp, r)
			return false
		}()
		_, buffered := w.(*bufferedResponse)
		if !failed {
			if r.Context().Err() != nil {
				tmp.header.Set(noStoreHeader, "1")
			} else if tmp.header.Get(degradedHeader) == "" && tmp.header.Get(noStoreHeader) == "" {
				a.rowHealth.clear(row)
			}
			copyHeader(w.Header(), tmp.header)
			if !buffered {
				finishCatalogHeaders(w.Header())
			}
			status := tmp.status
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			if r.Method != http.MethodHead {
				_, _ = w.Write(tmp.body.Bytes())
			}
			return
		}
		if r.Context().Err() != nil {
			if buffered {
				w.Header().Set(noStoreHeader, "1")
				writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
				return
			}
			writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
			return
		}
		if buffered {
			w.Header().Set(degradedHeader, "1")
		}
		writeJSON(w, http.StatusOK, rowFailureMaxAge, map[string]any{"metas": []any{}})
	}
}

func catalogRowID(rest string) string {
	id, _, _ := strings.Cut(strings.TrimSuffix(rest, ".json"), "/")
	return id
}

func markInternalHeader(w http.ResponseWriter, name string) {
	if _, buffered := w.(*bufferedResponse); buffered {
		w.Header().Set(name, "1")
	}
}

// finishCatalogHeaders turns internal markers into headers for handlers that
// are called without cacheResponse.
func finishCatalogHeaders(header http.Header) {
	noStore := header.Get(noStoreHeader) != ""
	degraded := header.Get(degradedHeader) != ""
	header.Del(noStoreHeader)
	header.Del(degradedHeader)
	if noStore {
		header.Set("Cache-Control", "no-store")
	} else if degraded {
		header.Set("Cache-Control", "private, max-age="+strconv.Itoa(rowFailureMaxAge))
	}
}
