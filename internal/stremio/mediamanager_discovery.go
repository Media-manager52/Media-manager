package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

func (mm *mediaManager) Detail(ctx context.Context, mediaID string) (mediaDetail, error) {
	var detail mediaDetail
	err := mm.do(ctx, http.MethodGet, "/api/v1/media/"+url.PathEscape(mediaID)+"/detail", nil, &detail)
	return detail, err
}

func (mm *mediaManager) File(ctx context.Context, fileID string) (managedFile, error) {
	var file managedFile
	err := mm.do(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(fileID), nil, &file)
	return file, err
}

// Discovery loads verified TMDB metadata (through Seerr) and, for a series, the
// exact episode snapshot of one season.
func (mm *mediaManager) Discovery(ctx context.Context, kind string, tmdbID int64, season int) (discoveryDetail, error) {
	path := "/api/v1/discovery/" + discoveryKind(kind) + "/" + strconv.FormatInt(tmdbID, 10)
	if kind == "series" {
		path += "?season=" + strconv.Itoa(season)
	}
	var detail discoveryDetail
	err := mm.do(ctx, http.MethodGet, path, nil, &detail)
	return detail, err
}

func (mm *mediaManager) Search(ctx context.Context, query string) ([]discoveryResult, error) {
	var page struct {
		Results []discoveryResult `json:"results"`
	}
	err := mm.do(ctx, http.MethodGet, "/api/v1/discovery/search?query="+url.QueryEscape(query)+"&page=1", nil, &page)
	return page.Results, err
}

func (mm *mediaManager) CreateMedia(ctx context.Context, input map[string]any) error {
	defer mm.InvalidateLibrary()
	return mm.do(ctx, http.MethodPost, "/api/v1/media", input, nil)
}

func (mm *mediaManager) CreateWorkflow(ctx context.Context, mediaID string, input map[string]any) error {
	defer mm.InvalidateLibrary()
	return mm.do(ctx, http.MethodPost, "/api/v1/media/"+url.PathEscape(mediaID)+"/workflows", input, nil)
}

func discoveryKind(kind string) string {
	if kind == "series" {
		return "tv"
	}
	return "movie"
}

func isNotFound(err error) bool {
	var failure *apiError
	return errors.As(err, &failure) && failure.Status == http.StatusNotFound
}

// File evidence is either inspected MediaInfo or an older release-fact array.
// A fallback array must not make the whole library response undecodable.
type fileQualityEvidence struct {
	Facts     qualityFacts `json:"facts"`
	Inspected bool         `json:"-"`
}

func (e *fileQualityEvidence) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '[' {
		var facts []releaseFact
		if err := json.Unmarshal(raw, &facts); err != nil {
			return err
		}
		for _, f := range facts {
			if f.State != "observed" && f.State != "inferred" {
				continue
			}
			switch f.Name {
			case "resolution":
				if len(f.Values) > 0 {
					e.Facts.Resolution = f.Values[0]
				}
			case "video_codec":
				if len(f.Values) > 0 {
					e.Facts.VideoCodec = f.Values[0]
				}
			case "audio_codec":
				e.Facts.AudioCodecs = f.Values
			case "audio_languages":
				e.Facts.AudioLanguages = f.Values
			case "subtitle_languages":
				e.Facts.SubtitleLanguages = f.Values
			}
		}
		return nil
	}
	type plain fileQualityEvidence
	if err := json.Unmarshal(raw, (*plain)(e)); err != nil {
		return err
	}
	var object map[string]json.RawMessage
	_ = json.Unmarshal(raw, &object)
	_, e.Inspected = object["subtitle_tracks"]
	return nil
}
