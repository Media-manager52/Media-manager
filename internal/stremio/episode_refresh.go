package stremio

import (
	"context"
	"fmt"
	"time"
)

func (a *addon) episodeRowsEnabled() bool {
	return a.episodes != nil && a.tmdb != nil && len(a.episodeShows("")) > 0
}

func episodeRefreshLog(checked, failed int) string {
	if failed > 0 {
		return fmt.Sprintf("episodes: checked %d shows on TMDB (%d failed)", checked, failed)
	}
	return fmt.Sprintf("episodes: checked %d shows on TMDB", checked)
}

// runEpisodeSchedule refreshes the due shows now and every 15 minutes.
func (a *addon) runEpisodeSchedule(ctx context.Context) {
	if a.episodes == nil {
		return
	}
	for {
		if a.episodeRowsEnabled() {
			checked, failed, err := a.refreshEpisodes(ctx)
			switch {
			case err != nil && ctx.Err() == nil:
				logf("episodes: %v", err)
			case checked > 0:
				logf("%s", episodeRefreshLog(checked, failed))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(episodeRefreshEvery):
		}
	}
}

// refreshEpisodes asks TMDB about every due show, paced.
func (a *addon) refreshEpisodes(ctx context.Context) (checked, failed int, err error) {
	s := a.episodes
	shows := a.episodeShows("")
	defer func() {
		if checked > 0 {
			s.prune(shows)
			s.save()
		}
	}()
	streak := 0
	for _, item := range shows {
		previous, known := s.get(item.ID)
		if !s.due(previous, known) {
			continue
		}
		if checked > 0 && s.pace > 0 {
			select {
			case <-ctx.Done():
				return checked, failed, ctx.Err()
			case <-time.After(s.pace):
			}
		}
		show, fetchErr := a.fetchShowSchedule(ctx, item.ID, previous.TMDBID)
		if ctx.Err() != nil {
			return checked, failed, ctx.Err()
		}
		checked++
		show.CheckedAt = s.now()
		if fetchErr != nil {
			failed++
			streak++
			// Keep what was known; only the error and the check time change.
			previous.CheckedAt, previous.Error = show.CheckedAt, fetchErr.Error()
			show = previous
		} else {
			streak = 0
		}
		s.mu.Lock()
		s.shows[item.ID] = show
		s.mu.Unlock()
		if checked%50 == 0 {
			s.save()
		}
		if streak >= episodeMaxFailures {
			return checked, failed, fmt.Errorf("stopped after %d failures in a row (TMDB unreachable?): %v", streak, fetchErr)
		}
	}
	return checked, failed, nil
}

// prune forgets shows no library lists any more.
func (s *episodeSchedule) prune(shows []catalogSnapshotItem) {
	keep := make(map[string]bool, len(shows))
	for _, item := range shows {
		keep[item.ID] = true
	}
	s.mu.Lock()
	for id := range s.shows {
		if !keep[id] {
			delete(s.shows, id)
		}
	}
	s.mu.Unlock()
}
