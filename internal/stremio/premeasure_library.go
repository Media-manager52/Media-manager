package stremio

import (
	"context"
)

// libraryHasDanishSpeech reports a current library file of t whose measured
// tracks include Danish speech.
func (a *addon) libraryHasDanishSpeech(ctx context.Context, t target) bool {
	status, err := a.status(ctx, t)
	return err == nil && filesHaveDanishSpeech(status.Files)
}

func filesHaveDanishSpeech(files []managedFile) bool {
	for _, file := range files {
		if file.QualityEvidence != nil && hasDanish(file.QualityEvidence.Facts.AudioLanguages) {
			return true
		}
	}
	return false
}

func (a *addon) recordLibraryDanish(t target, danish bool) {
	if !a.cfg.KidsMode {
		return
	}
	a.streamsMu.Lock()
	if a.libraryDanish == nil {
		a.libraryDanish = make(map[string]bool)
	}
	if len(a.libraryDanish) >= streamCacheLimit {
		clear(a.libraryDanish)
	}
	a.libraryDanish[t.Kind+":"+t.stremioID()] = danish
	a.streamsMu.Unlock()
}

// noteKidsList records a kids movie list a viewer was shown: how often a
// child's first list has a ready Danish upload. A list that failed or whose
// viewer left before it came is not a list the viewer saw.
func (a *addon) noteKidsList(ctx context.Context, t target, streams []map[string]any, err error) {
	if err != nil || ctx.Err() != nil || !a.cfg.KidsMode || a.usenet == nil {
		return
	}
	a.streamsMu.Lock()
	danish := a.libraryDanish[t.Kind+":"+t.stremioID()]
	a.streamsMu.Unlock()
	// Reading the mount and writing the record happen after the answer.
	go a.usenet.noteList(ctx, t, streams, danish)()
}
