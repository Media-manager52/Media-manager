package stremio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A bounded checkpoint of complete public metadata. The provider namespace
// excludes credentials. Neither viewing history nor stream records belong here.
const titleStoreLimit = 8 << 20

type storedTitle struct {
	Until time.Time       `json:"until"`
	Body  json.RawMessage `json:"body"`
}
type titleStore struct {
	Source string        `json:"source"`
	Pages  []storedTitle `json:"pages"`
}

func (a *addon) titleSource() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("v1|%t|%s|%s|%t|%s|%t", a.cfg.KidsMode, a.cinemeta.base, a.cfg.TMDBBaseURL, a.tmdb != nil, a.cfg.TVDBBaseURL, a.tvdb != nil))))
}

func (a *addon) startTitleStore(ctx context.Context) {
	if !filepath.IsAbs(a.cfg.UsenetStateDir) {
		return
	}
	name := "title-pages.json"
	if a.cfg.KidsMode {
		name = "title-pages-kids.json"
	}
	path := filepath.Join(a.cfg.UsenetStateDir, name)
	a.restoreTitlePages(path)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				a.saveTitlePages(path)
				return
			case <-ticker.C:
				a.saveTitlePages(path)
			}
		}
	}()
}

// Only called during setup, before serving requests. Never extend the original
// expiry across restarts. Authorization remains in the normal /meta handler.
func (a *addon) restoreTitlePages(path string) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > titleStoreLimit {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, titleStoreLimit+1))
	var disk titleStore
	if err != nil || len(raw) > titleStoreLimit || json.Unmarshal(raw, &disk) != nil || disk.Source != a.titleSource() || len(disk.Pages) > maxTitlePages {
		return
	}
	now := time.Now()
	c := &a.metaCache
	c.entries = make(map[string]titleEntry, len(disk.Pages))
	for _, p := range disk.Pages {
		if !p.Until.After(now) || p.Until.After(now.Add(metaCacheTTL)) {
			continue
		}
		var page struct {
			Meta struct{ ID, Type, Name string }
		}
		if json.Unmarshal(p.Body, &page) != nil {
			continue
		}
		m := page.Meta
		if !imdbIDPattern.MatchString(m.ID) || (m.Type != "movie" && m.Type != "series") || strings.TrimSpace(m.Name) == "" || !a.kidsAllowed(target{Kind: m.Type, IMDb: m.ID}) {
			continue
		}
		key := m.Type + ":" + m.ID
		if _, ok := c.entries[key]; ok {
			continue
		}
		c.entries[key] = titleEntry{p.Body, p.Until, true}
		c.bytes += len(p.Body)
	}
}

func (a *addon) saveTitlePages(path string) {
	c := &a.metaCache
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return
	}
	c.dirty = false
	now := time.Now()
	var pages []storedTitle
	for _, e := range c.entries {
		if e.complete && now.Before(e.until) {
			pages = append(pages, storedTitle{e.until, e.body})
		}
	}
	c.mu.Unlock()
	// Page bodies are immutable. Sorting, encoding and disk I/O stay off the
	// request path and outside the cache lock.
	sort.Slice(pages, func(i, j int) bool { return pages[i].Until.After(pages[j].Until) })
	disk := titleStore{Source: a.titleSource()}
	left := titleStoreLimit - 256
	for _, p := range pages {
		if cost := len(p.Body) + 96; cost <= left {
			disk.Pages = append(disk.Pages, p)
			left -= cost
		}
	}
	raw, err := json.Marshal(disk)
	if err != nil || len(raw) > titleStoreLimit {
		return
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
		err = writeFileAtomic(path, raw, 0600)
	}
	if err != nil && !replacementCommitted(err) {
		logf("could not save title metadata cache")
	}
}
