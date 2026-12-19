package main

import (
	"context"
	"encoding/json"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/stremio"
)

func (b pgMeasurementInsightsBackend) StreamSamples(ctx context.Context) ([]stremio.StreamSample, error) {
	rows, err := b.store.RecentStreamSamples(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.StreamSample, 0, len(rows))
	for _, row := range rows {
		var media acquisition.MeasuredMedia
		if json.Unmarshal(row.Media, &media) != nil || media.Version != acquisition.MeasuredMediaVersion {
			continue
		}
		sample := stremio.StreamSample{Title: row.Title, Indexer: row.Indexer, Readable: row.Outcome == "measured"}
		if sample.Readable {
			sample.Danish, sample.Known = media.TrackVerdict()
			sample.DVOnly = media.DVProfile == 5 || media.DVCompatibility != nil && *media.DVCompatibility == 0
		}
		if input := media.Selection; input != nil {
			sample.ID, sample.Year, sample.Season, sample.Claim = input.ID, input.Year, input.Season, input.Audio
		}
		out = append(out, sample)
	}
	return out, nil
}
