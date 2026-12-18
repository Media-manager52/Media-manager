package stremio

import (
	"context"
	"errors"
	"sync"
	"time"
)

type wrestlingRowEntry struct {
	metas  []map[string]any
	until  time.Time
	reason string
}

type wrestlingCache struct {
	mu    sync.Mutex
	rows  map[string]wrestlingRowEntry
	locks sync.Map
	// wikiURL is Wikipedia's API; empty lists events from TMDB alone.
	wikiURL string
	events  map[string]wrestlingWikiEvent // by id, for meta and streams
}

func (a *addon) wrestlingMetas(ctx context.Context, p wrestlingPromotion, kind string) []map[string]any {
	metas, err := a.wrestlingMetasWithError(ctx, p, kind)
	if err != nil {
		logf("wrestling %s %s: %v", p.ID, kind, err)
	}
	return metas
}

func (a *addon) wrestlingMetasWithError(ctx context.Context, p wrestlingPromotion, kind string) ([]map[string]any, error) {
	key := p.ID + ":" + kind
	lock, _ := a.wrestling.locks.LoadOrStore(key, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	a.wrestling.mu.Lock()
	cached, ok := a.wrestling.rows[key]
	a.wrestling.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		if cached.reason != "" {
			return cached.metas, errors.New(cached.reason)
		}
		return cached.metas, nil
	}
	build, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	var metas []map[string]any
	var err error
	if kind == "movie" {
		metas, err = a.wrestlingEvents(build, p, time.Now())
	} else {
		metas, err = a.wrestlingWeekly(build, p)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	reason := ""
	ttl := wrestlingRowTTL
	if err != nil || len(metas) == 0 {
		ttl = wrestlingErrorTTL
		if err != nil {
			reason = err.Error()
		} else {
			reason = "no titles"
		}
		if ok && len(cached.metas) > 0 {
			metas = cached.metas // keep the last good row through a TMDB outage
		}
	}
	a.wrestling.mu.Lock()
	if a.wrestling.rows == nil {
		a.wrestling.rows = map[string]wrestlingRowEntry{}
	}
	a.wrestling.rows[key] = wrestlingRowEntry{metas: metas, until: time.Now().Add(ttl), reason: reason}
	a.wrestling.mu.Unlock()
	if reason != "" {
		return metas, errors.New(reason)
	}
	return metas, nil
}
