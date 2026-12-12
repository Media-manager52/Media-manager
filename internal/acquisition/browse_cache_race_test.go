package acquisition

import (
	"sync"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestBrowseCachesIsolateConcurrentCallers(t *testing.T) {
	service := &BrowseService{}
	year := uint16(2020)
	base := releases.Observation{
		NativeGUID: "guid-1",
		Title:      "Example.Show.2020.S01E01.1080p.WEB-DL.H264-GRP",
		Facts: []releases.Fact{
			{Name: "subtitle_languages", Values: []string{"dan"}, State: releases.FactObserved},
		},
	}
	now := time.Now()
	service.storeSeasonCache("season-key", []releases.Observation{base}, now)
	service.storeOldBoysBrowse("oldboys-key", []releases.Observation{base}, false, time.Hour)
	service.mu.Lock()
	service.storeDetail("detail-key", base, now.Add(time.Hour))
	service.mu.Unlock()

	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: "Example Show", Year: &year}
	in := BrowseInput{Kind: catalog.KindSeries, Title: "Example Show", Season: 1, Episode: 1}

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for step := 0; step < 40; step++ {
				service.mu.Lock()
				seasonCopy := cloneObservations(service.seasonCache["season-key"].observations)
				detailCopy := cloneObservation(service.detailCache["detail-key"].observation)
				oldBoysCopy := cloneObservations(service.oldBoysCache["oldboys-key"].observations)
				service.mu.Unlock()

				if !seasonHasEpisode(seasonCopy, media, in) {
					t.Errorf("worker %d step %d: seasonHasEpisode missed cached episode", id, step)
					return
				}
				_ = releases.InferTitleFacts(detailCopy, now)
				for _, obs := range oldBoysCopy {
					_ = releases.InferTitleFacts(obs, now)
				}
				if step%5 == 0 {
					extra := releases.Observation{
						NativeGUID: "guid-2",
						Title:      "Example.Show.S01E02.1080p.WEB-DL.H264-GRP",
						Facts:      []releases.Fact{{Name: "audio_languages", Values: []string{"eng"}}},
					}
					service.mergeSeasonCache("season-key", []releases.Observation{extra}, now)
				}
			}
		}(worker)
	}
	wg.Wait()
}
