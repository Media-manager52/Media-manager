package stremio

import (
	"context"
	"net/url"
	"strings"
)

// Playable returns the items to offer for one target: the movie copies, or
// the matching episode in each show copy, with their media and streams.
func (p *plexShare) Playable(ctx context.Context, t target, copies []plexItem) []plexItem {
	result := []plexItem{}
	for _, copy := range copies {
		key := copy.RatingKey
		if t.Kind == "series" {
			episode, err := p.episodeKey(ctx, key, t.Season, t.Episode)
			if err != nil {
				logf("%s: episode lookup: %v", p.name, err)
				p.markUnavailable()
				continue
			}
			if episode == "" {
				continue
			}
			key = episode
		}
		var detail struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(key), &detail); err != nil {
			logf("%s: metadata: %v", p.name, err)
			p.markUnavailable()
			continue
		}
		if len(detail.Metadata) == 1 {
			item := detail.Metadata[0]
			if item.SectionTitle == "" {
				item.SectionTitle = copy.SectionTitle
			}
			result = append(result, item)
		}
	}
	return result
}

func (p *plexShare) episodeKey(ctx context.Context, showKey string, season, episode int) (string, error) {
	var seasons struct {
		Metadata []plexItem `json:"Metadata"`
	}
	if err := p.get(ctx, "/library/metadata/"+url.PathEscape(showKey)+"/children", &seasons); err != nil {
		return "", err
	}
	for _, candidate := range seasons.Metadata {
		if candidate.Index != season {
			continue
		}
		var episodes struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(candidate.RatingKey)+"/children", &episodes); err != nil {
			return "", err
		}
		for _, item := range episodes.Metadata {
			if item.Index == episode {
				return item.RatingKey, nil
			}
		}
	}
	return "", nil
}

func languages(streams []plexStream, kind int) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, stream := range streams {
		if stream.StreamType != kind {
			continue
		}
		code := stream.LanguageCode
		if code == "" {
			code = strings.ToLower(stream.Language)
		}
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		result = append(result, code)
	}
	return result
}
