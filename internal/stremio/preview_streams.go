package stremio

import (
	"context"
	"time"
)

// readyPreviewCacheTTL keeps a ready-only preview short-lived so concurrent
// first-open requests still get the instant preview while a viewer tapping
// refresh a few seconds later receives the full alternative search instead.
const readyPreviewCacheTTL = 3 * time.Second

// A slow indexer need not delay playback of an existing file. A single
// bounded search fills the same cache with alternatives for the next open.
func (a *addon) previewStreams(ctx context.Context, t target, key string, load *streamLoad) ([]map[string]any, error) {
	type result struct {
		cards []map[string]any
		err   error
	}
	results := make(chan result, 2)
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	go func() {
		defer cancel()
		cards, err := a.completeStreams(work, t, key, load, func(files []managedFile) {
			if ctx.Err() != nil || work.Err() != nil {
				return
			}
			ready := a.readyPreview(work, t, files)
			if len(ready) == 0 || ctx.Err() != nil || work.Err() != nil {
				return
			}
			if !a.cacheStreams(key, load, streamCacheEntry{streams: ready, until: time.Now().Add(readyPreviewCacheTTL)}) {
				return
			}
			a.recordLibraryDanish(t, filesHaveDanishSpeech(files))
			// Wake callers already waiting for this list. Keep the load registered
			// until the complete list arrives, even if the preview is invalidated.
			a.streamsMu.Lock()
			close(load.done)
			load.done = make(chan struct{})
			a.streamsMu.Unlock()
			results <- result{ready, nil}
		})
		results <- result{cards, err}
	}()
	select {
	case r := <-results:
		return r.cards, r.err
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	}
}

func (a *addon) readyPreview(ctx context.Context, t target, files []managedFile) []map[string]any {
	var ready []map[string]any
	if t.Kind == "series" {
		// Preserve the saved episode ahead of library alternatives, just as
		// the full list does. The search can still return newer measurements.
		ready, _ = a.usenet.savedPackCards(t, a.cfg.KidsMode)
	}
	for _, f := range files {
		if !a.cfg.KidsMode || filesHaveDanishSpeech([]managedFile{f}) {
			ready = append(ready, a.fileStream(f))
		}
	}
	ready = a.withoutDolbyVisionOnly(ctx, ready)
	a.orderProfileStreams(ready)
	return tvChoices(ready)
}
