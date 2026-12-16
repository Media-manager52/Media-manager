package stremio

import (
	"context"
	"time"
)

// Allow extra time only when all known ready copies exceed 1080p.
// With both tiers available there is no need to wait for an indexer.
func previewDelay(ready []map[string]any) time.Duration {
	hd, higher := pictureTiers(ready)
	switch {
	case hd && higher:
		return 0
	case higher:
		return 1200 * time.Millisecond
	default:
		return 300 * time.Millisecond
	}
}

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
		cards, err := a.completeStreams(work, t, key, load, func(files []managedFile, ready []map[string]any) {
			// Keep the preview on the active load, so a slow provider cannot
			// strand a second caller after a timer expires. Invalidation still wins.
			a.streamsMu.Lock()
			if ctx.Err() != nil || work.Err() != nil || load.rejects(streamCacheEntry{streams: ready}) {
				a.streamsMu.Unlock()
				return
			}
			load.preview = ready
			close(load.done)
			load.done = make(chan struct{})
			a.streamsMu.Unlock()
			a.recordLibraryDanish(t, filesHaveDanishSpeech(files))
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
	viewer := viewerFrom(ctx)
	orderForPreferences(ready, nil, nil, viewer.Device, viewer.Language, a.cfg.KidsMode)
	return tvChoices(ready)
}
